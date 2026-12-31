import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../api/generated/oasis_api.dart';
import '../features/fleet/fleet_model.dart';
import '../widgets/oasis_push_banner.dart';
import 'cert_pinning/tofu_pinning.dart';
import 'clock/server_clock_provider.dart';
import 'network/api_client.dart';
import 'network/sse_client.dart';
import 'push/push_service.dart';
import 'storage/secure_store.dart';

final secureStoreProvider = Provider<SecureStore>((ref) => SecureStore());

class ThemeModeNotifier extends Notifier<ThemeMode> {
  static const _prefKey = 'oasis_theme_mode';

  @override
  ThemeMode build() {
    unawaited(_load());
    return ThemeMode.system;
  }

  Future<void> _load() async {
    try {
      final prefs = await SharedPreferences.getInstance();
      final raw = prefs.getString(_prefKey);
      switch (raw) {
        case 'light':
          state = ThemeMode.light;
          break;
        case 'system':
          state = ThemeMode.system;
          break;
        case 'dark':
          state = ThemeMode.dark;
          break;
      }
    } catch (_) {}
  }

  Future<void> setMode(ThemeMode mode) async {
    state = mode;
    try {
      final prefs = await SharedPreferences.getInstance();
      final encoded = switch (mode) {
        ThemeMode.light => 'light',
        ThemeMode.system => 'system',
        ThemeMode.dark => 'dark',
      };
      await prefs.setString(_prefKey, encoded);
    } catch (_) {}
  }
}

final themeModeProvider = NotifierProvider<ThemeModeNotifier, ThemeMode>(
  ThemeModeNotifier.new,
);

class ServerListNotifier extends AsyncNotifier<List<ServerProfile>> {
  @override
  Future<List<ServerProfile>> build() async {
    final store = ref.read(secureStoreProvider);
    final servers = await store.loadServers();
    final savedActive = await store.getActiveServerId();
    if (savedActive != null && servers.any((s) => s.id == savedActive)) {
      ref.read(activeServerIdProvider.notifier).state = savedActive;
    } else if (servers.isNotEmpty) {
      ref.read(activeServerIdProvider.notifier).state = servers.first.id;
    }
    return servers;
  }

  Future<void> upsertAndActivate(ServerProfile profile) async {
    final store = ref.read(secureStoreProvider);
    final current = state.valueOrNull ?? const <ServerProfile>[];
    final idx = current.indexWhere((s) => s.id == profile.id);
    final next = idx >= 0
        ? [...current.sublist(0, idx), profile, ...current.sublist(idx + 1)]
        : [...current, profile];
    await store.saveServers(next);
    await store.setActiveServerId(profile.id);
    state = AsyncData(next);
    ref.read(activeServerIdProvider.notifier).state = profile.id;
  }

  Future<void> selectServer(String serverId) async {
    final store = ref.read(secureStoreProvider);
    await store.setActiveServerId(serverId);
    ref.read(activeServerIdProvider.notifier).state = serverId;
  }

  Future<void> removeServer(String serverId) async {
    final store = ref.read(secureStoreProvider);
    final current = state.valueOrNull ?? const <ServerProfile>[];
    final next = current.where((s) => s.id != serverId).toList();
    await store.saveServers(next);
    state = AsyncData(next);
    if (ref.read(activeServerIdProvider) == serverId) {
      ref.read(activeServerIdProvider.notifier).state =
          next.isNotEmpty ? next.first.id : null;
    }
  }

  Future<void> updateTokens(
    String serverId,
    String access,
    String refresh,
  ) async {
    final store = ref.read(secureStoreProvider);
    final current = state.valueOrNull ?? const <ServerProfile>[];
    final next = current
        .map((s) => s.id == serverId
            ? s.copyWith(accessToken: access, refreshToken: refresh)
            : s)
        .toList();
    await store.saveServers(next);
    state = AsyncData(next);
  }

  Future<void> updateRole(String serverId, String role) async {
    final normalized = role.trim().toLowerCase();
    if (normalized.isEmpty) return;
    final store = ref.read(secureStoreProvider);
    final current = state.valueOrNull ?? const <ServerProfile>[];
    final target = current.where((s) => s.id == serverId).firstOrNull;
    if (target == null || target.role.toLowerCase() == normalized) return;
    final next = current
        .map((s) => s.id == serverId ? s.copyWith(role: normalized) : s)
        .toList();
    await store.saveServers(next);
    state = AsyncData(next);
  }

  Future<void> clearTokens(String serverId) async {
    final store = ref.read(secureStoreProvider);
    final current = state.valueOrNull ?? const <ServerProfile>[];
    final next = current
        .map((s) => s.id == serverId
            ? ServerProfile(
                id: s.id,
                name: s.name,
                baseUrl: s.baseUrl,
                tlsPinSha256: s.tlsPinSha256,
              )
            : s)
        .toList();
    await store.saveServers(next);
    state = AsyncData(next);
  }

  /// Syncs tokens persisted by background isolate (OasisBackgroundMonitor) into memory.
  Future<void> reloadFromStore() async {
    try {
      final store = ref.read(secureStoreProvider);
      final disk = await store.loadServers();
      final current = state.valueOrNull;
      if (current == null || current.length != disk.length) {
        state = AsyncData(disk);
        return;
      }
      var changed = false;
      for (var i = 0; i < disk.length; i++) {
        if (disk[i].id != current[i].id ||
            disk[i].accessToken != current[i].accessToken ||
            disk[i].refreshToken != current[i].refreshToken) {
          changed = true;
          break;
        }
      }
      if (changed) {
        state = AsyncData(disk);
      }
    } catch (_) {}
  }
}

final serverListProvider =
    AsyncNotifierProvider<ServerListNotifier, List<ServerProfile>>(
  ServerListNotifier.new,
);

final activeServerIdProvider = StateProvider<String?>((ref) => null);

final activeServerProvider = Provider<ServerProfile?>((ref) {
  final servers =
      ref.watch(serverListProvider).valueOrNull ?? const <ServerProfile>[];
  if (servers.isEmpty) return null;
  final activeId = ref.watch(activeServerIdProvider);
  if (activeId != null) {
    for (final s in servers) {
      if (s.id == activeId) return s;
    }
  }
  return servers.first;
});

final isReadOnlyProvider = Provider<bool>(
  (ref) => ref.watch(activeServerProvider)?.isReadOnly ?? false,
);

final dioProvider = Provider<Dio?>((ref) {
  final key = ref.watch(activeServerProvider.select(
    (s) => (
      s?.id,
      s?.baseUrl,
      (s?.accessToken ?? '').isNotEmpty,
      s?.tlsPinSha256,
    ),
  ));
  final serverId = key.$1;
  final baseUrl = key.$2;
  final hasToken = key.$3;
  final tlsPin = key.$4;
  if (serverId == null || baseUrl == null || baseUrl.isEmpty || !hasToken) {
    return null;
  }

  final hasPin = tlsPin != null && tlsPin.trim().isNotEmpty;
  final pinnedAdapter = hasPin
      ? buildPinnedAdapter(
          pinnedSha256: tlsPin,
          onConfirmUnknown: (_, __) async => false,
        )
      : null;
  final refreshPinnedAdapter = hasPin
      ? buildPinnedAdapter(
          pinnedSha256: tlsPin,
          onConfirmUnknown: (_, __) async => false,
        )
      : null;

  final dio = buildOasisDio(
    baseUrl: baseUrl,
    getAccessToken: () => ref.read(activeServerProvider)?.accessToken,
    getRefreshToken: () => ref.read(activeServerProvider)?.refreshToken,
    onTokensUpdated: (access, refresh) => ref
        .read(serverListProvider.notifier)
        .updateTokens(serverId, access, refresh),
    onServerTime: (header) {
      ref.read(serverClockOffsetProvider.notifier).calibrate(header);
    },
    onSessionExpired: () =>
        ref.read(serverListProvider.notifier).clearTokens(serverId),
    reloadTokensFromStore: () =>
        ref.read(serverListProvider.notifier).reloadFromStore(),
    withRefreshLock: withCrossIsolateRefreshLock,
    httpClientAdapter: pinnedAdapter,
    refreshHttpClientAdapter: refreshPinnedAdapter,
    registerDispose: ref.onDispose,
  );
  ref.onDispose(() => dio.close(force: true));
  return dio;
});

final oasisApiProvider = Provider<OasisApiClient?>((ref) {
  final dio = ref.watch(dioProvider);
  if (dio == null) return null;
  return OasisApiClient(dio);
});

final selectedFarmIdProvider = StateProvider<String?>((ref) => null);

final sseConnectedProvider = StateProvider<bool>((ref) => false);

final farmsProvider = FutureProvider<List<FarmModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listFarms();
});

class FleetNotifier extends AsyncNotifier<List<MachineSummary>> {
  OasisSseClient? _sse;
  StreamSubscription<Map<String, dynamic>>? _sub;
  Timer? _sseDebounce;
  bool _disposed = false;

  @override
  Future<List<MachineSummary>> build() async {
    _disposed = false;
    ref.onDispose(() {
      _disposed = true;
      _sseDebounce?.cancel();
      _sub?.cancel();
      _sse?.close();
    });

    final api = ref.watch(oasisApiProvider);
    final dio = ref.watch(dioProvider);
    if (api == null || dio == null) {
      return const [];
    }

    _startSse(dio);
    final activeServerId = ref.read(activeServerProvider)?.id;
    if (activeServerId != null) {
      unawaited(
        api.getCurrentRole().then((role) {
          if (!_disposed) {
            return ref
                .read(serverListProvider.notifier)
                .updateRole(activeServerId, role);
          }
        }).catchError((_) {}),
      );
    }
    final list = await api.getTelemetry();
    _recordHashrate(list);
    return list;
  }

  void _recordHashrate(List<MachineSummary> list) {
    final farmId = ref.read(selectedFarmIdProvider);
    double total = 0;
    for (final m in list) {
      if (!m.online) continue;
      if (farmId != null && m.farmId.isNotEmpty && m.farmId != farmId) {
        continue;
      }
      for (final inst in m.mining ?? const []) {
        if (inst is! Map<String, dynamic>) continue;
        final stats = inst['stats'] as Map<String, dynamic>?;
        final hs = stats?['hashrate_hs'];
        if (hs is num && hs.isFinite) total += hs.toDouble();
      }
    }
    final prev = ref.read(recentHashrateProvider);
    final next = [...prev, total];
    if (next.length > 60) next.removeRange(0, next.length - 60);
    ref.read(recentHashrateProvider.notifier).state = next;
  }

  void _applyTelemetryDelta(dynamic rawData) {
    final current = state.valueOrNull;
    if (current == null || current.isEmpty) return;
    final items = rawData is List
        ? rawData
        : (rawData is Map<String, dynamic> && rawData['machines'] is List
            ? rawData['machines'] as List
            : null);
    if (items == null || items.isEmpty) return;

    final byId = <String, Map<String, dynamic>>{};
    for (final entry in items) {
      if (entry is Map<String, dynamic>) {
        final id = entry['id'] as String?;
        if (id != null && id.isNotEmpty) byId[id] = entry;
      }
    }
    if (byId.isEmpty) return;

    var changed = false;
    final next = <MachineSummary>[];
    for (final m in current) {
      final d = byId[m.id];
      if (d == null) {
        next.add(m);
        continue;
      }
      // Guard against a late telemetry.delta flipping a freshly-offline rig back online.
      if (!m.online && m.offlineSince != null) {
        final hbRaw = d['last_heartbeat_at'] as String?;
        final hb = hbRaw != null ? DateTime.tryParse(hbRaw) : null;
        if (hb == null || !hb.isAfter(m.offlineSince!)) {
          next.add(m);
          continue;
        }
      }
      changed = true;
      next.add(MachineSummary(
        id: m.id,
        farmId: m.farmId,
        name: m.name,
        host: m.host,
        groupName: m.groupName,
        isController: m.isController,
        hasBmcSecret: m.hasBmcSecret,
        bmcConfig: m.bmcConfig,
        policy: m.policy,
        ocTemplateId: m.ocTemplateId,
        ocProfile: m.ocProfile,
        autofan: m.autofan,
        online: true,
        offlineSince: null,
        lastOnlineAt: m.lastOnlineAt,
        offlineReason: '',
        agentVersion: m.agentVersion,
        lastError: m.lastError,
        sensorCount: m.sensorCount,
        hardware: m.hardware,
        system: d.containsKey('system')
            ? (d['system'] as Map<String, dynamic>?)
            : m.system,
        mining: d.containsKey('mining')
            ? (d['mining'] as List<dynamic>?)
            : m.mining,
        power: m.power,
        sensors: m.sensors,
        powerObservedAt: m.powerObservedAt,
      ));
    }
    if (changed) {
      _recordHashrate(next);
      state = AsyncData(next);
    }
  }

  void _startSse(Dio dio) {
    _sseDebounce?.cancel();
    _sub?.cancel();
    _sse?.close();
    final sse = OasisSseClient(dio);
    _sse = sse;
    var hadDisconnect = false;
    _sub = sse.connect(
      onConnectionState: (ok) {
        if (!_disposed && _sse == sse) {
          ref.read(sseConnectedProvider.notifier).state = ok;
          if (!ok) {
            hadDisconnect = true;
          } else if (hadDisconnect) {
            hadDisconnect = false;
            unawaited(refresh());
          }
        }
      },
    ).listen(
      (event) {
        if (_disposed || _sse != sse) return;
        final name = event['event'] as String?;
        if (name == 'telemetry.delta') {
          _applyTelemetryDelta(event['data']);
        } else if (name == 'alert.push') {
          final data = event['data'];
          if (data is Map<String, dynamic>) {
            PushService.instance.handleIncomingAlert(
              OasisPushPayload(
                event: (data['event'] as String?) ?? 'info',
                title: (data['title'] as String?) ?? 'Oasis 告警',
                body: (data['body'] as String?) ?? '',
                route: (data['route'] as String?) ?? '',
              ),
              dedupId: (data['delivery_id'] as String?) ??
                  (data['id'] as String?),
            );
          }
          ref.invalidate(alertDeliveriesProvider);
        } else if (name == 'job.status') {
          ref.invalidate(jobsProvider);
        } else if (name == 'machine.status' || name == 'machine.event') {
          // Trailing throttle (not debounce) so busy fleets never starve refreshes.
          if (_sseDebounce == null || !_sseDebounce!.isActive) {
            _sseDebounce = Timer(const Duration(seconds: 2), () {
              if (!_disposed && _sse == sse) {
                unawaited(refresh());
              }
            });
          }
        }
      },
      onError: (_) {},
    );
  }

  Future<void> refresh() async {
    final api = ref.read(oasisApiProvider);
    if (api == null || _disposed) return;
    try {
      final list = await api.getTelemetry();
      if (_disposed) return;
      _recordHashrate(list);
      state = AsyncData(list);
    } catch (e, st) {
      if (!_disposed && !state.hasValue) {
        state = AsyncError(e, st);
      }
    }
  }
}

final fleetProvider =
    AsyncNotifierProvider<FleetNotifier, List<MachineSummary>>(
  FleetNotifier.new,
);

/// Memoized telemetry derivation computed once per fleet update (never inside build()).
final derivedFleetProvider = Provider<List<DerivedMachine>>((ref) {
  final machines = ref.watch(fleetProvider).valueOrNull ?? const [];
  final offset = ref.read(serverClockOffsetProvider);
  final now = DateTime.now().toUtc().add(offset);
  return machines.map((m) => deriveMachine(m, now)).toList(growable: false);
});

/// Farm-filtered memoized fleet rows.
final scopedFleetProvider = Provider<List<DerivedMachine>>((ref) {
  final rows = ref.watch(derivedFleetProvider);
  final farmId = ref.watch(selectedFarmIdProvider);
  if (farmId == null) return rows;
  return rows
      .where((r) => r.farmId.isEmpty || r.farmId == farmId)
      .toList(growable: false);
});

/// Issue count watched solely by the dock notification badge.
final issueCountProvider = Provider<int>((ref) {
  final rows = ref.watch(derivedFleetProvider);
  var count = 0;
  for (final r in rows) {
    if (r.hasIssue) count++;
  }
  return count;
});

/// Memoized farm summary + sorted issue list so OverviewPage never recomputes in build().
final farmSummaryProvider = Provider<
    ({
      FarmSummary summary,
      List<DerivedMachine> attention,
      double price,
      FarmModel? activeFarm,
    })>((ref) {
  final rows = ref.watch(scopedFleetProvider);
  final farms = ref.watch(farmsProvider).valueOrNull ?? const <FarmModel>[];
  final selectedFarmId = ref.watch(selectedFarmIdProvider);
  FarmModel? activeFarm;
  if (selectedFarmId != null) {
    for (final f in farms) {
      if (f.id == selectedFarmId) {
        activeFarm = f;
        break;
      }
    }
  }
  final price = activeFarm?.electricityPrice ??
      (farms.isNotEmpty ? farms.first.electricityPrice : 0.56);
  final attention = rows.where((r) => r.hasIssue).toList()
    ..sort((a, b) => (a.online ? 1 : 0).compareTo(b.online ? 1 : 0));
  return (
    summary: computeFarmSummary(rows, ratePerKwh: price),
    attention: attention,
    price: price,
    activeFarm: activeFarm,
  );
});

/// Memoized per-flight-sheet machine usage count so FlightsPage doesn't watch raw fleet telemetry.
final flightSheetUsageProvider = Provider<Map<String, int>>((ref) {
  final rows = ref.watch(derivedFleetProvider);
  final inUse = <String, int>{};
  for (final r in rows) {
    final usedIds = <String>{};
    for (final inst in r.raw.mining ?? const []) {
      if (inst is Map<String, dynamic>) {
        final sid = inst['sheet_id'] as String?;
        if (sid != null && sid.isNotEmpty) usedIds.add(sid);
      }
    }
    for (final id in usedIds) {
      inUse[id] = (inUse[id] ?? 0) + 1;
    }
  }
  return inUse;
});

/// Cached auto-disposed job detail provider (replaces FutureBuilder inside build()).
final jobDetailProvider =
    FutureProvider.autoDispose.family<JobModel?, String>((ref, jobId) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return null;
  return api.getJob(jobId);
});

/// Instant cached lookup for 0ms Frame-0 MachineDetailPage rendering.
final cachedMachineProvider =
    Provider.family<MachineSummary?, String>((ref, id) {
  final list = ref.watch(fleetProvider).valueOrNull;
  if (list == null) return null;
  for (final m in list) {
    if (m.id == id) return m;
  }
  return null;
});

final machineDetailProvider =
    FutureProvider.family<MachineSummary?, String>((ref, id) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return null;
  return api.getMachine(id);
});

final ocTemplatesProvider =
    FutureProvider.family<List<OCTemplateModel>, String?>((ref, farmId) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listOCTemplates(farmId: farmId);
});

final recentHashrateProvider = StateProvider<List<double>>((ref) => const []);

final walletsProvider = FutureProvider<List<WalletModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listWallets();
});

final adaptersProvider = FutureProvider<List<AdapterInfoModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listAdapters();
});

final poolsProvider = FutureProvider<List<PoolPresetModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listPools();
});

final machineMessagesProvider =
    FutureProvider.family<List<MachineEventModel>, String>(
        (ref, machineId) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listMachineMessages(machineId);
});

final fleetHistoryProvider = FutureProvider.family<
    FleetHistoryModel,
    ({String? farmId, String? coin, int hours})>((ref, args) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return FleetHistoryModel(hours: args.hours);
  return api.getFleetHistory(
    farmId: args.farmId,
    coin: args.coin,
    hours: args.hours,
  );
});

final machineHistoryProvider = FutureProvider.family<
    ({List<HistorySample> mining, List<HistorySample> system}),
    ({String machineId, int hours})>((ref, args) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) {
    return (mining: const <HistorySample>[], system: const <HistorySample>[]);
  }
  final results = await Future.wait([
    api.listMachineHistory(args.machineId, kind: 'mining', hours: args.hours),
    api.listMachineHistory(args.machineId, kind: 'system', hours: args.hours),
  ]);
  return (mining: results[0], system: results[1]);
});

final flightSheetsProvider = FutureProvider<List<FlightSheetModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listFlightSheets();
});

final schedulesProvider = FutureProvider<List<ScheduleModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  final farmId = ref.watch(selectedFarmIdProvider);
  return api.listSchedules(farmId: farmId);
});

final jobsProvider = FutureProvider<List<JobModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listJobs(limit: 40);
});

final bmcSensorsProvider =
    FutureProvider.family<List<BMCSensorModel>, String>((ref, machineId) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.getBMCSensors(machineId);
});

final biosSnapshotProvider =
    FutureProvider.family<Map<String, dynamic>?, String>((ref, machineId) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return null;
  return api.getBIOSSnapshot(machineId);
});

final devicesProvider = FutureProvider<List<DeviceSessionModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.listDevices();
});

class AlertRuleNotifier extends AsyncNotifier<AlertRuleModel?> {
  @override
  Future<AlertRuleModel?> build() async {
    final api = ref.watch(oasisApiProvider);
    if (api == null) return null;
    return api.getAlertRules();
  }

  Future<void> save(AlertRuleModel rule) async {
    final api = ref.read(oasisApiProvider);
    if (api == null) return;
    final saved = await api.updateAlertRules(rule);
    state = AsyncData(saved);
  }
}

final alertRuleProvider =
    AsyncNotifierProvider<AlertRuleNotifier, AlertRuleModel?>(
  AlertRuleNotifier.new,
);

final alertDeliveriesProvider =
    FutureProvider<List<AlertDeliveryModel>>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return const [];
  return api.getAlertDeliveries();
});

final alertChannelsProvider = FutureProvider<AlertChannelsModel?>((ref) async {
  final api = ref.watch(oasisApiProvider);
  if (api == null) return null;
  return api.getAlertChannels();
});
