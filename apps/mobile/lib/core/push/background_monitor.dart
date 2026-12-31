import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_foreground_task/flutter_foreground_task.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import '../../api/generated/oasis_api.dart';
import '../cert_pinning/tofu_pinning.dart';
import '../storage/secure_store.dart';
import 'push_service.dart';

/// Android foreground service that keeps polling `/api/v1/alerts/deliveries`
/// in its own isolate when the app is backgrounded or swiped away, ensuring
/// real lock-screen notifications even without Firebase Cloud Messaging.
abstract final class OasisBackgroundMonitor {
  static const _enabledKey = 'oasis.monitor.enabled';
  static const _userSetKey = 'oasis.monitor.user_set';
  static const _seenIdsKey = 'oasis.monitor.seen_ids';
  static const _maxSeenIds = 100;
  static const interval = Duration(seconds: 20);

  static bool get supported => !kIsWeb && Platform.isAndroid;
  static bool running = false;

  static void init() {
    if (!supported) return;
    FlutterForegroundTask.init(
      androidNotificationOptions: AndroidNotificationOptions(
        channelId: 'oasis_monitor',
        channelName: '后台常驻监控',
        channelDescription: '保持后台定时检查 Oasis 主控新告警（静默常驻）',
        channelImportance: NotificationChannelImportance.LOW,
        priority: NotificationPriority.LOW,
        onlyAlertOnce: true,
        showWhen: false,
      ),
      iosNotificationOptions: const IOSNotificationOptions(
        showNotification: false,
        playSound: false,
      ),
      foregroundTaskOptions: ForegroundTaskOptions(
        eventAction: ForegroundTaskEventAction.repeat(interval.inMilliseconds),
        autoRunOnBoot: true,
        autoRunOnMyPackageReplaced: true,
        allowWakeLock: true,
        allowWifiLock: true,
      ),
    );
  }

  static Future<bool> get enabled async =>
      supported &&
      (await FlutterForegroundTask.getData<bool>(key: _enabledKey) ?? true);

  static Future<void> setEnabled(bool value) async {
    if (!supported) return;
    await FlutterForegroundTask.saveData(key: _enabledKey, value: value);
    await FlutterForegroundTask.saveData(key: _userSetKey, value: true);
    if (value) {
      await start();
    } else {
      await stop();
    }
  }

  /// Automatically disables background polling when FCM cloud push is active
  /// (unless the user explicitly toggled it manually, e.g. as a no-GMS fallback).
  static Future<void> syncWithCloudPush({required bool fcmActive}) async {
    if (!supported) return;
    try {
      final userSet =
          await FlutterForegroundTask.getData<bool>(key: _userSetKey) ?? false;
      if (userSet) {
        if (await enabled) {
          await start();
        } else {
          await stop();
        }
        return;
      }
      await FlutterForegroundTask.saveData(key: _enabledKey, value: !fcmActive);
      if (fcmActive) {
        await stop();
      } else {
        await start();
      }
    } catch (_) {}
  }

  /// Records a seen delivery ID shared across UI, FCM background, and monitor isolates.
  static Future<void> recordSeen(String? dedupId) async {
    if (!supported || dedupId == null || dedupId.isEmpty) return;
    try {
      final raw = await FlutterForegroundTask.getData<String>(key: _seenIdsKey);
      final list = <String>[
        if (raw != null && raw.isNotEmpty)
          ...raw.split(',').where((s) => s.isNotEmpty),
      ];
      if (list.contains(dedupId)) return;
      list.add(dedupId);
      if (list.length > _maxSeenIds) {
        list.removeRange(0, list.length - _maxSeenIds);
      }
      await FlutterForegroundTask.saveData(
        key: _seenIdsKey,
        value: list.join(','),
      );
    } catch (_) {}
  }

  static Future<bool> isIgnoringBatteryOptimizations() async {
    if (!supported) return true;
    try {
      return await FlutterForegroundTask.isIgnoringBatteryOptimizations;
    } catch (_) {
      return true;
    }
  }

  static Future<void> requestIgnoreBatteryOptimization() async {
    if (!supported) return;
    try {
      await FlutterForegroundTask.requestIgnoreBatteryOptimization();
    } catch (_) {}
  }

  static Future<void> start() async {
    if (!supported || !await enabled) return;
    try {
      if (await FlutterForegroundTask.isRunningService) {
        await FlutterForegroundTask.restartService();
      } else {
        final result = await FlutterForegroundTask.startService(
          serviceId: 8408,
          serviceTypes: [ForegroundServiceTypes.specialUse],
          notificationTitle: 'Oasis 后台监控中',
          notificationText: '正在守护矿机离线与温度告警',
          notificationIcon: const NotificationIcon(
            metaDataName: 'ops.oasis.monitor_icon',
            backgroundColor: Color(0xFF10B981),
          ),
          callback: oasisMonitorEntryPoint,
        );
        if (result is ServiceRequestFailure) {
          debugPrint('oasis monitor start failed: ${result.error}');
          return;
        }
      }
      running = true;
    } catch (e) {
      debugPrint('oasis monitor error: $e');
    }
  }

  static Future<void> stop() async {
    if (!supported) return;
    running = false;
    try {
      if (await FlutterForegroundTask.isRunningService) {
        await FlutterForegroundTask.stopService();
      }
    } catch (_) {}
  }
}

@pragma('vm:entry-point')
void oasisMonitorEntryPoint() {
  FlutterForegroundTask.setTaskHandler(_OasisAlertMonitorTask());
}

class _OasisAlertMonitorTask extends TaskHandler {
  final SecureStore _store = SecureStore();
  final FlutterLocalNotificationsPlugin _local =
      FlutterLocalNotificationsPlugin();
  bool _busy = false;
  bool _localReady = false;
  final List<String> _seen = [];
  bool _primed = false;
  Dio? _dio;
  String? _dioKey;

  Dio _getOrCreateDio(String baseUrl, String? tlsPin) {
    final pin = (tlsPin ?? '').trim();
    final key = '$baseUrl|$pin';
    if (_dio != null && _dioKey == key) {
      return _dio!;
    }
    _dio?.close(force: true);
    final dio = Dio(BaseOptions(
      baseUrl: baseUrl,
      connectTimeout: const Duration(seconds: 8),
      receiveTimeout: const Duration(seconds: 10),
      headers: const {'Accept': 'application/json'},
    ));
    if (pin.isNotEmpty) {
      dio.httpClientAdapter = buildPinnedAdapter(
        pinnedSha256: pin,
        onConfirmUnknown: (_, __) async => false,
      );
    }
    _dio = dio;
    _dioKey = key;
    return dio;
  }

  Future<void> _ensureLocal() async {
    if (_localReady) return;
    await _local.initialize(
      const InitializationSettings(
        android: AndroidInitializationSettings('ic_stat_oasis'),
      ),
    );
    _localReady = true;
  }

  @override
  Future<void> onStart(DateTime timestamp, TaskStarter starter) async {
    WidgetsFlutterBinding.ensureInitialized();
    await _ensureLocal();
    final saved = await FlutterForegroundTask.getData<String>(
      key: OasisBackgroundMonitor._seenIdsKey,
    );
    if (saved != null && saved.isNotEmpty) {
      _seen
        ..clear()
        ..addAll(saved.split(',').where((s) => s.isNotEmpty));
      _primed = true;
    }
    await _poll();
  }

  @override
  void onRepeatEvent(DateTime timestamp) {
    _poll();
  }

  Future<void> _poll() async {
    if (_busy) return;
    _busy = true;
    try {
      // Skip redundant HTTP polling while foreground SSE is already active.
      if (await FlutterForegroundTask.isAppOnForeground) {
        return;
      }
      final servers = await _store.loadServers();
      if (servers.isEmpty) {
        await _status('未登录主控');
        return;
      }
      final activeId = await _store.getActiveServerId();
      final server = servers.firstWhere(
        (s) => s.id == activeId,
        orElse: () => servers.first,
      );
      if (server.accessToken == null || server.accessToken!.isEmpty) {
        await _status('登录已失效，请重新打开 App 登录');
        return;
      }

      var access = server.accessToken!;
      var refresh = server.refreshToken ?? '';
      final dio = _getOrCreateDio(server.baseUrl, server.tlsPinSha256);
      final api = OasisApiClient(dio);

      List<AlertDeliveryModel> deliveries;
      try {
        dio.options.headers['Authorization'] = 'Bearer $access';
        deliveries = await api.getAlertDeliveries(limit: 20);
      } on DioException catch (e) {
        if (e.response?.statusCode == 401 && refresh.isNotEmpty) {
          await withCrossIsolateRefreshLock(() async {
            // Re-read store inside cross-isolate lock: main UI isolate may have rotated tokens already.
            final latestServers = await _store.loadServers();
            final latest = latestServers.firstWhere(
              (s) => s.id == server.id,
              orElse: () => server,
            );
            final latestAccess = latest.accessToken ?? '';
            final latestRefresh = latest.refreshToken ?? refresh;
            if (latestAccess.isNotEmpty && latestAccess != access) {
              access = latestAccess;
              refresh = latestRefresh;
            } else {
              final tokens = await api.deviceRefresh(latestRefresh);
              access = tokens.accessToken;
              refresh = tokens.refreshToken;
              final updated = latestServers
                  .map((s) => s.id == server.id
                      ? s.copyWith(accessToken: access, refreshToken: refresh)
                      : s)
                  .toList();
              await _store.saveServers(updated);
            }
          });
          dio.options.headers['Authorization'] = 'Bearer $access';
          deliveries = await api.getAlertDeliveries(limit: 20);
        } else {
          rethrow;
        }
      }

      final savedSeen = await FlutterForegroundTask.getData<String>(
        key: OasisBackgroundMonitor._seenIdsKey,
      );
      if (savedSeen != null && savedSeen.isNotEmpty) {
        for (final id in savedSeen.split(',')) {
          if (id.isNotEmpty && !_seen.contains(id)) {
            _seen.add(id);
          }
        }
      }

      final onFg = await FlutterForegroundTask.isAppOnForeground;
      final unseen = <AlertDeliveryModel>[];
      final batchKeys = <String>{};
      for (final d in deliveries) {
        final key = d.dedupId;
        if (key.isNotEmpty && !_seen.contains(key) && batchKeys.add(key)) {
          unseen.add(d);
        }
      }

      if (_primed && !onFg && unseen.isNotEmpty) {
        await _ensureLocal();
        for (final d in unseen.take(3)) {
          final isRecovery = d.eventKind == 'recovered';
          final key = d.dedupId;
          final notifId = key.isNotEmpty ? 0 : (d.id.hashCode & 0x7fffffff);
          await _local.show(
            notifId,
            d.title,
            d.body,
            NotificationDetails(
              android: AndroidNotificationDetails(
                isRecovery
                    ? PushService.recoveryChannelId
                    : PushService.criticalChannelId,
                isRecovery ? '矿机恢复上线' : '矿机告警（离线 / 高温 / 故障）',
                icon: 'ic_stat_oasis',
                color: isRecovery
                    ? const Color(0xFF10B981)
                    : (d.eventKind == 'overheat'
                        ? const Color(0xFFFFAD5C)
                        : const Color(0xFFF0555F)),
                importance: isRecovery
                    ? Importance.defaultImportance
                    : Importance.max,
                priority:
                    isRecovery ? Priority.defaultPriority : Priority.high,
                category: AndroidNotificationCategory.status,
                tag: key.isNotEmpty ? key : null,
                onlyAlertOnce: true,
                styleInformation: BigTextStyleInformation(d.body),
              ),
            ),
            payload: d.route,
          );
        }
      }

      for (final d in deliveries.reversed) {
        final key = d.dedupId;
        if (key.isNotEmpty && !_seen.contains(key)) {
          _seen.add(key);
        }
      }
      if (_seen.length > OasisBackgroundMonitor._maxSeenIds) {
        _seen.removeRange(0, _seen.length - OasisBackgroundMonitor._maxSeenIds);
      }
      _primed = true;
      await FlutterForegroundTask.saveData(
        key: OasisBackgroundMonitor._seenIdsKey,
        value: _seen.join(','),
      );

      final now = DateTime.now();
      final hh = now.hour.toString().padLeft(2, '0');
      final mm = now.minute.toString().padLeft(2, '0');
      await _status('上次检查 $hh:$mm · 连接正常');
    } catch (e) {
      await _status('连接主控异常，将在 20 秒后重试');
    } finally {
      _busy = false;
    }
  }

  Future<void> _status(String text) => FlutterForegroundTask.updateService(
        notificationTitle: 'Oasis 后台监控中',
        notificationText: text,
      );

  @override
  void onNotificationPressed() => FlutterForegroundTask.launchApp();

  @override
  Future<void> onDestroy(DateTime timestamp, bool isTimeout) async {
    _dio?.close(force: true);
    _dio = null;
    _dioKey = null;
  }
}
