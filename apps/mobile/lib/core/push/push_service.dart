import 'dart:async';
import 'dart:collection';
import 'dart:io';

import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import '../../api/generated/oasis_api.dart';
import '../../widgets/oasis_push_banner.dart';
import 'background_monitor.dart';

/// Top-level FCM background handler (runs in a separate isolate when app is backgrounded/killed).
/// Android displays the `notification` block natively on `oasis_alerts_critical` / `recovery`.
@pragma('vm:entry-point')
Future<void> oasisFirebaseBackgroundHandler(RemoteMessage message) async {
  try {
    if (Firebase.apps.isEmpty) {
      await Firebase.initializeApp();
    }
  } catch (_) {}
  try {
    final dedupId =
        (message.data['delivery_id'] as String?) ?? message.messageId;
    await OasisBackgroundMonitor.recordSeen(dedupId);
  } catch (_) {}
}

/// Unified Oasis notification service:
/// - Self-hosted real-time SSE banner (foreground) + local system notifications (background/shade)
/// - Android FCM HTTP v1 cloud push (when `google-services.json` is bundled)
/// - iOS direct APNs HTTP/2 `.p8` push (raw APNs device token via native MethodChannel)
class PushService {
  PushService._();
  static final PushService instance = PushService._();

  static const String criticalChannelId = 'oasis_alerts_critical';
  static const String recoveryChannelId = 'oasis_alerts_recovery';
  static const MethodChannel _apnsChannel =
      MethodChannel('ops.oasis.oasis_mobile/apns');

  final FlutterLocalNotificationsPlugin _local =
      FlutterLocalNotificationsPlugin();
  final LinkedHashSet<String> _seenIds = LinkedHashSet<String>();
  static const int _maxSeenIds = 200;

  void Function(String route)? onDeepLink;
  void Function(OasisPushPayload payload)? onForegroundBanner;

  bool isForeground = true;
  bool localReady = false;
  bool cloudPushReady = false;
  final ValueNotifier<bool> permissionNotifier = ValueNotifier<bool>(false);
  bool get permissionGranted => permissionNotifier.value;
  set permissionGranted(bool v) => permissionNotifier.value = v;
  String cloudStatusText = '未绑定云通道';
  bool _cloudInitialized = false;
  OasisApiClient? _boundApi;
  OasisApiClient? _lastSyncedApi;
  bool _syncingToken = false;
  String? _lastSyncedToken;
  String? _lastSyncedPlatform;
  bool _lastSyncedSandbox = false;
  bool _tokenSyncedToBoundServer = false;
  DateTime? _lastTokenSyncAt;
  int _nextFallbackId = 1000;

  static bool get isMobile =>
      !kIsWeb && (Platform.isAndroid || Platform.isIOS);

  Future<void> initLocal() async {
    if (!isMobile || localReady) return;
    try {
      const androidInit = AndroidInitializationSettings('ic_stat_oasis');
      const iosInit = DarwinInitializationSettings(
        requestAlertPermission: false,
        requestBadgePermission: false,
        requestSoundPermission: false,
      );
      await _local.initialize(
        const InitializationSettings(android: androidInit, iOS: iosInit),
        onDidReceiveNotificationResponse: (details) {
          final route = details.payload;
          if (route != null && route.isNotEmpty) {
            onDeepLink?.call(route);
          }
        },
      );
      final launch = await _local.getNotificationAppLaunchDetails();
      final launchRoute = launch?.notificationResponse?.payload;
      if ((launch?.didNotificationLaunchApp ?? false) &&
          launchRoute != null &&
          launchRoute.isNotEmpty) {
        onDeepLink?.call(launchRoute);
      }
      localReady = true;
    } catch (e) {
      debugPrint('oasis push local init failed: $e');
    }
  }

  Future<bool> requestPermission() async {
    if (!isMobile) return false;
    if (!localReady) await initLocal();
    try {
      if (Platform.isAndroid) {
        final android = _local.resolvePlatformSpecificImplementation<
            AndroidFlutterLocalNotificationsPlugin>();
        permissionGranted =
            await android?.requestNotificationsPermission() ?? true;
        return permissionGranted;
      }
      if (Platform.isIOS) {
        try {
          final granted =
              await _apnsChannel.invokeMethod<bool>('requestPermission');
          if (granted != null) {
            permissionGranted = granted;
            return permissionGranted;
          }
        } catch (_) {}
        final ios = _local.resolvePlatformSpecificImplementation<
            IOSFlutterLocalNotificationsPlugin>();
        permissionGranted = await ios?.requestPermissions(
              alert: true,
              badge: true,
              sound: true,
            ) ??
            false;
        return permissionGranted;
      }
    } catch (e) {
      debugPrint('oasis push permission error: $e');
    }
    return false;
  }

  Future<bool> checkPermission() async {
    if (!isMobile) return false;
    if (!localReady) await initLocal();
    try {
      if (Platform.isAndroid) {
        final android = _local.resolvePlatformSpecificImplementation<
            AndroidFlutterLocalNotificationsPlugin>();
        permissionGranted = await android?.areNotificationsEnabled() ?? true;
        return permissionGranted;
      }
      if (Platform.isIOS) {
        try {
          final granted =
              await _apnsChannel.invokeMethod<bool>('checkPermission');
          if (granted != null) {
            permissionGranted = granted;
            return permissionGranted;
          }
        } catch (_) {}
      }
    } catch (_) {}
    return permissionGranted;
  }

  /// Initializes native cloud push:
  /// - **iOS**: registers for raw APNs hex device token and uploads with `platform: "ios"`.
  /// - **Android**: safely initializes Firebase (`google-services.json`) and uploads FCM token.
  Future<void> initCloudPush(OasisApiClient api) async {
    _boundApi = api;
    _tokenSyncedToBoundServer = false;
    if (!isMobile) return;
    if (_cloudInitialized) {
      final token = _lastSyncedToken;
      final platform = _lastSyncedPlatform;
      if (token != null && token.isNotEmpty && platform != null) {
        final ok = await _syncToken(
          api,
          platform,
          token,
          apnsSandbox: _lastSyncedSandbox,
        );
        if (ok) {
          cloudPushReady = true;
          cloudStatusText = platform == 'ios' ? 'APNs 已登记' : 'FCM 已登记';
        }
      }
      return;
    }
    _cloudInitialized = true;

    if (Platform.isIOS) {
      await _initIOSApns(api);
      return;
    }
    await _initAndroidFcm(api);
  }

  /// Re-checks notification permission when returning from background (e.g. after
  /// the user toggles notification settings) and re-syncs the cloud token when
  /// permission transitions false -> true, wasn't synced yet, or >5m elapsed.
  /// Returns true when a cloud token sync succeeded.
  Future<bool> onAppResumed(OasisApiClient? api) async {
    if (!isMobile) return false;
    if (api != null) {
      _boundApi = api;
    }
    final activeApi = api ?? _boundApi;
    final wasGranted = permissionGranted;
    final granted = await checkPermission();
    if (!granted || activeApi == null) return false;
    final stale = _lastTokenSyncAt == null ||
        DateTime.now().difference(_lastTokenSyncAt!) >
            const Duration(minutes: 5);
    if (cloudPushReady && _tokenSyncedToBoundServer && wasGranted && !stale) {
      return false;
    }

    if (Platform.isIOS) {
      try {
        final apnsHex =
            await _apnsChannel.invokeMethod<String>('registerAndGetToken');
        if (apnsHex != null && apnsHex.isNotEmpty) {
          final ok = await _syncToken(
            activeApi,
            'ios',
            apnsHex,
            apnsSandbox: kDebugMode,
          );
          if (ok) {
            cloudPushReady = true;
            cloudStatusText = 'APNs 已登记';
          }
          return ok;
        }
      } catch (_) {}
      return false;
    }

    if (Platform.isAndroid && Firebase.apps.isNotEmpty) {
      try {
        final token = await FirebaseMessaging.instance.getToken();
        if (token != null && token.isNotEmpty) {
          final ok = await _syncToken(activeApi, 'android', token);
          if (ok) {
            cloudPushReady = true;
            cloudStatusText = 'FCM 已登记';
          }
          return ok;
        }
      } catch (_) {}
    }
    return false;
  }

  Future<void> _initIOSApns(OasisApiClient api) async {
    _apnsChannel.setMethodCallHandler((call) async {
      final activeApi = _boundApi ?? api;
      if (call.method == 'onTokenRefresh' && call.arguments is String) {
        final hex = (call.arguments as String).trim();
        if (hex.isNotEmpty) {
          final ok =
              await _syncToken(activeApi, 'ios', hex, apnsSandbox: kDebugMode);
          cloudPushReady = ok;
          cloudStatusText = ok ? 'APNs 已登记' : 'APNs 登记失败';
        }
      } else if (call.method == 'onNotificationTap' &&
          call.arguments is String) {
        final route = (call.arguments as String).trim();
        if (route.isNotEmpty) onDeepLink?.call(route);
      } else if (call.method == 'onForegroundNotification' &&
          call.arguments is Map) {
        final map = Map<Object?, Object?>.from(call.arguments as Map);
        final title = (map['title'] as String?)?.trim() ?? '';
        final body = (map['body'] as String?)?.trim() ?? '';
        final route = (map['route'] as String?)?.trim() ?? '';
        final event = (map['event'] as String?)?.trim() ?? 'info';
        final dedupId = (map['delivery_id'] as String?)?.trim();
        handleIncomingAlert(
          OasisPushPayload(
            event: event.isEmpty ? 'info' : event,
            title: title.isEmpty ? 'Oasis 告警' : title,
            body: body,
            route: route,
          ),
          dedupId: (dedupId != null && dedupId.isNotEmpty) ? dedupId : null,
        );
      }
    });

    try {
      final initialRoute =
          await _apnsChannel.invokeMethod<String>('consumeInitialRoute');
      if (initialRoute != null && initialRoute.isNotEmpty) {
        onDeepLink?.call(initialRoute);
      }
      final apnsHex =
          await _apnsChannel.invokeMethod<String>('registerAndGetToken');
      if (apnsHex != null && apnsHex.isNotEmpty) {
        final ok = await _syncToken(_boundApi ?? api, 'ios', apnsHex,
            apnsSandbox: kDebugMode);
        cloudPushReady = ok;
        cloudStatusText = ok ? 'APNs 已登记' : 'APNs 登记失败';
        return;
      }
    } catch (_) {}

    // Fallback: if GoogleService-Info.plist is bundled, read APNs token via Firebase.
    try {
      if (Firebase.apps.isEmpty) await Firebase.initializeApp();
      final tok = await FirebaseMessaging.instance.getAPNSToken();
      if (tok != null && tok.isNotEmpty) {
        final ok = await _syncToken(_boundApi ?? api, 'ios', tok,
            apnsSandbox: kDebugMode);
        cloudPushReady = ok;
        cloudStatusText = ok ? 'APNs 已登记' : 'APNs 登记失败';
      }
    } catch (_) {
      cloudPushReady = false;
      cloudStatusText = 'APNs 待签名配置';
    }
  }

  Future<void> _initAndroidFcm(OasisApiClient api) async {
    try {
      if (Firebase.apps.isEmpty) {
        await Firebase.initializeApp();
      }
      FirebaseMessaging.onBackgroundMessage(oasisFirebaseBackgroundHandler);

      final messaging = FirebaseMessaging.instance;
      await messaging.requestPermission(
        alert: true,
        badge: true,
        sound: true,
      );
      final token = await messaging.getToken();
      if (token != null && token.isNotEmpty) {
        final ok = await _syncToken(_boundApi ?? api, 'android', token);
        cloudPushReady = ok;
        cloudStatusText = ok ? 'FCM 已登记' : 'FCM 登记失败';
      } else {
        cloudStatusText = 'FCM 等待令牌';
      }
      messaging.onTokenRefresh.listen((t) async {
        final ok = await _syncToken(_boundApi ?? api, 'android', t);
        cloudPushReady = ok;
        cloudStatusText = ok ? 'FCM 已登记' : 'FCM 登记失败';
      });

      final initial = await messaging.getInitialMessage();
      if (initial != null) {
        final route = initial.data['route'] as String?;
        if (route != null && route.isNotEmpty) onDeepLink?.call(route);
      }
      FirebaseMessaging.onMessageOpenedApp.listen((msg) {
        final route = msg.data['route'] as String?;
        if (route != null && route.isNotEmpty) onDeepLink?.call(route);
      });
      FirebaseMessaging.onMessage.listen((msg) {
        final notif = msg.notification;
        final route = (msg.data['route'] as String?) ?? '';
        final event = (msg.data['event'] as String?) ?? 'info';
        final dedup = (msg.data['delivery_id'] as String?) ?? msg.messageId;
        handleIncomingAlert(
          OasisPushPayload(
            event: event,
            title: notif?.title ?? 'Oasis 告警',
            body: notif?.body ?? '',
            route: route,
          ),
          dedupId: dedup,
        );
      });
    } catch (_) {
      cloudPushReady = false;
      cloudStatusText = 'FCM 未放 google-services.json';
    }
  }

  Future<bool> _syncToken(
    OasisApiClient api,
    String platform,
    String token, {
    bool apnsSandbox = false,
  }) async {
    if (_syncingToken) return false;
    final recent = _lastTokenSyncAt != null &&
        DateTime.now().difference(_lastTokenSyncAt!) <
            const Duration(seconds: 60);
    if (_tokenSyncedToBoundServer &&
        recent &&
        identical(api, _lastSyncedApi) &&
        platform == _lastSyncedPlatform &&
        token == _lastSyncedToken &&
        apnsSandbox == _lastSyncedSandbox) {
      return true;
    }

    _syncingToken = true;
    _lastSyncedApi = api;
    _lastSyncedPlatform = platform;
    _lastSyncedToken = token;
    _lastSyncedSandbox = apnsSandbox;
    try {
      await api.upsertPushToken(
        platform: platform,
        pushToken: token,
        apnsSandbox: apnsSandbox,
      );
      _tokenSyncedToBoundServer = true;
      _lastTokenSyncAt = DateTime.now();
      return true;
    } catch (_) {
      _tokenSyncedToBoundServer = false;
      return false;
    } finally {
      _syncingToken = false;
    }
  }

  /// Tracks seen delivery IDs to prevent duplicate banners/notifications across
  /// SSE, background monitor, and FCM/APNs channels.
  bool markSeen(String? dedupId) {
    if (dedupId == null || dedupId.isEmpty) return true;
    if (_seenIds.contains(dedupId)) return false;
    _seenIds.add(dedupId);
    if (_seenIds.length > _maxSeenIds) {
      _seenIds.remove(_seenIds.first);
    }
    if (!kIsWeb && Platform.isAndroid) {
      unawaited(OasisBackgroundMonitor.recordSeen(dedupId));
    }
    return true;
  }

  void handleIncomingAlert(OasisPushPayload payload, {String? dedupId}) {
    if (!markSeen(dedupId)) return;
    if (isForeground) {
      // On iOS with APNs registered, AppDelegate.willPresent displays the real
      // system banner + Notification Center entry; skip duplicate Flutter overlay.
      if (!kIsWeb && Platform.isIOS && cloudPushReady) return;
      if (onForegroundBanner != null) {
        onForegroundBanner!(payload);
        return;
      }
    }
    showLocalNotification(payload, dedupId: dedupId);
  }

  Future<void> showLocalNotification(
    OasisPushPayload payload, {
    int? id,
    String? dedupId,
  }) async {
    if (!isMobile) return;
    if (!localReady) await initLocal();
    if (!localReady) return;

    final isRecovery = payload.event == 'recovered';
    final channelId = isRecovery ? recoveryChannelId : criticalChannelId;
    final channelName = isRecovery ? '矿机恢复上线' : '矿机告警（离线 / 高温 / 故障）';
    final color = isRecovery
        ? const Color(0xFF10B981)
        : (payload.event == 'overheat'
            ? const Color(0xFFFFAD5C)
            : const Color(0xFFF0555F));

    final hasTag = dedupId != null && dedupId.isNotEmpty;
    final notifId = id ?? (hasTag ? 0 : (_nextFallbackId++ & 0x7fffffff));
    try {
      await _local.show(
        notifId,
        payload.title,
        payload.body,
        NotificationDetails(
          android: AndroidNotificationDetails(
            channelId,
            channelName,
            icon: 'ic_stat_oasis',
            color: color,
            importance:
                isRecovery ? Importance.defaultImportance : Importance.max,
            priority: isRecovery ? Priority.defaultPriority : Priority.high,
            category: AndroidNotificationCategory.status,
            tag: hasTag ? dedupId : null,
            onlyAlertOnce: true,
            styleInformation: BigTextStyleInformation(payload.body),
          ),
          iOS: DarwinNotificationDetails(
            presentAlert: true,
            presentBanner: true,
            presentList: true,
            presentSound: true,
            presentBadge: true,
            interruptionLevel: isRecovery
                ? InterruptionLevel.active
                : InterruptionLevel.timeSensitive,
          ),
        ),
        payload: payload.route,
      );
    } catch (e) {
      debugPrint('oasis local show failed: $e');
    }
  }

  @visibleForTesting
  void resetForTest() {
    _seenIds.clear();
    isForeground = true;
    permissionNotifier.value = false;
    _lastTokenSyncAt = null;
    _lastSyncedApi = null;
    _syncingToken = false;
    _tokenSyncedToBoundServer = false;
  }
}
