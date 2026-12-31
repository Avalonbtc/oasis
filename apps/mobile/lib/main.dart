import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';

import 'core/native_nav_bridge.dart';
import 'core/providers.dart';
import 'core/push/background_monitor.dart';
import 'core/push/push_service.dart';
import 'core/responsive.dart';
import 'core/theme.dart';
import 'core/updater/app_updater.dart';
import 'features/alerts/alerts_page.dart';
import 'features/control/flights_page.dart';
import 'features/fleet/machines_page.dart';
import 'features/fleet/overview_page.dart';
import 'features/machine/machine_detail_page.dart';
import 'features/servers/servers_page.dart';
import 'features/settings/more_page.dart';
import 'widgets/oasis_glass_motion.dart';
import 'widgets/oasis_push_banner.dart';
import 'widgets/update_sheet.dart';

void main() {
  WidgetsFlutterBinding.ensureInitialized();
  OasisBackgroundMonitor.init();
  PaintingBinding.instance.imageCache
    ..maximumSize = 200
    ..maximumSizeBytes = 64 << 20;
  runApp(const ProviderScope(child: OasisApp()));
}

class OasisApp extends ConsumerStatefulWidget {
  const OasisApp({super.key});

  @override
  ConsumerState<OasisApp> createState() => _OasisAppState();
}

class _OasisAppState extends ConsumerState<OasisApp> with WidgetsBindingObserver {
  final _navKey = GlobalKey<NavigatorState>();
  final _tabNotifier = ValueNotifier<int>(0);
  String? _pushBoundServerId;
  bool _forceServerScreen = false;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    NativeNavBridge.instance.init(
      onTabSelected: (index) {
        if (!mounted) return;
        _navKey.currentState?.popUntil((r) => r.isFirst);
        _tabNotifier.value = index;
      },
      onNativePop: () {
        if (!mounted) return;
        _navKey.currentState?.maybePop();
      },
    );
    if (AppUpdater.instance.supported) {
      Future<void>.delayed(const Duration(seconds: 3), () async {
        if (!mounted) return;
        final result = await AppUpdater.instance.checkForUpdate(
          respectIgnored: true,
          throttle: true,
        );
        if (!mounted || !result.hasUpdate) return;
        final ctx = _navKey.currentContext;
        if (ctx == null || !ctx.mounted) return;
        await showAppUpdateSheet(
          ctx,
          info: result.update!,
          localVersion: result.localVersion,
        );
      });
    }
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    final resumed = state == AppLifecycleState.resumed;
    PushService.instance.isForeground = resumed;
    if (resumed) {
      () async {
        await ref.read(serverListProvider.notifier).reloadFromStore();
        if (!mounted) return;
        ref.invalidate(fleetHistoryProvider);
        final synced = await PushService.instance
            .onAppResumed(ref.read(oasisApiProvider));
        if (synced && mounted) {
          ref.invalidate(alertChannelsProvider);
        }
      }();
    }
  }

  @override
  void dispose() {
    _tabNotifier.dispose();
    WidgetsBinding.instance.removeObserver(this);
    super.dispose();
  }

  void _handleDeepLink(String route) {
    final nav = _navKey.currentState;
    if (nav == null) return;
    if (route.startsWith('/machines/')) {
      final id = route.replaceFirst('/machines/', '').split('/').first;
      if (id.isNotEmpty) {
        nav.push(
          OasisPageRoute<void>(
            builder: (_) => MachineDetailPage(machineId: id),
          ),
        );
      }
      return;
    }
    if (route.startsWith('/alerts')) {
      _tabNotifier.value = 3;
      NativeNavBridge.instance.setTab(3);
      return;
    }
    _tabNotifier.value = 0;
    NativeNavBridge.instance.setTab(0);
  }

  void _ensurePushBound() {
    final server = ref.watch(activeServerProvider);
    final api = ref.watch(oasisApiProvider);
    if (server == null ||
        api == null ||
        server.accessToken == null ||
        server.accessToken!.isEmpty) {
      _pushBoundServerId = null;
      return;
    }
    if (_pushBoundServerId == server.id) return;
    _pushBoundServerId = server.id;
    final push = PushService.instance;
    push.onDeepLink = _handleDeepLink;
    push.onForegroundBanner = (payload) {
      final ctx = _navKey.currentContext;
      if (ctx == null) return;
      showOasisPushBanner(
        ctx,
        payload: payload,
        onTap: payload.route.isNotEmpty
            ? () => _handleDeepLink(payload.route)
            : null,
      );
    };
    WidgetsBinding.instance.addPostFrameCallback((_) async {
      await push.initLocal();
      await push.requestPermission();
      await push.initCloudPush(api);
      await OasisBackgroundMonitor.syncWithCloudPush(
        fcmActive: push.cloudPushReady,
      );
    });
  }

  @override
  Widget build(BuildContext context) {
    _ensurePushBound();
    final themeMode = ref.watch(themeModeProvider);
    final serverListAsync = ref.watch(serverListProvider);
    final activeServer = ref.watch(activeServerProvider);
    final hasSession = activeServer?.accessToken != null &&
        activeServer!.accessToken!.isNotEmpty;
    final showShell = hasSession && !_forceServerScreen;

    WidgetsBinding.instance.addPostFrameCallback((_) {
      NativeNavBridge.instance.setThemeMode(themeMode);
      NativeNavBridge.instance.setShellVisible(showShell);
    });

    return MaterialApp(
      navigatorKey: _navKey,
      navigatorObservers: [OasisNativeNavObserver()],
      title: 'Oasis',
      debugShowCheckedModeBanner: false,
      theme: OasisTheme.light(),
      darkTheme: OasisTheme.dark(),
      themeMode: themeMode,
      home: Builder(
        builder: (homeCtx) {
          final c = homeCtx.c;
          final overlay = c.isDark
              ? SystemUiOverlayStyle(
                  statusBarColor: Colors.transparent,
                  statusBarIconBrightness: Brightness.light,
                  statusBarBrightness: Brightness.dark,
                  systemNavigationBarColor: c.bg,
                  systemNavigationBarIconBrightness: Brightness.light,
                )
              : SystemUiOverlayStyle(
                  statusBarColor: Colors.transparent,
                  statusBarIconBrightness: Brightness.dark,
                  statusBarBrightness: Brightness.light,
                  systemNavigationBarColor: c.bg,
                  systemNavigationBarIconBrightness: Brightness.dark,
                );

          return AnnotatedRegion<SystemUiOverlayStyle>(
            value: overlay,
            child: serverListAsync.when(
              loading: () => Scaffold(
                backgroundColor: c.bg,
                body: const Center(child: CircularProgressIndicator()),
              ),
              error: (_, __) => ServersPage(
                onSignedIn: () => setState(() => _forceServerScreen = false),
              ),
              data: (_) => showShell
                  ? _OasisHomeHost(
                      tabNotifier: _tabNotifier,
                      onSwitchServer: () =>
                          setState(() => _forceServerScreen = true),
                    )
                  : ServersPage(
                      onSignedIn: () {
                        _tabNotifier.value = 0;
                        NativeNavBridge.instance.setTab(0);
                        setState(() => _forceServerScreen = false);
                      },
                    ),
            ),
          );
        },
      ),
    );
  }
}

/// Isolated tab host so switching tabs NEVER rebuilds MaterialApp or AnnotatedRegion.
class _OasisHomeHost extends ConsumerWidget {
  const _OasisHomeHost({
    required this.tabNotifier,
    required this.onSwitchServer,
  });

  final ValueNotifier<int> tabNotifier;
  final VoidCallback onSwitchServer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final issueCount = ref.watch(issueCountProvider);
    WidgetsBinding.instance.addPostFrameCallback((_) {
      NativeNavBridge.instance.setBadge(issueCount);
    });
    return ValueListenableBuilder<int>(
      valueListenable: tabNotifier,
      builder: (_, tab, __) {
        return OasisShell(
          tab: tab,
          issueCount: issueCount,
          onSelectTab: (i) {
            tabNotifier.value = i;
            NativeNavBridge.instance.setTab(i);
          },
          onSwitchServer: onSwitchServer,
        );
      },
    );
  }
}

/// V1 5-tab console shell wrapped in 120fps Liquid Glass adaptive navigation:
/// - Compact (phone / iPhone Duo folded): floating bottom [GlassFloatingDock].
/// - Expanded (iPhone Duo unfolded / landscape / split view): vertical [GlassSideRail].
/// Holds a persistent [GlobalKey] on [SmoothTabStack] so fold/unfold transitions preserve state.
class OasisShell extends StatefulWidget {
  const OasisShell({
    super.key,
    required this.tab,
    required this.issueCount,
    required this.onSelectTab,
    required this.onSwitchServer,
  });

  final int tab;
  final int issueCount;
  final ValueChanged<int> onSelectTab;
  final VoidCallback onSwitchServer;

  @override
  State<OasisShell> createState() => _OasisShellState();
}

class _OasisShellState extends State<OasisShell> {
  final GlobalKey _tabStackKey = GlobalKey();

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final sideEdge = OasisResponsive.systemSideEdge(context);
    final expanded = OasisResponsive.isExpanded(context);
    final extended = OasisResponsive.isExtendedSidebar(context);

    final navItems = <GlassDockItem>[
      const (
        icon: Icons.grid_view_outlined,
        activeIcon: Icons.grid_view_rounded,
        label: '总览',
        badgeCount: 0,
      ),
      const (
        icon: Icons.dns_outlined,
        activeIcon: Icons.dns,
        label: '矿机',
        badgeCount: 0,
      ),
      const (
        icon: Icons.rocket_launch_outlined,
        activeIcon: Icons.rocket_launch,
        label: '飞行表',
        badgeCount: 0,
      ),
      (
        icon: Icons.notifications_none_rounded,
        activeIcon: Icons.notifications_rounded,
        label: '通知',
        badgeCount: widget.issueCount,
      ),
      const (
        icon: Icons.more_horiz,
        activeIcon: Icons.more_horiz_rounded,
        label: '更多',
        badgeCount: 0,
      ),
    ];

    final tabStack = SmoothTabStack(
      key: _tabStackKey,
      index: widget.tab,
      children: [
        OverviewPage(onOpenTab: widget.onSelectTab),
        const MachinesPage(),
        const FlightsPage(),
        const AlertsPage(),
        MorePage(onSwitchServer: widget.onSwitchServer),
      ],
    );

    return ValueListenableBuilder<bool>(
      valueListenable: NativeNavBridge.instance.enabledNotifier,
      builder: (_, useNativeIOS, __) {
        if (useNativeIOS) {
          return OasisDepthBackdrop(
            child: Scaffold(
              extendBody: true,
              backgroundColor: c.bg,
              body: SafeArea(
                top: false,
                bottom: false,
                child: tabStack,
              ),
            ),
          );
        }

        if (sideEdge != DuoChromeEdge.none) {
          final edgeWidth = OasisResponsive.systemSideEdgeWidth(context);
          final topClearance = OasisResponsive.systemEdgeTopClearance(context);
          return OasisDepthBackdrop(
            child: Scaffold(
              extendBody: false,
              backgroundColor: c.bg,
              body: Stack(
                children: [
                  SafeArea(
                    top: false,
                    bottom: false,
                    child: tabStack,
                  ),
                  Positioned(
                    top: 0,
                    bottom: 0,
                    right: sideEdge == DuoChromeEdge.right ? 0 : null,
                    left: sideEdge == DuoChromeEdge.left ? 0 : null,
                    width: edgeWidth,
                    child: GlassSideRail(
                      currentIndex: widget.tab,
                      onTap: widget.onSelectTab,
                      items: navItems,
                      foldedEdgeMode: true,
                      availableWidth: edgeWidth,
                      topClearance: topClearance,
                    ),
                  ),
                ],
              ),
            ),
          );
        }

        if (expanded) {
          return OasisDepthBackdrop(
            child: Scaffold(
              extendBody: false,
              backgroundColor: c.bg,
              body: Row(
                children: [
                  GlassSideRail(
                    currentIndex: widget.tab,
                    onTap: widget.onSelectTab,
                    items: navItems,
                    extended: extended,
                  ),
                  Expanded(
                    child: SafeArea(
                      left: false,
                      top: false,
                      bottom: false,
                      child: tabStack,
                    ),
                  ),
                ],
              ),
            ),
          );
        }

        return OasisDepthBackdrop(
          child: Scaffold(
            extendBody: true,
            body: SafeArea(
              top: false,
              bottom: false,
              child: tabStack,
            ),
            bottomNavigationBar: GlassFloatingDock(
              currentIndex: widget.tab,
              onTap: widget.onSelectTab,
              items: navItems,
            ),
          ),
        );
      },
    );
  }
}
