import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:oasis_mobile/api/generated/oasis_api.dart';
import 'package:oasis_mobile/core/clock/server_clock_provider.dart';
import 'package:oasis_mobile/core/native_nav_bridge.dart';
import 'package:oasis_mobile/core/network/api_client.dart';
import 'package:oasis_mobile/core/providers.dart';
import 'package:oasis_mobile/core/push/push_service.dart';
import 'package:oasis_mobile/core/storage/secure_store.dart';
import 'package:oasis_mobile/core/theme.dart';
import 'package:oasis_mobile/core/updater/app_updater.dart';
import 'package:oasis_mobile/features/alerts/alerts_page.dart';
import 'package:oasis_mobile/features/control/flights_page.dart';
import 'package:oasis_mobile/features/fleet/fleet_model.dart';
import 'package:oasis_mobile/features/fleet/machines_page.dart';
import 'package:oasis_mobile/features/machine/machine_detail_page.dart';
import 'package:oasis_mobile/features/settings/more_page.dart';
import 'package:oasis_mobile/main.dart';
import 'package:oasis_mobile/widgets/oasis_glass_motion.dart';
import 'package:oasis_mobile/widgets/oasis_push_banner.dart';
import 'package:oasis_mobile/widgets/oasis_ui.dart';

class _FakeSecureStore extends SecureStore {
  final List<ServerProfile> servers;
  String? activeId;

  _FakeSecureStore({this.servers = const [], this.activeId});

  @override
  Future<List<ServerProfile>> loadServers() async => servers;

  @override
  Future<void> saveServers(List<ServerProfile> servers) async {}

  @override
  Future<String?> getActiveServerId() async => activeId;

  @override
  Future<void> setActiveServerId(String id) async {
    activeId = id;
  }
}

class _FakeFleetNotifier extends FleetNotifier {
  final List<MachineSummary> initial;
  _FakeFleetNotifier(this.initial);

  @override
  Future<List<MachineSummary>> build() async => initial;
}

void main() {
  final fixedNow = DateTime.utc(2026, 12, 23, 8, 0, 0);

  final rtxMachine = MachineSummary(
    id: 'wsl-3070ti',
    farmId: 'farm-1',
    name: 'wsl-rig-01',
    host: '127.0.0.1',
    groupName: 'WSL2',
    online: true,
    offlineReason: '',
    agentVersion: '2.0.0',
    sensorCount: 0,
    hardware: const {
      'board': 'WSL2 Virtual Board',
      'bios': 'UEFI',
      'os': 'Ubuntu 24.04 LTS',
      'kernel': '6.18.33.2-microsoft-standard-WSL2',
      'cpu': {
        'model': 'AMD Ryzen 9 7950X 16-Core Processor',
        'logical_cpus': 32,
        'aes': true,
      },
      'gpus': [
        {
          'id': 'gpu-0',
          'bus': 1,
          'bus_id': '01:00.0',
          'vendor': 'nvidia',
          'sub_vendor': 'Colorful',
          'model': 'NVIDIA GeForce RTX 3070 Ti',
          'vram_mb': 8192,
          'mem_type': 'GDDR6X',
          'vbios': '94.04.5a.40.4d',
          'power_min_w': 100,
          'power_default_w': 290,
          'power_max_w': 310,
        },
      ],
      'gpu_drivers': {'nvidia': '610.62'},
      'nics': [
        {'address': '172.18.98.206', 'mac': '00:15:5d:01:02:03'},
      ],
    },
    system: const {
      'uptime_sec': 7200,
      'logical_cpus': 32,
      'gpus': [
        {
          'id': 'gpu-0',
          'bus': 1,
          'temp_c': 43,
          'fan_pct': 32,
          'power_w': 80.99,
          'core_mhz': 1770,
          'mem_mhz': 9501,
        },
      ],
    },
  );

  group('fleet_model telemetry derivation & formatting', () {
    test('merges 8-GPU CMP 170HX static metadata, PCI bus hashrates, power & drivers', () {
      final hwGpus = List.generate(
        8,
        (i) => {
          'id': 'gpu-$i',
          'bus': i + 1,
          'bus_id': '${(i + 1).toRadixString(16).padLeft(2, '0')}:00.0',
          'vendor': 'nvidia',
          'sub_vendor': 'NVIDIA',
          'model': 'GA100 [CMP 170HX 8GB]',
          'vbios': '92.00.6D.00.0A',
          'mem_type': 'HBM2',
          'mem_vendor': 'Hynix',
          'vram_mb': 65536,
          'power_min_w': 100,
          'power_default_w': 250,
          'power_max_w': 300,
        },
      );

      final sysGpus = List.generate(
        8,
        (i) => {
          'id': 'gpu-$i',
          'bus': i + 1,
          'temp_c': i == 7 ? 86 : 62 + i,
          'fan_pct': 70,
          'power_w': 180.0,
          'core_mhz': 150,
          'mem_mhz': 0,
        },
      );

      final machine = MachineSummary(
        id: 'rig-001',
        farmId: 'farm-1',
        name: '001',
        host: '192.168.1.68',
        groupName: '5700',
        online: true,
        offlineReason: '',
        agentVersion: '0.6-229',
        sensorCount: 0,
        policy: const {'gpu_temp_limit_c': 85},
        hardware: {
          'board': 'AI-8PLUS INTEL',
          'bios': '5.11 07/12/2024',
          'os': 'linux',
          'kernel': '6.10.0-hiveos #14',
          'cpu': {
            'model': 'Intel(R) Xeon(R) CPU E5-2676 v3 @ 2.40GHz',
            'logical_cpus': 48,
            'aes': true,
          },
          'gpus': hwGpus,
          'gpu_drivers': {'nvidia': '610.43.03'},
          'nics': [
            {'address': '192.168.1.68', 'mac': '22:02:4d:07:94:a3'},
            {'address': '127.0.0.1', 'mac': '00:00:00:00:00:00'},
          ],
        },
        system: {
          'cpu_power_w': 65.0,
          'cpu_temp_c': 54.0,
          'logical_cpus': 48,
          'gpus': sysGpus,
          'gpu_drivers': {'amd': '5.7.3'},
          'addresses': ['172.17.0.1'],
        },
        mining: [
          {
            'instance': 'default',
            'miner_name': 'srbminer_custom',
            'phase': 'running',
            'desired': 'running',
            'process_alive': true,
            'stats': {
              'connected': true,
              'uptime_sec': 3665,
              'hashrate_hs': 8000.0,
              'coin': 'prl',
              'algorithm': 'pyrinhash',
              'gpu_hs': List.generate(8, (i) => {'bus': i + 1, 'hs': 1000.0 + i * 10}),
            },
          },
        ],
      );

      final derived = deriveMachine(machine, fixedNow);
      expect(derived.gpus.length, 8);
      expect(derived.gpus[0].busId, '01:00.0');
      expect(derived.gpus[0].subLabel, contains('PL 100 W, 250 W, 300 W'));
      expect(derived.gpus[3].hashrateHS, 1030.0);
      expect(derived.gpus[7].level, TempLevel.crit);
      expect(derived.powerW, 8 * 180.0 + 65.0);
      expect(derived.localIps, ['192.168.1.68', '172.17.0.1']);
      expect(derived.macAddrs, ['22:02:4d:07:94:a3']);

      final summary = computeFarmSummary([derived], ratePerKwh: 0.5);
      expect(summary.totalGpus, 8);
      expect(summary.hotGpus, 1);
      expect(summary.totalPowerW, 1505.0);
      expect(summary.dailyCostCny, closeTo((1505.0 / 1000.0) * 24.0 * 0.5, 0.0001));
    });

    test('FarmModel reads electricity_price_kwh from backend response', () {
      final f = FarmModel.fromJson({
        'id': 'f1',
        'name': '默认矿场',
        'farm_hash': 'abc',
        'electricity_price_kwh': 0.72,
      });
      expect(f.electricityPrice, 0.72);
    });
  });

  group('V1 flat Oasis console UI tests', () {
    testWidgets('5-tab OasisShell switches cleanly at 360x780 and 840x900', (tester) async {
      for (final size in const [Size(360, 780), Size(840, 900)]) {
        await tester.binding.setSurfaceSize(size);
        addTearDown(() => tester.binding.setSurfaceSize(null));

        int current = 0;
        await tester.pumpWidget(
          ProviderScope(
            overrides: [
              serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
              fleetProvider.overrideWith(() => _FakeFleetNotifier([rtxMachine])),
              farmsProvider.overrideWith((ref) async => const []),
              flightSheetsProvider.overrideWith((ref) async => const []),
              walletsProvider.overrideWith((ref) async => const []),
              alertDeliveriesProvider.overrideWith((ref) async => const []),
            ],
            child: MaterialApp(
              theme: OasisTheme.dark(),
              home: StatefulBuilder(
                builder: (_, setState) => OasisShell(
                  tab: current,
                  issueCount: 0,
                  onSelectTab: (i) => setState(() => current = i),
                  onSwitchServer: () {},
                ),
              ),
            ),
          ),
        );

        await tester.pumpAndSettle();
        expect(find.text('Oasis'), findsOneWidget);
        expect(tester.takeException(), isNull);

        await tester.tap(find.text('矿机').last);
        await tester.pumpAndSettle();
        expect(find.text('wsl-rig-01'), findsOneWidget);

        await tester.tap(find.text('飞行表').last);
        await tester.pumpAndSettle();

        await tester.tap(find.text('通知').last);
        await tester.pumpAndSettle();

        await tester.tap(find.text('更多').last);
        await tester.pumpAndSettle();
        expect(find.text('日程调度'), findsOneWidget);
        expect(tester.takeException(), isNull);
      }
    });

    testWidgets('MachineDetailPage renders real RTX 3070 Ti specs and 6 tabs', (tester) async {
      await tester.binding.setSurfaceSize(const Size(430, 960));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
            machineDetailProvider('wsl-3070ti').overrideWith((ref) async => rtxMachine),
            ocTemplatesProvider('farm-1').overrideWith((ref) async => const []),
            machineMessagesProvider('wsl-3070ti').overrideWith((ref) async => const []),
            bmcSensorsProvider('wsl-3070ti').overrideWith((ref) async => const []),
            biosSnapshotProvider('wsl-3070ti').overrideWith((ref) async => null),
          ],
          child: MaterialApp(
            theme: OasisTheme.dark(),
            home: const MachineDetailPage(machineId: 'wsl-3070ti'),
          ),
        ),
      );

      await tester.pumpAndSettle();
      expect(find.text('NVIDIA GeForce RTX 3070 Ti'), findsOneWidget);
      expect(find.text('01:00.0'), findsOneWidget);
      expect(find.textContaining('8192 MB'), findsOneWidget);
      expect(find.textContaining('Colorful'), findsOneWidget);
      expect(find.textContaining('GDDR6X'), findsOneWidget);
      expect(find.textContaining('94.04.5a.40.4d'), findsOneWidget);
      expect(find.textContaining('PL 100 W, 290 W, 310 W'), findsOneWidget);
      expect(find.textContaining('N 610.62'), findsOneWidget);

      await tester.scrollUntilVisible(
        find.text('AES加密'),
        200,
        scrollable: find.byType(Scrollable).first,
      );
      expect(find.text('AES加密'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });

    testWidgets('showOasisPushBanner renders flat V1 banner and dismisses on tap', (tester) async {
      var tapped = false;
      await tester.pumpWidget(
        MaterialApp(
          theme: OasisTheme.dark(),
          home: Scaffold(
            body: Builder(
              builder: (ctx) => Center(
                child: ElevatedButton(
                  onPressed: () => showOasisPushBanner(
                    ctx,
                    payload: const OasisPushPayload(
                      event: 'overheat',
                      title: 'GPU 温度告警',
                      body: 'rig-01 GPU0 达到 88°C',
                      route: '/machines/rig-01',
                    ),
                    onTap: () => tapped = true,
                  ),
                  child: const Text('Trigger Banner'),
                ),
              ),
            ),
          ),
        ),
      );

      await tester.tap(find.text('Trigger Banner'));
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 350));

      expect(find.text('高温告警'), findsOneWidget);
      expect(find.text('GPU 温度告警'), findsOneWidget);

      await tester.tap(find.text('GPU 温度告警'));
      await tester.pumpAndSettle();

      expect(tapped, isTrue);
      expect(find.text('GPU 温度告警'), findsNothing);
    });

    testWidgets('showOasisBottomSheet + OasisDepthBackdrop open and dismiss cleanly', (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          theme: OasisTheme.dark(),
          builder: (context, child) => MediaQuery(
            data: MediaQuery.of(context).copyWith(disableAnimations: true),
            child: child!,
          ),
          home: OasisDepthBackdrop(
            child: Scaffold(
              body: Builder(
                builder: (ctx) => Center(
                  child: ElevatedButton(
                    onPressed: () => showOasisBottomSheet<void>(
                      context: ctx,
                      builder: (sheetCtx) => GlassBottomSheetShell(
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            const Text('Glass Sheet Body'),
                            TextButton(
                              onPressed: () => Navigator.of(sheetCtx).pop(),
                              child: const Text('Dismiss Sheet'),
                            ),
                          ],
                        ),
                      ),
                    ),
                    child: const Text('Open Glass Sheet'),
                  ),
                ),
              ),
            ),
          ),
        ),
      );

      await tester.tap(find.text('Open Glass Sheet'));
      await tester.pumpAndSettle();
      expect(find.text('Glass Sheet Body'), findsOneWidget);

      await tester.tap(find.text('Dismiss Sheet'));
      await tester.pumpAndSettle();
      expect(find.text('Glass Sheet Body'), findsNothing);
      expect(tester.takeException(), isNull);
    });

    test('ServerListNotifier restores saved active server cleanly', () async {
      final store = _FakeSecureStore(
        servers: const [
          ServerProfile(id: 's1', name: 'Primary', baseUrl: 'https://a.local'),
          ServerProfile(id: 's2', name: 'Backup', baseUrl: 'https://b.local'),
        ],
        activeId: 's2',
      );
      final container = ProviderContainer(
        overrides: [secureStoreProvider.overrideWithValue(store)],
      );
      addTearDown(container.dispose);

      final list = await container.read(serverListProvider.future);
      expect(list.length, 2);
      expect(container.read(activeServerIdProvider), 's2');
      expect(container.read(activeServerProvider)?.name, 'Backup');
    });

    test('AlertDeliveryModel parses rich payload & PushService deduplicates IDs', () {
      final d = AlertDeliveryModel.fromJson({
        'id': 'del-1',
        'code': 'machine.offline',
        'platform': 'stream',
        'status': 'sent',
        'machine_ids': ['m-1'],
        'payload': {
          'title': '矿机 wsl-rig-01 已离线',
          'body': '最后在线 23:10 · 点击查看详情',
          'route': '/machines/m-1',
        },
        'created_at': '2026-12-23T15:10:00Z',
      });
      expect(d.eventKind, 'offline');
      expect(d.title, '矿机 wsl-rig-01 已离线');
      expect(d.body, contains('最后在线 23:10'));
      expect(d.route, '/machines/m-1');

      PushService.instance.resetForTest();
      expect(PushService.instance.markSeen('del-1'), isTrue);
      expect(PushService.instance.markSeen('del-1'), isFalse);
      expect(PushService.instance.markSeen('del-2'), isTrue);
    });

    test('AlertChannelsModel parses server APNs/FCM readiness and masked devices', () {
      final ch = AlertChannelsModel.fromJson({
        'apns_configured': true,
        'apns_bundle_id': 'ops.oasis.oasisMobile',
        'fcm_configured': true,
        'fcm_project_id': 'oasis-prod',
        'proxy_configured': true,
        'registered_devices': [
          {
            'platform': 'android',
            'apns_sandbox': false,
            'token_prefix': 'fcm12345...',
          },
        ],
      });
      expect(ch.apnsConfigured, isTrue);
      expect(ch.apnsBundleId, 'ops.oasis.oasisMobile');
      expect(ch.fcmConfigured, isTrue);
      expect(ch.fcmProjectId, 'oasis-prod');
      expect(ch.proxyConfigured, isTrue);
      expect(ch.registeredDevices.single.tokenPrefix, 'fcm12345...');
    });

    testWidgets('AlertsPage displays channel status pills and rich alert rows', (tester) async {
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            sseConnectedProvider.overrideWith((ref) => true),
            alertChannelsProvider.overrideWith(
              (ref) async => const AlertChannelsModel(
                apnsConfigured: true,
                fcmConfigured: true,
                proxyConfigured: false,
                registeredDevices: [
                  RegisteredPushDeviceModel(
                    platform: 'android',
                    apnsSandbox: false,
                    tokenPrefix: 'abc12345...',
                  ),
                ],
              ),
            ),
            alertDeliveriesProvider.overrideWith(
              (ref) async => const [
                AlertDeliveryModel(
                  id: 'd1',
                  code: 'alert.test',
                  platform: 'stream',
                  status: 'sent',
                  machineCount: 0,
                  payload: {
                    'title': 'Oasis 测试推送',
                    'body': '推送链路已连通。',
                    'route': '/alerts',
                  },
                  createdAt: '2026-12-23T15:12:00Z',
                ),
              ],
            ),
          ],
          child: MaterialApp(
            theme: OasisTheme.dark(),
            home: const AlertsPage(),
          ),
        ),
      );
      await tester.pumpAndSettle();
      // First screen is clean alert feed with diagnostics collapsed into AppBar pill.
      expect(find.text('Oasis 测试推送'), findsOneWidget);
      expect(find.text('推送链路已连通。'), findsOneWidget);
      final diagPill = find.text('通道异常').evaluate().isNotEmpty
          ? find.text('通道异常')
          : find.text('通道正常');
      expect(diagPill, findsOneWidget);
      await tester.tap(diagPill);
      await tester.pumpAndSettle();
      expect(find.text('通道诊断与测试'), findsOneWidget);
      expect(find.text('SSE 实时'), findsOneWidget);
      expect(find.text('FCM 已配'), findsOneWidget);
      expect(find.text('APNs 已配'), findsOneWidget);
      expect(find.text('云设备 1'), findsOneWidget);
      expect(find.text('服务端测试'), findsOneWidget);
      expect(find.text('通知栏测试'), findsOneWidget);
      expect(tester.takeException(), isNull);
    });
  });

  group('buildOasisDio persistent session refresh', () {
    test('network error / 503 during refresh preserves login session', () async {
      var expiredCalls = 0;
      final dio = buildOasisDio(
        baseUrl: 'http://test.local',
        getAccessToken: () => 'old-access',
        getRefreshToken: () => 'refresh-1',
        onTokensUpdated: (_, __) async {},
        onServerTime: (_) {},
        onSessionExpired: () async => expiredCalls++,
        httpClientAdapter: _StubAdapter((opts) async => _jsonResp(401, {'detail': 'expired'})),
        refreshHttpClientAdapter: _StubAdapter((opts) async => _jsonResp(503, {'detail': 'down'})),
      );

      await expectLater(dio.get('/api/v1/telemetry'), throwsA(isA<DioException>()));
      expect(expiredCalls, 0);

      // Network timeout also preserves session.
      final dioNet = buildOasisDio(
        baseUrl: 'http://test.local',
        getAccessToken: () => 'old-access',
        getRefreshToken: () => 'refresh-1',
        onTokensUpdated: (_, __) async {},
        onServerTime: (_) {},
        onSessionExpired: () async => expiredCalls++,
        httpClientAdapter: _StubAdapter((opts) async => _jsonResp(401, {'detail': 'expired'})),
        refreshHttpClientAdapter: _StubAdapter((opts) async {
          throw DioException.connectionTimeout(
            timeout: const Duration(seconds: 1),
            requestOptions: opts,
          );
        }),
      );
      await expectLater(dioNet.get('/api/v1/telemetry'), throwsA(isA<DioException>()));
      expect(expiredCalls, 0);
    });

    test('explicit 401 from refresh clears login session', () async {
      var expiredCalls = 0;
      final dio = buildOasisDio(
        baseUrl: 'http://test.local',
        getAccessToken: () => 'old-access',
        getRefreshToken: () => 'revoked-refresh',
        onTokensUpdated: (_, __) async {},
        onServerTime: (_) {},
        onSessionExpired: () async => expiredCalls++,
        httpClientAdapter: _StubAdapter((opts) async => _jsonResp(401, {'detail': 'expired'})),
        refreshHttpClientAdapter: _StubAdapter((opts) async => _jsonResp(401, {'detail': 'revoked'})),
      );

      await expectLater(dio.get('/api/v1/telemetry'), throwsA(isA<DioException>()));
      expect(expiredCalls, 1);
    });

    test('concurrent 401 requests trigger ONLY ONE refresh and both succeed', () async {
      var access = 'old-access';
      var refresh = 'refresh-1';
      var refreshCalls = 0;
      var expiredCalls = 0;

      final dio = buildOasisDio(
        baseUrl: 'http://test.local',
        getAccessToken: () => access,
        getRefreshToken: () => refresh,
        onTokensUpdated: (a, r) async {
          access = a;
          refresh = r;
        },
        onServerTime: (_) {},
        onSessionExpired: () async => expiredCalls++,
        httpClientAdapter: _StubAdapter((opts) async {
          if (opts.headers['Authorization'] == 'Bearer new-access') {
            return _jsonResp(200, {'ok': true, 'path': opts.path});
          }
          await Future<void>.delayed(const Duration(milliseconds: 20));
          return _jsonResp(401, {'detail': 'expired'});
        }),
        refreshHttpClientAdapter: _StubAdapter((opts) async {
          refreshCalls++;
          await Future<void>.delayed(const Duration(milliseconds: 20));
          return _jsonResp(200, {
            'access_token': 'new-access',
            'refresh_token': 'refresh-2',
          });
        }),
      );

      final results = await Future.wait([
        dio.get('/api/v1/a'),
        dio.get('/api/v1/b'),
      ]);
      expect(results[0].statusCode, 200);
      expect(results[1].statusCode, 200);
      expect(refreshCalls, 1);
      expect(expiredCalls, 0);
      expect(access, 'new-access');
      expect(refresh, 'refresh-2');
    });
  });

  group('iPhone Duo adaptive sidebar & back button', () {
    Widget buildShellApp({
      required Size size,
      EdgeInsets padding = EdgeInsets.zero,
      int initialTab = 0,
      ValueChanged<int>? onTabChanged,
    }) {
      return ProviderScope(
        overrides: [
          serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
          fleetProvider.overrideWith(() => _FakeFleetNotifier([rtxMachine])),
          farmsProvider.overrideWith((ref) async => const []),
          flightSheetsProvider.overrideWith((ref) async => const []),
          walletsProvider.overrideWith((ref) async => const []),
          alertDeliveriesProvider.overrideWith((ref) async => const []),
        ],
        child: MaterialApp(
          theme: OasisTheme.dark(),
          builder: (context, child) => MediaQuery(
            data: MediaQuery.of(context).copyWith(size: size, padding: padding),
            child: child!,
          ),
          home: _StatefulShellHost(
            initialTab: initialTab,
            onTabChanged: onTabChanged,
          ),
        ),
      );
    }

    testWidgets('compact cover screen (390x844) uses GlassFloatingDock', (tester) async {
      await tester.binding.setSurfaceSize(const Size(390, 844));
      addTearDown(() => tester.binding.setSurfaceSize(null));

      await tester.pumpWidget(buildShellApp(size: const Size(390, 844)));
      await tester.pumpAndSettle();

      expect(find.byType(GlassFloatingDock), findsOneWidget);
      expect(find.byType(GlassSideRail), findsNothing);
      expect(tester.takeException(), isNull);
    });

    testWidgets(
      'unfolded inner display (840x900) with asymmetric SafeArea uses GlassSideRail',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(840, 900));
        addTearDown(() => tester.binding.setSurfaceSize(null));

        await tester.pumpWidget(
          buildShellApp(
            size: const Size(840, 900),
            padding: const EdgeInsets.only(left: 34, right: 12, top: 24, bottom: 20),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.byType(GlassSideRail), findsOneWidget);
        expect(find.byType(GlassFloatingDock), findsNothing);
        expect(tester.takeException(), isNull);

        for (final label in const ['矿机', '飞行表', '通知', '更多', '总览']) {
          await tester.tap(find.text(label).last);
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull);
        }
      },
    );

    testWidgets(
      'mid-session fold -> unfold resize preserves active tab index',
      (tester) async {
        final tabKey = GlobalKey<_StatefulShellHostState>();
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(390, 844);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          ProviderScope(
            overrides: [
              serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
              fleetProvider.overrideWith(() => _FakeFleetNotifier([rtxMachine])),
              farmsProvider.overrideWith((ref) async => const []),
              flightSheetsProvider.overrideWith((ref) async => const []),
              walletsProvider.overrideWith((ref) async => const []),
              alertDeliveriesProvider.overrideWith((ref) async => const []),
            ],
            child: MaterialApp(
              theme: OasisTheme.dark(),
              home: _StatefulShellHost(key: tabKey, initialTab: 0),
            ),
          ),
        );
        await tester.pumpAndSettle();
        expect(find.byType(GlassFloatingDock), findsOneWidget);
        expect(find.byType(GlassSideRail), findsNothing);

        await tester.tap(find.text('飞行表').last);
        await tester.pumpAndSettle();
        expect(tabKey.currentState!.current, 2);

        // Unfold mid-session without rebuilding host state.
        tester.view.physicalSize = const Size(840, 900);
        await tester.pumpAndSettle();
        expect(find.byType(GlassSideRail), findsOneWidget);
        expect(find.byType(GlassFloatingDock), findsNothing);
        expect(tabKey.currentState!.current, 2);
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'unfolded iPhone Duo sub-page shows GlassSubPageBackRail and pops on thumb back tap',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(840, 900));
        addTearDown(() => tester.binding.setSurfaceSize(null));

        await tester.pumpWidget(
          ProviderScope(
            overrides: [
              serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
              machineDetailProvider('wsl-3070ti').overrideWith((ref) async => rtxMachine),
              ocTemplatesProvider('farm-1').overrideWith((ref) async => const []),
              machineMessagesProvider('wsl-3070ti').overrideWith((ref) async => const []),
              bmcSensorsProvider('wsl-3070ti').overrideWith((ref) async => const []),
              biosSnapshotProvider('wsl-3070ti').overrideWith((ref) async => null),
            ],
            child: MaterialApp(
              theme: OasisTheme.dark(),
              home: Scaffold(
                body: Builder(
                  builder: (ctx) => Center(
                    child: ElevatedButton(
                      onPressed: () => Navigator.of(ctx).push(
                        OasisPageRoute<void>(
                          builder: (_) => const MachineDetailPage(machineId: 'wsl-3070ti'),
                        ),
                      ),
                      child: const Text('Open Detail'),
                    ),
                  ),
                ),
              ),
            ),
          ),
        );

        await tester.pumpAndSettle();
        await tester.tap(find.text('Open Detail'));
        await tester.pumpAndSettle();

        expect(find.byType(GlassSubPageBackRail), findsOneWidget);
        expect(find.byKey(const Key('duo_back_button')), findsOneWidget);
        expect(find.text('返回'), findsOneWidget);
        expect(tester.takeException(), isNull);

        await tester.tap(find.byKey(const Key('duo_back_button')));
        await tester.pumpAndSettle();

        expect(find.text('Open Detail'), findsOneWidget);
        expect(find.byType(GlassSubPageBackRail), findsNothing);
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'folded iPhone Duo (430x625, right: 84) docks GlassSideRail on right edge & switches all 5 tabs',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(430, 625);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          buildShellApp(
            size: const Size(430, 625),
            padding: const EdgeInsets.only(right: 84, bottom: 16),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.byType(GlassSideRail), findsOneWidget);
        expect(find.byType(GlassFloatingDock), findsNothing);
        expect(
          find.descendant(
            of: find.byType(GlassSideRail),
            matching: find.byType(GlisseGlassSurface),
          ),
          findsOneWidget,
        );
        final rect = tester.getRect(find.byType(GlassSideRail));
        expect(rect.right, closeTo(430.0, 0.5));
        expect(rect.left, greaterThanOrEqualTo(340.0));
        expect(tester.takeException(), isNull);

        for (final label in const ['矿机', '飞行表', '通知', '更多', '总览']) {
          await tester.tap(find.text(label).last);
          await tester.pumpAndSettle();
          expect(tester.takeException(), isNull);
        }
      },
    );

    testWidgets(
      'unfolded iPhone Duo (840x880, right: 84) docks GlassSideRail on right system edge',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(840, 880);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          buildShellApp(
            size: const Size(840, 880),
            padding: const EdgeInsets.only(right: 84, bottom: 16),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.byType(GlassSideRail), findsOneWidget);
        expect(find.byType(GlassFloatingDock), findsNothing);
        final railRect = tester.getRect(find.byType(GlassSideRail));
        expect(railRect.right, closeTo(840.0, 0.5));
        expect(railRect.left, greaterThanOrEqualTo(750.0));
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'unfolded iPhone Duo sub-page (840x880, right: 84) docks GlassSubPageBackRail on right system edge',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(840, 880);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          ProviderScope(
            overrides: [
              serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
              machineDetailProvider('wsl-3070ti').overrideWith((ref) async => rtxMachine),
              ocTemplatesProvider('farm-1').overrideWith((ref) async => const []),
              machineMessagesProvider('wsl-3070ti').overrideWith((ref) async => const []),
              bmcSensorsProvider('wsl-3070ti').overrideWith((ref) async => const []),
              biosSnapshotProvider('wsl-3070ti').overrideWith((ref) async => null),
            ],
            child: MaterialApp(
              theme: OasisTheme.dark(),
              builder: (context, child) => MediaQuery(
                data: MediaQuery.of(context).copyWith(
                  size: const Size(840, 880),
                  padding: const EdgeInsets.only(right: 84, bottom: 16),
                ),
                child: child!,
              ),
              home: Scaffold(
                body: Builder(
                  builder: (ctx) => Center(
                    child: ElevatedButton(
                      onPressed: () => Navigator.of(ctx).push(
                        OasisPageRoute<void>(
                          builder: (_) => const MachineDetailPage(machineId: 'wsl-3070ti'),
                        ),
                      ),
                      child: const Text('Open Detail'),
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
        await tester.pumpAndSettle();
        await tester.tap(find.text('Open Detail'));
        await tester.pumpAndSettle();

        final backRailRect = tester.getRect(find.byType(GlassSubPageBackRail));
        expect(backRailRect.right, closeTo(840.0, 0.5));
        expect(backRailRect.left, greaterThanOrEqualTo(750.0));
        expect(find.byKey(const Key('duo_back_button')), findsOneWidget);
        expect(tester.takeException(), isNull);

        await tester.tap(find.byKey(const Key('duo_back_button')));
        await tester.pumpAndSettle();
        expect(find.text('Open Detail'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'folded iPhone Duo sub-page (430x625, right: 84) docks GlassSubPageBackRail on right edge & pops',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(430, 625);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          ProviderScope(
            overrides: [
              serverClockProvider.overrideWith((ref) => Stream.value(fixedNow)),
              machineDetailProvider('wsl-3070ti').overrideWith((ref) async => rtxMachine),
              ocTemplatesProvider('farm-1').overrideWith((ref) async => const []),
              machineMessagesProvider('wsl-3070ti').overrideWith((ref) async => const []),
              bmcSensorsProvider('wsl-3070ti').overrideWith((ref) async => const []),
              biosSnapshotProvider('wsl-3070ti').overrideWith((ref) async => null),
            ],
            child: MaterialApp(
              theme: OasisTheme.dark(),
              builder: (context, child) => MediaQuery(
                data: MediaQuery.of(context).copyWith(
                  size: const Size(430, 625),
                  padding: const EdgeInsets.only(right: 84, bottom: 16),
                ),
                child: child!,
              ),
              home: Scaffold(
                body: Builder(
                  builder: (ctx) => Center(
                    child: ElevatedButton(
                      onPressed: () => Navigator.of(ctx).push(
                        OasisPageRoute<void>(
                          builder: (_) => const MachineDetailPage(machineId: 'wsl-3070ti'),
                        ),
                      ),
                      child: const Text('Open Detail'),
                    ),
                  ),
                ),
              ),
            ),
          ),
        );

        await tester.pumpAndSettle();
        await tester.tap(find.text('Open Detail'));
        await tester.pumpAndSettle();

        final backRailRect = tester.getRect(find.byType(GlassSubPageBackRail));
        expect(backRailRect.right, closeTo(430.0, 0.5));
        expect(backRailRect.left, greaterThanOrEqualTo(340.0));
        expect(
          find.descendant(
            of: find.byType(GlassSubPageBackRail),
            matching: find.byType(GlisseGlassSurface),
          ),
          findsOneWidget,
        );
        expect(find.byKey(const Key('duo_back_button')), findsOneWidget);
        expect(tester.takeException(), isNull);

        await tester.tap(find.byKey(const Key('duo_back_button')));
        await tester.pumpAndSettle();
        expect(find.text('Open Detail'), findsOneWidget);
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'rotated folded iPhone Duo (430x625, left: 84) docks GlassSideRail on left edge',
      (tester) async {
        tester.view.devicePixelRatio = 1.0;
        tester.view.physicalSize = const Size(430, 625);
        addTearDown(tester.view.reset);

        await tester.pumpWidget(
          buildShellApp(
            size: const Size(430, 625),
            padding: const EdgeInsets.only(left: 84, bottom: 16),
          ),
        );
        await tester.pumpAndSettle();

        expect(find.byType(GlassSideRail), findsOneWidget);
        expect(find.byType(GlassFloatingDock), findsNothing);
        expect(
          find.descendant(
            of: find.byType(GlassSideRail),
            matching: find.byType(GlisseGlassSurface),
          ),
          findsOneWidget,
        );
        final rect = tester.getRect(find.byType(GlassSideRail));
        expect(rect.left, closeTo(0.0, 0.5));
        expect(rect.right, lessThanOrEqualTo(90.0));
        expect(tester.takeException(), isNull);
      },
    );

    testWidgets(
      'OverviewPage quick action tiles are centered horizontally inside each panel',
      (tester) async {
        await tester.binding.setSurfaceSize(const Size(390, 844));
        addTearDown(() => tester.binding.setSurfaceSize(null));

        await tester.pumpWidget(buildShellApp(size: const Size(390, 844)));
        await tester.pumpAndSettle();

        for (final label in const ['批量操作', '应用飞行表', '任务进度']) {
          final textFinder = find.text(label);
          expect(textFinder, findsOneWidget);
          final textRect = tester.getRect(textFinder);
          final panelFinder = find.ancestor(
            of: textFinder,
            matching: find.byType(OasisPanel),
          ).first;
          final panelRect = tester.getRect(panelFinder);
          expect(
            (textRect.center.dx - panelRect.center.dx).abs(),
            lessThanOrEqualTo(1.5),
            reason: '$label should be horizontally centered inside its OasisPanel',
          );
        }
        expect(tester.takeException(), isNull);
      },
    );
  });

  group('NativeNavBridge regression guards', () {
    const channel = MethodChannel('ops.oasis.oasis_mobile/native_nav');

    setUp(() {
      NativeNavBridge.instance.resetForTest();
    });

    tearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(channel, null);
      NativeNavBridge.instance.resetForTest();
    });

    testWidgets(
      'onNativeTabSelected switches tab without echoing setTab back to native',
      variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.iOS}),
      (tester) async {
        final calls = <MethodCall>[];
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(channel, (call) async {
          calls.add(call);
          if (call.method == 'isSupported') return true;
          return null;
        });

        int? selectedTab;
        var popCount = 0;
        await NativeNavBridge.instance.init(
          onTabSelected: (idx) => selectedTab = idx,
          onNativePop: () => popCount++,
        );
        calls.clear();

        // Simulate native tab selection callback from UIKit.
        final encoded = const StandardMethodCodec().encodeMethodCall(
          const MethodCall('onNativeTabSelected', 2),
        );
        await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .handlePlatformMessage(channel.name, encoded, (_) {});
        await tester.pump();

        expect(selectedTab, 2);
        expect(
          calls.where((c) => c.method == 'setTab'),
          isEmpty,
          reason: 'onNativeTabSelected must not echo setTab back to native',
        );

        // Calling setTab with the same index already set by native is a no-op.
        await NativeNavBridge.instance.setTab(2);
        expect(calls.where((c) => c.method == 'setTab'), isEmpty);

        // Multi-step native pop invokes callback the requested number of times.
        final popMsg = const StandardMethodCodec().encodeMethodCall(
          const MethodCall('onNativePop', 2),
        );
        await TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .handlePlatformMessage(channel.name, popMsg, (_) {});
        expect(popCount, 2);
      },
    );

    testWidgets(
      'setTab deduplicates consecutive identical indices',
      variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.iOS}),
      (tester) async {
      final calls = <MethodCall>[];
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
          .setMockMethodCallHandler(channel, (call) async {
        calls.add(call);
        if (call.method == 'isSupported') return true;
        return null;
      });

      await NativeNavBridge.instance.init(
        onTabSelected: (_) {},
        onNativePop: () {},
      );
      calls.clear();

      await NativeNavBridge.instance.setTab(1);
      await NativeNavBridge.instance.setTab(1);
      await NativeNavBridge.instance.setTab(3);
      await NativeNavBridge.instance.setTab(3);

      expect(
        calls.where((c) => c.method == 'setTab').map((c) => c.arguments).toList(),
        [1, 3],
      );
    });

    testWidgets(
      'OasisNativeNavObserver syncs PageRoute depth and ignores dialogs/sheets',
      variant: const TargetPlatformVariant(<TargetPlatform>{TargetPlatform.iOS}),
      (tester) async {
        final depthCalls = <int>[];
        TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger
            .setMockMethodCallHandler(channel, (call) async {
          if (call.method == 'isSupported') return true;
          if (call.method == 'setNavDepth') {
            depthCalls.add((call.arguments as num).toInt());
          }
          return null;
        });

        await NativeNavBridge.instance.init(
          onTabSelected: (_) {},
          onNativePop: () {},
        );
        depthCalls.clear();

        final navKey = GlobalKey<NavigatorState>();
        await tester.pumpWidget(
          MaterialApp(
            navigatorKey: navKey,
            navigatorObservers: [OasisNativeNavObserver()],
            home: const Scaffold(body: Text('Root')),
          ),
        );
        await tester.pumpAndSettle();

        // Opening and closing a dialog should NOT emit setNavDepth.
        showDialog<void>(
          context: navKey.currentContext!,
          builder: (_) => const AlertDialog(title: Text('Dialog')),
        );
        await tester.pumpAndSettle();
        navKey.currentState!.pop();
        await tester.pumpAndSettle();
        expect(depthCalls, isEmpty);

        // Pushing a PageRoute increments depth to 1, popping decrements to 0.
        navKey.currentState!.push(
          MaterialPageRoute<void>(
            builder: (_) => const Scaffold(body: Text('Subpage')),
          ),
        );
        await tester.pumpAndSettle();
        expect(depthCalls, [1]);

        navKey.currentState!.pop();
        await tester.pumpAndSettle();
        expect(depthCalls, [1, 0]);
      },
    );
  });

  group('Android online updater helpers', () {
    test('isRemoteNewer compares semver first then build number', () {
      expect(
        isRemoteNewer(
          localVersion: '2.0.0',
          localBuild: 1,
          remoteVersion: '2.0.1',
          remoteBuild: 1,
        ),
        isTrue,
      );
      expect(
        isRemoteNewer(
          localVersion: '2.0.0',
          localBuild: 10,
          remoteVersion: '2.0.0',
          remoteBuild: 11,
        ),
        isTrue,
      );
      expect(
        isRemoteNewer(
          localVersion: 'v2.1.0',
          localBuild: 5,
          remoteVersion: 'mobile-v2.0.9',
          remoteBuild: 99,
        ),
        isFalse,
      );
      expect(
        isRemoteNewer(
          localVersion: '2.0.0',
          localBuild: 11,
          remoteVersion: '2.0.0',
          remoteBuild: 11,
        ),
        isFalse,
      );
    });

    test('AppUpdateInfo.fromJson parses manifest payload safely', () {
      final info = AppUpdateInfo.fromJson({
        'tag': 'mobile-v2.0.1-b12',
        'version': '2.0.1',
        'build_number': 12,
        'sha256': 'AABB' * 16,
        'size_bytes': 19909430,
        'asset_name': 'Oasis-v2.0.1-b12-arm64.apk',
        'changelog': 'Fix bugs',
        'published_at': '2026-12-31T00:00:00Z',
        'download_url': 'https://relay.test/download',
        'direct_url': 'https://github.com/test.apk',
      });
      expect(info.tag, 'mobile-v2.0.1-b12');
      expect(info.buildNumber, 12);
      expect(info.sha256, 'aabb' * 16);
      expect(info.displayLabel, 'v2.0.1 (12)');
    });
  });

  group('Android notification deduplication', () {
    test('AlertDeliveryModel.dedupId shares payload delivery_id across devices', () {
      const iosRow = AlertDeliveryModel(
        id: 'row-ios-1',
        code: 'machine.offline',
        platform: 'ios',
        status: 'sent',
        machineCount: 1,
        payload: {'delivery_id': 'shared-deliv-uuid', 'title': 'Offline'},
        createdAt: '2026-12-31T07:00:00Z',
      );
      const androidRow = AlertDeliveryModel(
        id: 'row-android-2',
        code: 'machine.offline',
        platform: 'android',
        status: 'sent',
        machineCount: 1,
        payload: {'delivery_id': 'shared-deliv-uuid', 'title': 'Offline'},
        createdAt: '2026-12-31T07:00:00Z',
      );
      const legacyRow = AlertDeliveryModel(
        id: 'row-legacy-3',
        code: 'machine.offline',
        platform: 'stream',
        status: 'sent',
        machineCount: 1,
        payload: {'title': 'Offline'},
        createdAt: '2026-12-31T07:00:00Z',
      );
      expect(iosRow.dedupId, 'shared-deliv-uuid');
      expect(androidRow.dedupId, 'shared-deliv-uuid');
      expect(legacyRow.dedupId, 'row-legacy-3');

      PushService.instance.resetForTest();
      expect(PushService.instance.markSeen(iosRow.dedupId), isTrue);
      expect(PushService.instance.markSeen(androidRow.dedupId), isFalse);
    });
  });

  group('App Store viewer read-only role handling', () {
    test('DeviceTokens parses user.role and ServerProfile.isReadOnly gates viewer', () {
      final viewerTok = DeviceTokens.fromJson({
        'device_session_id': 'sess-1',
        'access_token': 'acc',
        'access_expires_at': '2027-01-01T00:00:00Z',
        'refresh_token': 'ref',
        'refresh_expires_at': '2027-02-01T00:00:00Z',
        'user': {'role': 'viewer'},
      });
      expect(viewerTok.role, 'viewer');

      final adminTok = DeviceTokens.fromJson({
        'device_session_id': 'sess-2',
        'access_token': 'acc2',
        'access_expires_at': '2027-01-01T00:00:00Z',
        'refresh_token': 'ref2',
        'refresh_expires_at': '2027-02-01T00:00:00Z',
      });
      expect(adminTok.role, 'admin');

      final profile = ServerProfile(
        id: 'srv-1',
        name: 'Review Server',
        baseUrl: 'https://example.com',
        role: viewerTok.role,
      );
      expect(profile.isReadOnly, isTrue);
      final restored = ServerProfile.fromJson(profile.toJson());
      expect(restored.isReadOnly, isTrue);
      expect(profile.copyWith(role: 'admin').isReadOnly, isFalse);
    });
  });

  group('Swiss editorial dashboard & multi-coin fleet history', () {
    test('ThemeModeNotifier defaults to ThemeMode.system', () {
      final container = ProviderContainer();
      addTearDown(container.dispose);
      expect(container.read(themeModeProvider), ThemeMode.system);
    });

    test('FleetHistoryModel parses multi-coin payload and points accurately', () {
      final model = FleetHistoryModel.fromJson({
        'hours': 24,
        'coin': 'PRL',
        'algorithm': 'pyrinhash',
        'current_hs': 1420000000,
        'avg_hs': 1410000000,
        'min_hs': 1390000000,
        'max_hs': 1430000000,
        'delta_pct': 1.4,
        'coins': [
          {
            'coin': 'XMR',
            'algorithm': 'rx/0',
            'current_hs': 562080,
            'rigs': 8,
            'is_gpu': false,
          },
          {
            'coin': 'PRL',
            'algorithm': 'pyrinhash',
            'current_hs': 1420000000,
            'rigs': 2,
            'is_gpu': true,
          },
        ],
        'points': [
          {'at': '2026-12-30T15:00:00Z', 'hs': 1400000000, 'rigs': 2},
          {'at': '2026-12-31T15:00:00Z', 'hs': 1420000000, 'rigs': 2},
        ],
      });
      expect(model.coin, 'PRL');
      expect(model.coins.length, 2);
      expect(model.coins[1].isGpu, isTrue);
      expect(model.points.length, 2);
      expect(model.deltaPct, closeTo(1.4, 0.001));
    });

    test('computeFarmSummary tracks separate CPU and GPU thermal ranges', () {
      final cpuRig = deriveMachine(
        const MachineSummary(
          id: 'cpu-1',
          name: '7702-01',
          host: '10.0.0.1',
          groupName: 'cpu',
          online: true,
          offlineReason: '',
          sensorCount: 0,
          system: {'cpu_temp_c': 53.0, 'cpu_power_w': 307.0},
          hardware: {'cpu': {'logical_cpus': 256}},
        ),
        fixedNow,
      );
      final gpuRig = deriveMachine(
        const MachineSummary(
          id: 'gpu-1',
          name: 'gpu-01',
          host: '10.0.0.2',
          groupName: 'gpu',
          online: true,
          offlineReason: '',
          sensorCount: 0,
          system: {
            'cpu_temp_c': 48.0,
            'gpus': [
              {'id': '0', 'temp_c': 62.0, 'power_w': 230.0},
              {'id': '1', 'temp_c': 68.0, 'power_w': 240.0},
            ],
          },
          hardware: {'gpus': [{'id': '0'}, {'id': '1'}]},
        ),
        fixedNow,
      );
      final sum = computeFarmSummary([cpuRig, gpuRig]);
      expect(sum.gpuRigs, 1);
      expect(sum.totalGpus, 2);
      expect(sum.minCpuTempC, 48.0);
      expect(sum.maxCpuTempC, 53.0);
      expect(sum.minGpuTempC, 62.0);
      expect(sum.maxGpuTempC, 68.0);
      expect(sum.maxTempC, 68.0);
    });

    test('FlightTaskModel.toJson preserves advanced miner/config fields on round-trip', () {
      final raw = {
        'instance': 'gpu-1',
        'ordinal': 2,
        'wallet_id': 'w-1',
        'miner': {
          'adapter': 'rigel',
          'name': 'Rigel',
          'version': '1.19.0',
          'url': 'https://example.com/rigel.tar.gz',
          'sha256': 'abc123',
          'capabilities': ['gpu', 'oc'],
        },
        'pool_urls': ['stratum+tcp://pool.example.com:4444'],
        'config': {
          'algorithm': 'pyrinhash',
          'wallet_template': '%WAL%.%WORKER_NAME%',
          'password': 'x',
          'api_port': 5000,
          'extra_args': ['--no-watchdog'],
          'user_config': {'custom_flag': true},
        },
      };
      final model = FlightTaskModel.fromJson(raw);
      final encoded = model.toJson(ordinalOverride: 0);
      expect(encoded['instance'], 'gpu-1');
      expect(encoded['ordinal'], 0);
      expect(encoded['wallet_id'], 'w-1');
      expect((encoded['miner'] as Map)['capabilities'], ['gpu', 'oc']);
      expect((encoded['config'] as Map)['user_config'], {'custom_flag': true});
      expect((encoded['config'] as Map)['extra_args'], ['--no-watchdog']);
      expect((encoded['config'] as Map)['api_port'], 5000);
    });

    testWidgets('FlightsPage and WalletsPage gate CRUD controls by read-only role',
        (tester) async {
      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      final sampleSheet = FlightSheetModel.fromJson({
        'id': 'fs-1',
        'name': 'XMR-Main',
        'version': 3,
        'tasks': [
          {
            'instance': 'cpu-1',
            'wallet_id': 'w-1',
            'miner': {'adapter': 'xmrig', 'name': 'XMRig'},
            'pool_urls': ['pool.supportxmr.com:443'],
            'config': {'algorithm': 'rx/0'},
          },
        ],
      });
      final sampleWallet = WalletModel.fromJson({
        'id': 'w-1',
        'name': 'XMR-Vault',
        'coin_symbol': 'XMR',
        'address': '4DSQMNzz...',
        'revision': 2,
      });

      Widget buildApp(String key, Widget child, {required bool readOnly}) =>
          ProviderScope(
            key: ValueKey(key),
            overrides: [
              isReadOnlyProvider.overrideWithValue(readOnly),
              flightSheetsProvider.overrideWith((_) async => [sampleSheet]),
              walletsProvider.overrideWith((_) async => [sampleWallet]),
              flightSheetUsageProvider.overrideWithValue(const {'fs-1': 2}),
            ],
            child: MaterialApp(theme: OasisTheme.light(), home: child),
          );

      // Admin sees create and action menu on FlightsPage.
      await tester.pumpWidget(
          buildApp('flights-admin', const FlightsPage(), readOnly: false));
      await tester.pumpAndSettle();
      expect(find.byTooltip('新建飞行表'), findsOneWidget);
      expect(find.byTooltip('操作'), findsOneWidget);

      // Viewer hides create and action menu on FlightsPage.
      await tester.pumpWidget(
          buildApp('flights-viewer', const FlightsPage(), readOnly: true));
      await tester.pumpAndSettle();
      expect(find.byTooltip('新建飞行表'), findsNothing);
      expect(find.byTooltip('操作'), findsNothing);
      expect(find.text('只读账号无法下发飞行表'), findsOneWidget);

      // Admin sees create and action menu on WalletsPage.
      await tester.pumpWidget(
          buildApp('wallets-admin', const WalletsPage(), readOnly: false));
      await tester.pumpAndSettle();
      expect(find.byTooltip('新建钱包'), findsOneWidget);
      expect(find.byTooltip('操作'), findsOneWidget);

      // Viewer hides create and action menu on WalletsPage.
      await tester.pumpWidget(
          buildApp('wallets-viewer', const WalletsPage(), readOnly: true));
      await tester.pumpAndSettle();
      expect(find.byTooltip('新建钱包'), findsNothing);
      expect(find.byTooltip('操作'), findsNothing);
    });

    testWidgets('AboutPrivacyPage displays public privacy policy URL',
        (tester) async {
      await tester.pumpWidget(
        MaterialApp(
          theme: OasisTheme.light(),
          home: const AboutPrivacyPage(),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.text(kPrivacyPolicyUrl), findsOneWidget);
      expect(find.byTooltip('复制链接'), findsOneWidget);
    });

    testWidgets('OasisCoinIcon uses bundled SVG for XMR and monogram fallback for PRL',
        (tester) async {
      expect(coinIconAssetPath('xmr'), 'assets/coins/xmr.svg');
      expect(coinIconAssetPath('PRL'), isNull);

      await tester.pumpWidget(
        MaterialApp(
          theme: OasisTheme.light(),
          home: const Scaffold(
            body: Row(
              children: [
                OasisCoinIcon(symbol: 'XMR', size: 20),
                OasisCoinIcon(symbol: 'PRL', size: 20),
              ],
            ),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(OasisCoinIcon), findsNWidgets(2));
      expect(find.text('PRL'), findsOneWidget);
    });

    testWidgets('MachinesPage displays coin icon and inferred XMR for rx/0 rig',
        (tester) async {
      tester.view.physicalSize = const Size(390, 844);
      tester.view.devicePixelRatio = 1.0;
      addTearDown(tester.view.resetPhysicalSize);
      addTearDown(tester.view.resetDevicePixelRatio);

      const rig = MachineSummary(
        id: 'rig-xmr-1',
        name: '7702-01',
        host: '10.168.2.120',
        groupName: 'cpu',
        online: true,
        offlineReason: '',
        sensorCount: 0,
        mining: [
          {
            'instance': 'cpu-1',
            'phase': 'running',
            'process_alive': true,
            'stats': {
              'algorithm': 'rx/0',
              'hashrate_hs': 66500.0,
              'uptime_sec': 3600,
              'connected': true,
            },
          },
        ],
        system: {'cpu_temp_c': 48.0, 'cpu_power_w': 307.0},
        hardware: {'cpu': {'logical_cpus': 256}},
      );

      final derived = deriveMachine(rig, fixedNow);
      expect(derived.coinRates.single.coin, 'XMR');

      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            derivedFleetProvider.overrideWithValue([derived]),
            isReadOnlyProvider.overrideWithValue(false),
          ],
          child: MaterialApp(
            theme: OasisTheme.light(),
            home: const MachinesPage(),
          ),
        ),
      );
      await tester.pumpAndSettle();
      expect(find.byType(OasisCoinIcon), findsOneWidget);
      expect(find.text('XMR'), findsOneWidget);
    });
  });
}

class _StatefulShellHost extends StatefulWidget {
  const _StatefulShellHost({
    super.key,
    this.initialTab = 0,
    this.onTabChanged,
  });
  final int initialTab;
  final ValueChanged<int>? onTabChanged;

  @override
  State<_StatefulShellHost> createState() => _StatefulShellHostState();
}

class _StatefulShellHostState extends State<_StatefulShellHost> {
  late int current = widget.initialTab;

  @override
  Widget build(BuildContext context) {
    return OasisShell(
      tab: current,
      issueCount: 0,
      onSelectTab: (i) {
        setState(() => current = i);
        widget.onTabChanged?.call(i);
      },
      onSwitchServer: () {},
    );
  }
}

ResponseBody _jsonResp(int status, Map<String, dynamic> body) =>
    ResponseBody.fromBytes(
      Uint8List.fromList(utf8.encode(jsonEncode(body))),
      status,
      headers: {
        Headers.contentTypeHeader: ['application/json'],
      },
    );

class _StubAdapter implements HttpClientAdapter {
  _StubAdapter(this._handler);
  final Future<ResponseBody> Function(RequestOptions options) _handler;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) =>
      _handler(options);

  @override
  void close({bool force = false}) {}
}
