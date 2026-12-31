import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

/// Bridges Flutter navigation state to a genuine native UIKit `UITabBarController`
/// + `UINavigationController` shell on iOS (providing real Metal `UIGlassEffect`
/// Liquid Glass chrome and native iPhone Duo vertical system sidebars).
///
/// Remains disabled (`enabled == false`) on Android, Web, and widget tests so
/// the Glisse-inspired Flutter glass dock/rail continues rendering everywhere else.
class NativeNavBridge {
  NativeNavBridge._();

  static final NativeNavBridge instance = NativeNavBridge._();

  static const MethodChannel _channel =
      MethodChannel('ops.oasis.oasis_mobile/native_nav');

  final ValueNotifier<bool> enabledNotifier = ValueNotifier<bool>(false);
  bool get enabled => enabledNotifier.value;

  ValueChanged<int>? _onTabSelected;
  VoidCallback? _onNativePop;
  bool _initialized = false;
  bool? _lastShellVisible;
  int? _lastTab;
  int? _lastBadge;
  String? _lastTheme;
  int? _lastNavDepth;

  @visibleForTesting
  void resetForTest() {
    _initialized = false;
    _onTabSelected = null;
    _onNativePop = null;
    _lastShellVisible = null;
    _lastTab = null;
    _lastBadge = null;
    _lastTheme = null;
    _lastNavDepth = null;
    enabledNotifier.value = false;
  }

  Future<void> init({
    required ValueChanged<int> onTabSelected,
    required VoidCallback onNativePop,
  }) async {
    _onTabSelected = onTabSelected;
    _onNativePop = onNativePop;
    if (_initialized) return;
    _initialized = true;

    if (kIsWeb || defaultTargetPlatform != TargetPlatform.iOS) {
      return;
    }

    _channel.setMethodCallHandler((call) async {
      switch (call.method) {
        case 'onNativeTabSelected':
          final idx = (call.arguments as num?)?.toInt();
          if (idx != null) {
            _lastTab = idx;
            _onTabSelected?.call(idx);
          }
          break;
        case 'onNativePop':
          final raw = call.arguments;
          final count = raw is num && raw.toInt() > 0 ? raw.toInt() : 1;
          for (var i = 0; i < count; i++) {
            _onNativePop?.call();
          }
          break;
      }
      return null;
    });

    try {
      final supported = await _channel.invokeMethod<bool>('isSupported') ?? false;
      enabledNotifier.value = supported;
      if (supported) {
        if (_lastTheme != null) {
          await _channel.invokeMethod<void>('setThemeMode', _lastTheme);
        }
        if (_lastShellVisible != null) {
          await _channel.invokeMethod<void>('setShellVisible', _lastShellVisible);
        }
        if (_lastTab != null) {
          await _channel.invokeMethod<void>('setTab', _lastTab);
        }
        if (_lastBadge != null) {
          await _channel.invokeMethod<void>('setBadge', _lastBadge);
        }
        if (_lastNavDepth != null) {
          await _channel.invokeMethod<void>('setNavDepth', _lastNavDepth);
        }
      }
    } on MissingPluginException {
      enabledNotifier.value = false;
    } catch (_) {
      enabledNotifier.value = false;
    }
  }

  Future<void> setShellVisible(bool visible) async {
    if (_lastShellVisible == visible) return;
    _lastShellVisible = visible;
    if (!enabled) return;
    try {
      await _channel.invokeMethod<void>('setShellVisible', visible);
    } catch (_) {}
  }

  Future<void> setTab(int index) async {
    if (_lastTab == index) return;
    _lastTab = index;
    if (!enabled) return;
    try {
      await _channel.invokeMethod<void>('setTab', index);
    } catch (_) {}
  }

  Future<void> setBadge(int count) async {
    if (_lastBadge == count) return;
    _lastBadge = count;
    if (!enabled) return;
    try {
      await _channel.invokeMethod<void>('setBadge', count);
    } catch (_) {}
  }

  Future<void> setThemeMode(ThemeMode mode) async {
    final encoded = switch (mode) {
      ThemeMode.dark => 'dark',
      ThemeMode.light => 'light',
      ThemeMode.system => 'system',
    };
    if (_lastTheme == encoded) return;
    _lastTheme = encoded;
    if (!enabled) return;
    try {
      await _channel.invokeMethod<void>('setThemeMode', encoded);
    } catch (_) {}
  }

  Future<void> setNavDepth(int depth) async {
    final clamped = depth < 0 ? 0 : depth;
    if (_lastNavDepth == clamped) return;
    _lastNavDepth = clamped;
    if (!enabled) return;
    try {
      await _channel.invokeMethod<void>('setNavDepth', clamped);
    } catch (_) {}
  }

  Future<({String versionName, int buildNumber})?> getAppVersion() async {
    if (kIsWeb || defaultTargetPlatform != TargetPlatform.iOS) return null;
    try {
      final res =
          await _channel.invokeMapMethod<String, dynamic>('getAppVersion');
      if (res == null) return null;
      final name = (res['versionName'] as String?)?.trim();
      final code = (res['versionCode'] as num?)?.toInt();
      return (
        versionName: (name != null && name.isNotEmpty) ? name : '2.0.0',
        buildNumber: (code != null && code > 0) ? code : 1,
      );
    } catch (_) {
      return null;
    }
  }

  Future<bool> openUrl(String url) async {
    if (kIsWeb || defaultTargetPlatform != TargetPlatform.iOS) return false;
    try {
      return await _channel.invokeMethod<bool>('openUrl', url) ?? false;
    } catch (_) {
      return false;
    }
  }
}

/// Tracks pushed [PageRoute] depth (ignoring dialogs and bottom sheets) and
/// syncs it to [NativeNavBridge] so Apple's native Liquid Glass back button
/// appears automatically on pushed sub-pages and hides at tab roots.
class OasisNativeNavObserver extends NavigatorObserver {
  int _pageDepth = 0;

  void _sync() {
    if (_pageDepth < 0) _pageDepth = 0;
    NativeNavBridge.instance.setNavDepth(_pageDepth);
  }

  bool _isPushedPage(Route<dynamic>? route) =>
      route is PageRoute<dynamic> && !route.isFirst;

  @override
  void didPush(Route<dynamic> route, Route<dynamic>? previousRoute) {
    if (_isPushedPage(route)) {
      _pageDepth++;
      _sync();
    }
  }

  @override
  void didPop(Route<dynamic> route, Route<dynamic>? previousRoute) {
    if (_isPushedPage(route)) {
      _pageDepth--;
      _sync();
    }
  }

  @override
  void didRemove(Route<dynamic> route, Route<dynamic>? previousRoute) {
    if (_isPushedPage(route)) {
      _pageDepth--;
      _sync();
    }
  }

  @override
  void didReplace({Route<dynamic>? newRoute, Route<dynamic>? oldRoute}) {
    var delta = 0;
    if (_isPushedPage(oldRoute)) delta--;
    if (_isPushedPage(newRoute)) delta++;
    if (delta != 0) {
      _pageDepth += delta;
      _sync();
    }
  }
}
