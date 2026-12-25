import 'dart:async';
import 'dart:math' as math;

import 'package:flutter/material.dart';
import 'package:flutter/physics.dart';
import 'package:flutter/services.dart';

import '../core/responsive.dart';
import '../core/theme.dart';
import 'oasis_glass_motion.dart';

class OasisPushPayload {
  final String event; // offline | overheat | fault | recovered | info
  final String title;
  final String body;
  final String route;

  const OasisPushPayload({
    required this.event,
    required this.title,
    required this.body,
    this.route = '',
  });
}

OverlayEntry? _activePushEntry;
GlobalKey<_OasisPushBannerState>? _activePushKey;
Timer? _activePushTimer;

/// Flat V1-styled top push notification banner with 1:1 vertical drag-to-dismiss.
void showOasisPushBanner(
  BuildContext context, {
  required OasisPushPayload payload,
  VoidCallback? onTap,
}) {
  final overlay = Overlay.maybeOf(context, rootOverlay: true);
  if (overlay == null) return;

  _removeActivePushBannerNow();

  final bannerKey = GlobalKey<_OasisPushBannerState>();
  late OverlayEntry entry;

  void startTimer() {
    _activePushTimer?.cancel();
    _activePushTimer = Timer(const Duration(milliseconds: 5200), () {
      if (_activePushEntry == entry) {
        final st = _activePushKey?.currentState;
        if (st != null && st.mounted) {
          st.dismissAnimated();
        } else {
          _removeActivePushBannerNow();
        }
      }
    });
  }

  void pauseTimer() {
    _activePushTimer?.cancel();
    _activePushTimer = null;
  }

  void removeThis() {
    if (_activePushEntry == entry) {
      _removeActivePushBannerNow();
    } else if (entry.mounted) {
      entry.remove();
    }
  }

  entry = OverlayEntry(
    builder: (_) => _OasisPushBannerOverlay(
      key: bannerKey,
      payload: payload,
      onPauseTimer: pauseTimer,
      onResumeTimer: startTimer,
      onRemoved: removeThis,
      onTap: () {
        pauseTimer();
        onTap?.call();
        bannerKey.currentState?.dismissAnimated();
      },
    ),
  );

  _activePushEntry = entry;
  _activePushKey = bannerKey;
  overlay.insert(entry);
  startTimer();
}

void _removeActivePushBannerNow() {
  _activePushTimer?.cancel();
  _activePushTimer = null;
  final entry = _activePushEntry;
  _activePushEntry = null;
  _activePushKey = null;
  if (entry != null && entry.mounted) {
    entry.remove();
  }
}

class _OasisPushBannerOverlay extends StatefulWidget {
  final OasisPushPayload payload;
  final VoidCallback onPauseTimer;
  final VoidCallback onResumeTimer;
  final VoidCallback onRemoved;
  final VoidCallback? onTap;

  const _OasisPushBannerOverlay({
    super.key,
    required this.payload,
    required this.onPauseTimer,
    required this.onResumeTimer,
    required this.onRemoved,
    this.onTap,
  });

  @override
  State<_OasisPushBannerOverlay> createState() => _OasisPushBannerState();
}

class _OasisPushBannerState extends State<_OasisPushBannerOverlay>
    with TickerProviderStateMixin {
  static const Curve _ease = Cubic(0.32, 0.72, 0.0, 1.0);
  static const Duration _reducedFade = Duration(milliseconds: 150);

  late final AnimationController _ctrl = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 300),
    reverseDuration: const Duration(milliseconds: 200),
  );
  late final Animation<Offset> _slide = Tween<Offset>(
    begin: const Offset(0, -1.15),
    end: Offset.zero,
  ).animate(CurvedAnimation(
    parent: _ctrl,
    curve: _ease,
    reverseCurve: Curves.easeInCubic,
  ));
  late final Animation<double> _fade = CurvedAnimation(
    parent: _ctrl,
    curve: Curves.easeOut,
    reverseCurve: Curves.easeIn,
  );
  late final AnimationController _dragCtrl = AnimationController.unbounded(
    vsync: this,
    value: 0.0,
  );

  bool _started = false;
  bool _dismissing = false;

  static const SpringDescription _returnSpring = SpringDescription(
    mass: 1.0,
    stiffness: 420.0,
    damping: 29.0,
  );

  @override
  void initState() {
    super.initState();
    HapticFeedback.lightImpact();
  }

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    if (!_started) {
      _started = true;
      final rm = MediaQuery.disableAnimationsOf(context);
      _ctrl.duration = rm ? _reducedFade : const Duration(milliseconds: 300);
      _ctrl.reverseDuration =
          rm ? _reducedFade : const Duration(milliseconds: 200);
      _ctrl.forward();
    }
  }

  @override
  void dispose() {
    _ctrl.dispose();
    _dragCtrl.dispose();
    super.dispose();
  }

  Future<void> dismissAnimated() async {
    if (_dismissing || !mounted) return;
    _dismissing = true;
    widget.onPauseTimer();
    try {
      await _ctrl.reverse();
    } catch (_) {}
    if (mounted) widget.onRemoved();
  }

  (String label, Color fg, Color bg, IconData icon) _meta(OasisColors c) {
    switch (widget.payload.event) {
      case 'offline':
        return ('矿机离线', c.badText, c.badBg, Icons.wifi_off_rounded);
      case 'overheat':
        return ('高温告警', c.amberText, c.amberBg, Icons.thermostat_rounded);
      case 'fault':
        return ('矿工故障', c.badText, c.badBg, Icons.warning_amber_rounded);
      case 'recovered':
        return ('恢复在线', c.okText, c.okBg, Icons.check_circle_rounded);
      default:
        return ('系统告警', c.blueText, c.blueBg, Icons.notifications_active_rounded);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final p = widget.payload;
    final (label, fg, bg, icon) = _meta(c);
    final viewPad = MediaQuery.paddingOf(context);
    final rm = MediaQuery.disableAnimationsOf(context);
    final hasRoute = p.route.isNotEmpty && widget.onTap != null;

    final card = GlisseGlassSurface(
      radius: 16,
      blur: 18,
      tintColors: c.isDark
          ? [Color.lerp(const Color(0xAA1F242C), bg, 0.25)!, const Color(0xBE14181E)]
          : [const Color(0xD8FFFFFF), Color.lerp(const Color(0xCCF2F5F8), bg, 0.20)!],
      boxShadow: [
        BoxShadow(
          color: fg.withValues(alpha: c.isDark ? 0.22 : 0.14),
          blurRadius: 20,
          offset: const Offset(0, 8),
          spreadRadius: -4,
        ),
      ],
      child: Material(
        type: MaterialType.transparency,
        child: InkWell(
          onTap: hasRoute ? widget.onTap : dismissAnimated,
          child: Padding(
            padding: const EdgeInsets.all(12),
          child: Row(
            children: [
              Container(
                width: 38,
                height: 38,
                decoration: BoxDecoration(
                  color: bg,
                  borderRadius: BorderRadius.circular(10),
                ),
                child: Icon(icon, size: 19, color: fg),
              ),
              const SizedBox(width: 11),
              Expanded(
                child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        DecoratedBox(
                          decoration: BoxDecoration(
                            color: bg,
                            borderRadius: BorderRadius.circular(5),
                          ),
                          child: Padding(
                            padding: const EdgeInsets.symmetric(
                              horizontal: 6,
                              vertical: 1.5,
                            ),
                            child: Text(
                              label,
                              style: TextStyle(
                                color: fg,
                                fontSize: 10.5,
                                fontWeight: FontWeight.w700,
                              ),
                            ),
                          ),
                        ),
                        const SizedBox(width: 7),
                        Expanded(
                          child: Text(
                            p.title,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: 13.5,
                              fontWeight: FontWeight.w600,
                              color: c.text,
                            ),
                          ),
                        ),
                      ],
                    ),
                    if (p.body.isNotEmpty) ...[
                      const SizedBox(height: 3),
                      Text(
                        p.body,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                          fontSize: 12.5,
                          color: c.text2,
                          height: 1.35,
                        ),
                      ),
                    ],
                  ],
                ),
              ),
              const SizedBox(width: 4),
              IconButton(
                visualDensity: VisualDensity.compact,
                icon: Icon(Icons.close_rounded, size: 18, color: c.muted),
                onPressed: dismissAnimated,
              ),
            ],
          ),
          ),
        ),
      ),
    );

    final draggable = GestureDetector(
      behavior: HitTestBehavior.translucent,
      onVerticalDragStart: (_) {
        widget.onPauseTimer();
        _dragCtrl.stop();
      },
      onVerticalDragUpdate: (d) {
        final next = _dragCtrl.value + d.delta.dy;
        _dragCtrl.value = next > 0 ? next * 0.25 : next;
      },
      onVerticalDragEnd: (d) {
        final vy = d.primaryVelocity ?? 0;
        if (_dragCtrl.value < -36 || vy < -420) {
          dismissAnimated();
        } else {
          final sim = SpringSimulation(_returnSpring, _dragCtrl.value, 0, vy);
          _dragCtrl.animateWith(sim);
          widget.onResumeTimer();
        }
      },
      onVerticalDragCancel: () {
        final sim = SpringSimulation(_returnSpring, _dragCtrl.value, 0, 0);
        _dragCtrl.animateWith(sim);
        widget.onResumeTimer();
      },
      child: AnimatedBuilder(
        animation: _dragCtrl,
        child: card,
        builder: (_, child) => Transform.translate(
          offset: Offset(0, _dragCtrl.value),
          child: child,
        ),
      ),
    );

    return Positioned(
      top: viewPad.top + 8,
      left: math.max(12, viewPad.left + 8),
      right: math.max(12, viewPad.right + 8),
      child: Align(
        alignment: Alignment.topCenter,
        child: ConstrainedBox(
          constraints: const BoxConstraints(
            maxWidth: OasisResponsive.maxSheetWidth,
          ),
          child: rm
              ? FadeTransition(opacity: _fade, child: draggable)
              : SlideTransition(
                  position: _slide,
                  child: FadeTransition(opacity: _fade, child: draggable),
                ),
        ),
      ),
    );
  }
}
