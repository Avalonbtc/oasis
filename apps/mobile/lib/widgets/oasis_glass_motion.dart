import 'dart:math' as math;
import 'dart:ui' show ImageFilter;

import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter/physics.dart';
import 'package:flutter/services.dart';

import '../core/native_nav_bridge.dart';
import '../core/responsive.dart';
import '../core/theme.dart';
import 'oasis_ui.dart' show OasisBrandMark;

/// Shared 120fps motion tokens and OS Reduced Motion helper for Oasis.
class OasisMotion {
  OasisMotion._();

  static const Curve continuityCurve = Cubic(0.32, 0.72, 0.0, 1.0);
  static const Curve fluidCurve = Cubic(0.22, 1.0, 0.36, 1.0);
  static const Duration reducedFadeDuration = Duration(milliseconds: 150);
  static const ScrollPhysics scrollPhysics =
      AlwaysScrollableScrollPhysics(parent: BouncingScrollPhysics());

  static bool reduceMotion(BuildContext context) =>
      MediaQuery.disableAnimationsOf(context);
}

/// Interactive iOS swipe-back route with continuity timing and Reduced Motion fade fallback.
class OasisPageRoute<T> extends CupertinoPageRoute<T> {
  OasisPageRoute({
    required super.builder,
    super.settings,
    super.title,
    super.maintainState = true,
    super.fullscreenDialog = false,
  });

  @override
  Duration get transitionDuration => const Duration(milliseconds: 400);

  @override
  Duration get reverseTransitionDuration => const Duration(milliseconds: 300);

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    if (OasisMotion.reduceMotion(context)) {
      return FadeTransition(
        opacity: CurvedAnimation(parent: animation, curve: Curves.easeOut),
        child: child,
      );
    }
    return super.buildTransitions(context, animation, secondaryAnimation, child);
  }
}

/// Tracks active modal sheet progress so underlying content smoothly recedes to scale 0.94.
class OasisSheetDepth {
  OasisSheetDepth._();

  static final ValueNotifier<double> progress = ValueNotifier<double>(0.0);
  static final Map<Object, double> _active = <Object, double>{};

  static void update(Object token, double value) {
    final clamped = value.clamp(0.0, 1.0);
    if (clamped <= 0.0005) {
      _active.remove(token);
    } else {
      _active[token] = clamped;
    }
    _recompute();
  }

  static void remove(Object token) {
    if (_active.remove(token) != null) {
      _recompute();
    }
  }

  static void _recompute() {
    var maxVal = 0.0;
    for (final v in _active.values) {
      if (v > maxVal) maxVal = v;
    }
    if ((progress.value - maxVal).abs() > 0.0005 ||
        (maxVal == 0.0 && progress.value != 0.0)) {
      progress.value = maxVal;
    }
  }
}

/// Pure-GPU backdrop wrapper that scales underlying content to 0.94 while a sheet opens/drags.
/// Zero saveLayer, zero relayout, bypassed at rest and under Reduced Motion.
class OasisDepthBackdrop extends StatelessWidget {
  final Widget child;
  const OasisDepthBackdrop({super.key, required this.child});

  @override
  Widget build(BuildContext context) {
    if (OasisMotion.reduceMotion(context)) {
      return child;
    }
    return AnimatedBuilder(
      animation: OasisSheetDepth.progress,
      child: RepaintBoundary(child: child),
      builder: (_, cachedChild) {
        final t = OasisSheetDepth.progress.value;
        if (t <= 0.0005) return cachedChild!;
        return Transform.scale(
          scale: 1.0 - 0.06 * t,
          alignment: Alignment.center,
          child: cachedChild,
        );
      },
    );
  }
}

/// Presents a modal bottom sheet coupled to [OasisDepthBackdrop] (0.94 receding depth).
Future<T?> showOasisBottomSheet<T>({
  required BuildContext context,
  required WidgetBuilder builder,
  bool isScrollControlled = true,
  bool useRootNavigator = false,
  bool isDismissible = true,
  bool enableDrag = true,
  Color? barrierColor,
}) {
  final navigator = Navigator.of(context, rootNavigator: useRootNavigator);
  final reduceMotion = OasisMotion.reduceMotion(context);
  final themes = InheritedTheme.capture(from: context, to: navigator.context);
  final isDark = Theme.of(context).brightness == Brightness.dark;
  final effectiveBarrier =
      barrierColor ?? Colors.black.withAlpha(isDark ? 128 : 96);

  return navigator.push<T>(
    _OasisModalBottomSheetRoute<T>(
      builder: builder,
      capturedThemes: themes,
      isScrollControlled: isScrollControlled,
      isDismissible: isDismissible,
      enableDrag: enableDrag,
      modalBarrierColor: effectiveBarrier,
      reduceMotion: reduceMotion,
    ),
  );
}

class _OasisModalBottomSheetRoute<T> extends ModalBottomSheetRoute<T> {
  final bool reduceMotion;
  final Object _depthToken = Object();
  AnimationController? _trackedCtrl;

  _OasisModalBottomSheetRoute({
    required super.builder,
    super.capturedThemes,
    required super.isScrollControlled,
    super.isDismissible = true,
    super.enableDrag = true,
    super.modalBarrierColor,
    required this.reduceMotion,
  }) : super(
          backgroundColor: Colors.transparent,
          elevation: 0,
          sheetAnimationStyle: AnimationStyle(
            duration: reduceMotion
                ? OasisMotion.reducedFadeDuration
                : const Duration(milliseconds: 420),
            reverseDuration: reduceMotion
                ? OasisMotion.reducedFadeDuration
                : const Duration(milliseconds: 300),
            curve:
                reduceMotion ? Curves.easeOut : OasisMotion.continuityCurve,
            reverseCurve:
                reduceMotion ? Curves.easeIn : OasisMotion.continuityCurve,
          ),
        );

  void _syncDepth() {
    if (reduceMotion) return;
    final ctrl = _trackedCtrl;
    if (ctrl == null) return;
    final raw = ctrl.value;
    final curved = (ctrl.status == AnimationStatus.forward ||
            ctrl.status == AnimationStatus.reverse)
        ? OasisMotion.continuityCurve.transform(raw)
        : raw;
    OasisSheetDepth.update(_depthToken, curved);
  }

  @override
  AnimationController createAnimationController() {
    final ctrl = super.createAnimationController();
    _trackedCtrl = ctrl;
    if (!reduceMotion) {
      ctrl.addListener(_syncDepth);
    }
    return ctrl;
  }

  @override
  Widget buildTransitions(
    BuildContext context,
    Animation<double> animation,
    Animation<double> secondaryAnimation,
    Widget child,
  ) {
    if (reduceMotion) {
      return FadeTransition(
        opacity: CurvedAnimation(parent: animation, curve: Curves.easeOut),
        child: child,
      );
    }
    return super.buildTransitions(context, animation, secondaryAnimation, child);
  }

  @override
  void dispose() {
    _trackedCtrl?.removeListener(_syncDepth);
    OasisSheetDepth.remove(_depthToken);
    super.dispose();
  }
}

/// Builds a 4x5 color filter matrix combining saturation & brightness boost
/// matching Glisse's `backdrop-filter: blur(16px) brightness(...) saturate(...)`.
List<double> _glisseColorMatrix(double saturate, double brightness) {
  final s = saturate;
  final b = brightness;
  const r = 0.2126;
  const g = 0.7152;
  const bl = 0.0722;
  final sr = (1 - s) * r;
  final sg = (1 - s) * g;
  final sb = (1 - s) * bl;
  return <double>[
    (sr + s) * b, sg * b,       sb * b,       0, 0,
    sr * b,       (sg + s) * b, sb * b,       0, 0,
    sr * b,       sg * b,       (sb + s) * b, 0, 0,
    0,            0,            0,            1, 0,
  ];
}

/// Glisse-faithful optical Liquid Glass surface (`https://glisse.kelvinzhang.com/`):
/// - Real frosted `BackdropFilter` with saturation & brightness boost
/// - Translucent tinted glass body (`--lg-glass`)
/// - 135° directional Fresnel specular rim (`_GlisseRimPainter`)
/// - Crisp top inner catchlight sheen & soft depth shadow
///
/// Use on floating chrome (docks, side rails, sheets, pills, push banners) rather
/// than dozens of scrolling list cards so scrolling stays locked 120fps.
class GlisseGlassSurface extends StatelessWidget {
  final Widget child;
  final double radius;
  final double blur;
  final double saturate;
  final double? brightness;
  final List<Color>? tintColors;
  final EdgeInsetsGeometry padding;
  final List<BoxShadow>? boxShadow;

  const GlisseGlassSurface({
    super.key,
    required this.child,
    this.radius = 24,
    this.blur = 16.0,
    this.saturate = 1.65,
    this.brightness,
    this.tintColors,
    this.padding = EdgeInsets.zero,
    this.boxShadow,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final rm = OasisMotion.reduceMotion(context);
    final effBrightness = brightness ?? (c.isDark ? 1.06 : 1.02);
    final fills = tintColors ??
        (c.isDark
            ? const [Color(0x942B3038), Color(0xA8181D23)]
            : const [Color(0xB3FFFFFF), Color(0x9CEEF2F6)]);
    final rrect = BorderRadius.circular(radius);

    final innerContent = CustomPaint(
      foregroundPainter: _GlisseRimPainter(
        radius: radius,
        isDark: c.isDark,
      ),
      child: DecoratedBox(
        decoration: BoxDecoration(
          borderRadius: rrect,
          gradient: LinearGradient(
            begin: Alignment.topLeft,
            end: Alignment.bottomRight,
            colors: fills,
          ),
        ),
        child: Padding(padding: padding, child: child),
      ),
    );

    return DecoratedBox(
      decoration: BoxDecoration(
        borderRadius: rrect,
        boxShadow: boxShadow ??
            [
              BoxShadow(
                color: Colors.black.withAlpha(c.isDark ? 135 : 28),
                blurRadius: 24,
                offset: const Offset(0, 10),
                spreadRadius: -4,
              ),
            ],
      ),
      child: ClipRRect(
        borderRadius: rrect,
        child: rm
            ? innerContent
            : BackdropFilter(
                filter: ImageFilter.compose(
                  outer: ImageFilter.blur(sigmaX: blur, sigmaY: blur),
                  inner: ColorFilter.matrix(
                    _glisseColorMatrix(saturate, effBrightness),
                  ),
                ),
                child: innerContent,
              ),
      ),
    );
  }
}

class _GlisseRimPainter extends CustomPainter {
  final double radius;
  final bool isDark;

  const _GlisseRimPainter({required this.radius, required this.isDark});

  @override
  void paint(Canvas canvas, Size size) {
    final rect = Offset.zero & size;
    final rrect = RRect.fromRectAndRadius(
      rect.deflate(0.6),
      Radius.circular(math.max(0, radius - 0.6)),
    );
    final rimPaint = Paint()
      ..style = PaintingStyle.stroke
      ..strokeWidth = 1.15
      ..shader = LinearGradient(
        begin: Alignment.topLeft,
        end: Alignment.bottomRight,
        colors: isDark
            ? const [
                Color(0xA6FFFFFF), // overhead Fresnel catchlight
                Color(0x28FFFFFF), // translucent grazing edge
                Color(0x14FFFFFF), // shadow side
                Color(0x52FFFFFF), // soft refracted bounce light
              ]
            : const [
                Color(0xF0FFFFFF),
                Color(0x55FFFFFF),
                Color(0x24000000),
                Color(0xB8FFFFFF),
              ],
        stops: const [0.0, 0.34, 0.68, 1.0],
      ).createShader(rect);
    canvas.drawRRect(rrect, rimPaint);

    // Subtle crisp inner highlight line along the top bezel
    final inset = math.min(radius * 0.7, size.width * 0.25);
    if (size.width > inset * 2 + 8) {
      final linePaint = Paint()
        ..strokeWidth = 0.9
        ..shader = LinearGradient(
          colors: [
            Colors.white.withAlpha(0),
            Colors.white.withAlpha(isDark ? 115 : 190),
            Colors.white.withAlpha(0),
          ],
        ).createShader(Rect.fromLTWH(inset, 0, size.width - inset * 2, 1));
      canvas.drawLine(
        Offset(inset, 1.25),
        Offset(size.width - inset, 1.25),
        linePaint,
      );
    }
  }

  @override
  bool shouldRepaint(_GlisseRimPainter oldDelegate) =>
      oldDelegate.radius != radius || oldDelegate.isDark != isDark;
}

/// Glisse-faithful frosted Liquid Glass bottom sheet container
/// with specular Fresnel rim & drag handle.
class GlassBottomSheetShell extends StatelessWidget {
  final Widget child;
  final double radius;
  final double? maxHeightFraction;
  final EdgeInsetsGeometry padding;

  const GlassBottomSheetShell({
    super.key,
    required this.child,
    this.radius = 26,
    this.maxHeightFraction,
    this.padding = const EdgeInsets.fromLTRB(16, 10, 16, 18),
  });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final viewPad = MediaQuery.paddingOf(context);
    final maxH = maxHeightFraction != null
        ? MediaQuery.sizeOf(context).height * maxHeightFraction!
        : double.infinity;

    return Padding(
      padding: EdgeInsets.fromLTRB(
        math.max(10, viewPad.left + 8),
        24,
        math.max(10, viewPad.right + 8),
        math.max(10, viewPad.bottom),
      ),
      child: Align(
        alignment: Alignment.bottomCenter,
        heightFactor: 1.0,
        child: ConstrainedBox(
          constraints: BoxConstraints(
            maxWidth: OasisResponsive.maxSheetWidth,
            maxHeight: maxH,
          ),
          child: RepaintBoundary(
            child: GlisseGlassSurface(
              radius: radius,
              blur: 20,
              tintColors: c.isDark
                  ? const [Color(0xD8222831), Color(0xE814181E)]
                  : const [Color(0xDCFFFFFF), Color(0xE6F2F5F8)],
              boxShadow: [
                BoxShadow(
                  color: Colors.black.withAlpha(c.isDark ? 160 : 34),
                  blurRadius: 30,
                  offset: const Offset(0, 12),
                  spreadRadius: -4,
                ),
              ],
              padding: padding,
              child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Center(
                    child: Container(
                      width: 36,
                      height: 4,
                      margin: const EdgeInsets.only(bottom: 12),
                      decoration: BoxDecoration(
                        color: c.isDark
                            ? Colors.white.withAlpha(72)
                            : Colors.black.withAlpha(46),
                        borderRadius: BorderRadius.circular(999),
                      ),
                    ),
                  ),
                  Flexible(child: child),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Compact optical Liquid Glass pill (used for AppBar farm switcher).
class GlassPill extends StatelessWidget {
  final Widget child;
  final VoidCallback? onTap;
  final EdgeInsetsGeometry padding;

  const GlassPill({
    super.key,
    required this.child,
    this.onTap,
    this.padding = const EdgeInsets.symmetric(horizontal: 11, vertical: 6),
  });

  @override
  Widget build(BuildContext context) {
    final body = GlisseGlassSurface(
      radius: 999,
      blur: 14,
      padding: padding,
      boxShadow: const [],
      child: child,
    );
    if (onTap == null) return body;
    return Material(
      type: MaterialType.transparency,
      borderRadius: BorderRadius.circular(999),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: body,
      ),
    );
  }
}

/// Tab descriptor for [GlassFloatingDock].
typedef GlassDockItem = ({
  IconData icon,
  IconData activeIcon,
  String label,
  int badgeCount,
});

/// Zero-BackdropFilter locked-120fps optical Liquid Glass floating pill dock:
/// - Underdamped Apple spring physics (mass 1, stiffness 340, damping 25)
/// - Velocity-coupled liquid droplet stretch lens
/// - Specular top highlight rim & hairline optical glass border
/// - Horizontal drag-to-scrub & tap with haptic feedback
class GlassFloatingDock extends StatefulWidget {
  final int currentIndex;
  final ValueChanged<int> onTap;
  final List<GlassDockItem> items;

  const GlassFloatingDock({
    super.key,
    required this.currentIndex,
    required this.onTap,
    required this.items,
  });

  @override
  State<GlassFloatingDock> createState() => _GlassFloatingDockState();
}

class _GlassFloatingDockState extends State<GlassFloatingDock>
    with SingleTickerProviderStateMixin {
  late final AnimationController _posCtrl = AnimationController.unbounded(
    vsync: this,
    value: widget.currentIndex.toDouble(),
  );
  bool _dragging = false;

  static const SpringDescription _iosSpring = SpringDescription(
    mass: 1.0,
    stiffness: 340.0,
    damping: 25.0,
  );

  @override
  void didUpdateWidget(covariant GlassFloatingDock oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.currentIndex != widget.currentIndex && !_dragging) {
      if (OasisMotion.reduceMotion(context)) {
        _posCtrl.value = widget.currentIndex.toDouble();
      } else {
        _posCtrl.animateWith(
          SpringSimulation(
            _iosSpring,
            _posCtrl.value,
            widget.currentIndex.toDouble(),
            _posCtrl.velocity,
          ),
        );
      }
    }
  }

  @override
  void dispose() {
    _posCtrl.dispose();
    super.dispose();
  }

  void _scrubUpdate(double localX, double width, int n) {
    if (width <= 0 || n <= 1) return;
    final slotW = width / n;
    final target = ((localX - slotW / 2) / slotW).clamp(0.0, (n - 1).toDouble());
    _posCtrl.value = target;
  }

  void _scrubEnd(double velocityPx, double width, int n) {
    _dragging = false;
    final snapped = _posCtrl.value.round().clamp(0, n - 1);
    final slotW = width / n;
    final velUnits = slotW > 0 ? velocityPx / slotW : 0.0;
    if (OasisMotion.reduceMotion(context)) {
      _posCtrl.value = snapped.toDouble();
    } else {
      _posCtrl.animateWith(
        SpringSimulation(
          _iosSpring,
          _posCtrl.value,
          snapped.toDouble(),
          velUnits,
        ),
      );
    }
    if (snapped != widget.currentIndex) {
      HapticFeedback.selectionClick();
      widget.onTap(snapped);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final viewPad = MediaQuery.paddingOf(context);
    final n = widget.items.length;

    return Padding(
      padding: EdgeInsets.fromLTRB(
        math.max(16, viewPad.left + 10),
        0,
        math.max(16, viewPad.right + 10),
        math.max(12, viewPad.bottom + 6),
      ),
      child: Align(
        alignment: Alignment.bottomCenter,
        heightFactor: 1.0,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 460),
          child: SizedBox(
            height: 64,
            child: Stack(
              children: [
                // Glisse-faithful frosted Liquid Glass dock shell
                Positioned.fill(
                  child: RepaintBoundary(
                    child: GlisseGlassSurface(
                      radius: 999,
                      blur: 18,
                      saturate: 1.7,
                      tintColors: c.dockShell,
                      boxShadow: [
                        BoxShadow(
                          color: Colors.black.withAlpha(c.isDark ? 160 : 32),
                          blurRadius: 26,
                          offset: const Offset(0, 10),
                          spreadRadius: -4,
                        ),
                      ],
                      child: const SizedBox.expand(),
                    ),
                  ),
                ),
                // Foreground spring-animated liquid lens & tabs in isolated RepaintBoundary
                Positioned.fill(
                  child: Padding(
                    padding: const EdgeInsets.all(5),
                    child: RepaintBoundary(
                      child: LayoutBuilder(
                        builder: (_, constraints) {
                          final width = constraints.maxWidth;
                          final slotW = width / n;
                          final rm = OasisMotion.reduceMotion(context);

                          return GestureDetector(
                            behavior: HitTestBehavior.translucent,
                            onHorizontalDragStart: (d) {
                              _dragging = true;
                              _posCtrl.stop();
                              _scrubUpdate(d.localPosition.dx, width, n);
                            },
                            onHorizontalDragUpdate: (d) {
                              _scrubUpdate(d.localPosition.dx, width, n);
                            },
                            onHorizontalDragEnd: (d) {
                              _scrubEnd(d.primaryVelocity ?? 0, width, n);
                            },
                            onHorizontalDragCancel: () {
                              _scrubEnd(0, width, n);
                            },
                            child: AnimatedBuilder(
                              animation: _posCtrl,
                              builder: (_, __) {
                                final pos = _posCtrl.value
                                    .clamp(0.0, (n - 1).toDouble());
                                final vel = _posCtrl.velocity;
                                final stretch = rm
                                    ? 0.0
                                    : (vel.abs() / 18.0).clamp(0.0, 0.22);
                                final scaleX = 1.0 + stretch * 0.65;
                                final scaleY = 1.0 - stretch * 0.68;
                                final renderedW = slotW * scaleX;
                                final leadShift =
                                    vel.sign * stretch * slotW * 0.08;
                                final centerX = ((pos + 0.5) * slotW + leadShift)
                                    .clamp(
                                      renderedW / 2,
                                      math.max(renderedW / 2,
                                          width - renderedW / 2),
                                    );
                                final dx = centerX - slotW / 2;

                                return Stack(
                                  clipBehavior: Clip.none,
                                  children: [
                                    Positioned(
                                      left: 0,
                                      top: 0,
                                      width: slotW,
                                      height: 54.0,
                                      child: Transform.translate(
                                        offset: Offset(dx, 0),
                                        child: Transform(
                                          alignment: Alignment.center,
                                          transform: Matrix4.diagonal3Values(
                                            scaleX,
                                            scaleY,
                                            1.0,
                                          ),
                                          child: DecoratedBox(
                                            decoration: BoxDecoration(
                                              borderRadius:
                                                  BorderRadius.circular(999),
                                              gradient: LinearGradient(
                                                begin: Alignment.topCenter,
                                                end: Alignment.bottomCenter,
                                                colors: c.dockLens,
                                              ),
                                              border: Border.all(
                                                color: c.dockLensBorder,
                                                width: 0.8,
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                    ),
                                    Row(
                                      children: [
                                        for (int i = 0; i < n; i++)
                                          Expanded(
                                            child: _LiquidDockTab(
                                              item: widget.items[i],
                                              closeness: (1.0 - (pos - i).abs())
                                                  .clamp(0.0, 1.0),
                                              reduceMotion: rm,
                                              activeColor: c.dockActive,
                                              inactiveColor: c.dockInactive,
                                              badgeBg: c.bad,
                                              onTap: () {
                                                HapticFeedback.selectionClick();
                                                widget.onTap(i);
                                              },
                                            ),
                                          ),
                                      ],
                                    ),
                                  ],
                                );
                              },
                            ),
                          );
                        },
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _LiquidDockTab extends StatelessWidget {
  final GlassDockItem item;
  final double closeness;
  final bool reduceMotion;
  final Color activeColor;
  final Color inactiveColor;
  final Color badgeBg;
  final VoidCallback onTap;

  const _LiquidDockTab({
    required this.item,
    required this.closeness,
    required this.reduceMotion,
    required this.activeColor,
    required this.inactiveColor,
    required this.badgeBg,
    required this.onTap,
  });

  @override
  Widget build(BuildContext context) {
    final color = Color.lerp(inactiveColor, activeColor, closeness)!;
    final scale = reduceMotion ? 1.0 : (1.0 + closeness * 0.08);
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Transform.scale(
            scale: scale,
            child: Stack(
              clipBehavior: Clip.none,
              children: [
                Icon(
                  closeness > 0.5 ? item.activeIcon : item.icon,
                  size: 20.5,
                  color: color,
                ),
                if (item.badgeCount > 0)
                  Positioned(
                    right: -8,
                    top: -4,
                    child: Container(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 4,
                        vertical: 1,
                      ),
                      constraints: const BoxConstraints(minWidth: 15),
                      decoration: BoxDecoration(
                        color: badgeBg,
                        borderRadius: BorderRadius.circular(999),
                      ),
                      child: Text(
                        item.badgeCount > 99 ? '99+' : '${item.badgeCount}',
                        textAlign: TextAlign.center,
                        style: const TextStyle(
                          color: Colors.white,
                          fontSize: 9,
                          fontWeight: FontWeight.w700,
                          height: 1.1,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ),
          const SizedBox(height: 2),
          Text(
            item.label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: 10.2,
              fontWeight: closeness > 0.5 ? FontWeight.w600 : FontWeight.w500,
              color: color,
              letterSpacing: -0.1,
            ),
          ),
        ],
      ),
    );
  }
}

/// 120fps fluid cross-glide tab viewport:
/// - Caches per-tab RepaintBoundary widgets so AnimatedBuilder never rebuilds tab subtrees.
/// - Zero Transform/FadeTransition compositor layers when at rest (!transitioning).
class SmoothTabStack extends StatefulWidget {
  final int index;
  final List<Widget> children;

  const SmoothTabStack({
    super.key,
    required this.index,
    required this.children,
  });

  @override
  State<SmoothTabStack> createState() => _SmoothTabStackState();
}

class _SmoothTabStackState extends State<SmoothTabStack>
    with SingleTickerProviderStateMixin {
  late final AnimationController _ctrl = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 280),
    value: 1.0,
  )..addStatusListener((status) {
      if (status == AnimationStatus.completed && _prevIndex != null) {
        if (mounted) setState(() => _prevIndex = null);
      }
    });

  int? _prevIndex;
  int _direction = 1;
  late final Set<int> _mountedTabs = {widget.index};
  late List<Widget> _cachedPages = _wrapChildren(widget.children);

  late final Animation<double> _inOpacity = _MappedAnim(
    _ctrl,
    (v) => (OasisMotion.fluidCurve.transform(v) * 1.45).clamp(0.0, 1.0),
  );
  late final Animation<double> _outOpacity = _MappedAnim(
    _ctrl,
    (v) => (1.0 - OasisMotion.fluidCurve.transform(v) * 1.25).clamp(0.0, 1.0),
  );

  List<Widget> _wrapChildren(List<Widget> children) => [
        for (int i = 0; i < children.length; i++)
          _mountedTabs.contains(i)
              ? RepaintBoundary(child: children[i])
              : const SizedBox.shrink(),
      ];

  @override
  void didUpdateWidget(covariant SmoothTabStack oldWidget) {
    super.didUpdateWidget(oldWidget);
    final newlyMounted = _mountedTabs.add(widget.index);
    if (newlyMounted || oldWidget.children.length != widget.children.length) {
      _cachedPages = _wrapChildren(widget.children);
    } else {
      for (int i = 0; i < widget.children.length; i++) {
        if (_mountedTabs.contains(i) &&
            !identical(widget.children[i], oldWidget.children[i])) {
          _cachedPages[i] = RepaintBoundary(child: widget.children[i]);
        }
      }
    }
    if (oldWidget.index != widget.index) {
      final rm = OasisMotion.reduceMotion(context);
      _ctrl.duration = rm
          ? OasisMotion.reducedFadeDuration
          : const Duration(milliseconds: 280);
      _prevIndex = oldWidget.index;
      _direction = widget.index > oldWidget.index ? 1 : -1;
      _ctrl.forward(from: 0.0);
    }
  }

  @override
  void dispose() {
    _ctrl.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final rm = OasisMotion.reduceMotion(context);

    return LayoutBuilder(
      builder: (_, constraints) {
        final w = constraints.maxWidth;
        return AnimatedBuilder(
          animation: _ctrl,
          builder: (_, __) {
            final t = OasisMotion.fluidCurve.transform(_ctrl.value);
            final transitioning = _prevIndex != null && _ctrl.value < 1.0;

            return Stack(
              fit: StackFit.expand,
              clipBehavior: Clip.hardEdge,
              children: [
                for (int i = 0; i < _cachedPages.length; i++)
                  _buildSlot(i, _cachedPages[i], w, t, transitioning, rm),
              ],
            );
          },
        );
      },
    );
  }

  Widget _buildSlot(
    int i,
    Widget page,
    double width,
    double t,
    bool transitioning,
    bool reduceMotion,
  ) {
    final isCurrent = i == widget.index;
    final isOutgoing = transitioning && i == _prevIndex;
    final visible = isCurrent || isOutgoing;

    if (!transitioning) {
      return Offstage(
        offstage: !isCurrent,
        child: TickerMode(
          enabled: isCurrent,
          child: page,
        ),
      );
    }

    double dx = 0.0;
    double scale = 1.0;
    Animation<double> opacity = kAlwaysCompleteAnimation;

    if (isCurrent) {
      dx = reduceMotion ? 0.0 : _direction * width * 0.18 * (1.0 - t);
      scale = reduceMotion ? 1.0 : (0.982 + 0.018 * t);
      opacity = _inOpacity;
    } else if (isOutgoing) {
      dx = reduceMotion ? 0.0 : -_direction * width * 0.12 * t;
      scale = reduceMotion ? 1.0 : (1.0 - 0.018 * t);
      opacity = _outOpacity;
    }

    return Offstage(
      offstage: !visible,
      child: TickerMode(
        enabled: visible,
        child: IgnorePointer(
          ignoring: !isCurrent,
          child: Transform.translate(
            offset: Offset(dx, 0),
            child: Transform.scale(
              scale: scale,
              alignment: Alignment.center,
              child: FadeTransition(opacity: opacity, child: page),
            ),
          ),
        ),
      ),
    );
  }
}

class _MappedAnim extends Animation<double> {
  final Animation<double> _parent;
  final double Function(double) _map;

  _MappedAnim(this._parent, this._map);

  @override
  void addListener(VoidCallback listener) => _parent.addListener(listener);
  @override
  void removeListener(VoidCallback listener) => _parent.removeListener(listener);
  @override
  void addStatusListener(AnimationStatusListener listener) =>
      _parent.addStatusListener(listener);
  @override
  void removeStatusListener(AnimationStatusListener listener) =>
      _parent.removeStatusListener(listener);
  @override
  AnimationStatus get status => _parent.status;
  @override
  double get value => _map(_parent.value);
}

/// Zero-BackdropFilter locked-120fps Liquid Glass vertical sidebar for:
/// - iPhone Duo unfolded inner screens, landscape, and split-view multitasking (`foldedEdgeMode: false`).
/// - iPhone Duo folded outer screen inside the vertical status chrome strip (`foldedEdgeMode: true`).
/// - Respects asymmetric SafeArea insets & clears the folded status cluster automatically.
/// - Underdamped Apple spring vertical pill indicator with drag-to-scrub & haptics.
/// - Keeps navigation hierarchy strictly <= 2 levels with visible labels + badges.
class GlassSideRail extends StatefulWidget {
  final int currentIndex;
  final ValueChanged<int> onTap;
  final List<GlassDockItem> items;
  final bool extended;
  final bool foldedEdgeMode;
  final double? availableWidth;
  final double topClearance;

  const GlassSideRail({
    super.key,
    required this.currentIndex,
    required this.onTap,
    required this.items,
    this.extended = false,
    this.foldedEdgeMode = false,
    this.availableWidth,
    this.topClearance = 0.0,
  });

  @override
  State<GlassSideRail> createState() => _GlassSideRailState();
}

class _GlassSideRailState extends State<GlassSideRail>
    with SingleTickerProviderStateMixin {
  late final AnimationController _posCtrl = AnimationController.unbounded(
    vsync: this,
    value: widget.currentIndex.toDouble(),
  );
  bool _dragging = false;

  static const SpringDescription _iosSpring = SpringDescription(
    mass: 1.0,
    stiffness: 340.0,
    damping: 25.0,
  );

  @override
  void didUpdateWidget(covariant GlassSideRail oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.currentIndex != widget.currentIndex && !_dragging) {
      if (OasisMotion.reduceMotion(context)) {
        _posCtrl.value = widget.currentIndex.toDouble();
      } else {
        _posCtrl.animateWith(
          SpringSimulation(
            _iosSpring,
            _posCtrl.value,
            widget.currentIndex.toDouble(),
            _posCtrl.velocity,
          ),
        );
      }
    }
  }

  @override
  void dispose() {
    _posCtrl.dispose();
    super.dispose();
  }

  void _scrubUpdate(double localY, double slotH, int n) {
    if (slotH <= 0 || n <= 1) return;
    final target =
        ((localY - slotH / 2) / slotH).clamp(0.0, (n - 1).toDouble());
    _posCtrl.value = target;
  }

  void _scrubEnd(double velocityPy, double slotH, int n) {
    _dragging = false;
    final snapped = _posCtrl.value.round().clamp(0, n - 1);
    final velUnits = slotH > 0 ? velocityPy / slotH : 0.0;
    if (OasisMotion.reduceMotion(context)) {
      _posCtrl.value = snapped.toDouble();
    } else {
      _posCtrl.animateWith(
        SpringSimulation(
          _iosSpring,
          _posCtrl.value,
          snapped.toDouble(),
          velUnits,
        ),
      );
    }
    if (snapped != widget.currentIndex) {
      HapticFeedback.selectionClick();
      widget.onTap(snapped);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final n = widget.items.length;
    final rm = OasisMotion.reduceMotion(context);
    final viewPad = MediaQuery.paddingOf(context);

    if (widget.foldedEdgeMode) {
      final stripW = widget.availableWidth ?? OasisResponsive.railWidth;
      final pillW = (stripW - 10.0).clamp(52.0, 68.0);
      final bottomPad = math.max(12.0, viewPad.bottom + 6.0);

      return Padding(
        padding: EdgeInsets.only(top: widget.topClearance, bottom: bottomPad),
        child: Align(
          alignment: Alignment.bottomCenter,
          child: RepaintBoundary(
            child: LayoutBuilder(
              builder: (_, constraints) {
                const innerVertPad = 12.0;
                final availH =
                    math.max(0.0, constraints.maxHeight - innerVertPad);
                final itemH = n > 0 ? (availH / n).clamp(44.0, 60.0) : 52.0;
                final groupH = itemH * n;

                return SizedBox(
                  width: pillW,
                  height: math.min(constraints.maxHeight, groupH + innerVertPad),
                  child: DecoratedBox(
                    decoration: BoxDecoration(
                      borderRadius: BorderRadius.circular(pillW / 2),
                      gradient: LinearGradient(
                        begin: Alignment.topCenter,
                        end: Alignment.bottomCenter,
                        colors: c.dockShell,
                      ),
                      border: Border.all(
                        color: c.isDark
                            ? Colors.white.withAlpha(46)
                            : Colors.black.withAlpha(22),
                        width: 0.9,
                      ),
                      boxShadow: [
                        BoxShadow(
                          color: Colors.black.withAlpha(c.isDark ? 120 : 20),
                          blurRadius: 18,
                          offset: const Offset(0, 6),
                          spreadRadius: -4,
                        ),
                      ],
                    ),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 4,
                        vertical: innerVertPad / 2,
                      ),
                      child: SingleChildScrollView(
                        physics: const BouncingScrollPhysics(),
                        child: SizedBox(
                          height: groupH,
                          child: GestureDetector(
                            behavior: HitTestBehavior.translucent,
                            onVerticalDragStart: (d) {
                              _dragging = true;
                              _posCtrl.stop();
                              _scrubUpdate(d.localPosition.dy, itemH, n);
                            },
                            onVerticalDragUpdate: (d) {
                              _scrubUpdate(d.localPosition.dy, itemH, n);
                            },
                            onVerticalDragEnd: (d) {
                              _scrubEnd(d.primaryVelocity ?? 0, itemH, n);
                            },
                            onVerticalDragCancel: () {
                              _scrubEnd(0, itemH, n);
                            },
                            child: AnimatedBuilder(
                              animation: _posCtrl,
                              builder: (_, __) {
                                final pos = _posCtrl.value
                                    .clamp(0.0, (n - 1).toDouble());
                                final vel = _posCtrl.velocity;
                                final stretch = rm
                                    ? 0.0
                                    : (vel.abs() / 18.0).clamp(0.0, 0.16);
                                final dy = pos * itemH;

                                return Stack(
                                  clipBehavior: Clip.none,
                                  children: [
                                    Positioned(
                                      left: 0,
                                      right: 0,
                                      top: 0,
                                      height: itemH,
                                      child: Transform.translate(
                                        offset: Offset(0, dy),
                                        child: Transform(
                                          alignment: Alignment.center,
                                          transform: Matrix4.diagonal3Values(
                                            1.0 - stretch * 0.25,
                                            1.0 + stretch * 0.45,
                                            1.0,
                                          ),
                                          child: DecoratedBox(
                                            decoration: BoxDecoration(
                                              borderRadius:
                                                  BorderRadius.circular(
                                                (pillW - 8) / 2,
                                              ),
                                              gradient: LinearGradient(
                                                begin: Alignment.topCenter,
                                                end: Alignment.bottomCenter,
                                                colors: c.dockLens,
                                              ),
                                              border: Border.all(
                                                color: c.dockLensBorder,
                                                width: 0.8,
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                    ),
                                    Column(
                                      children: [
                                        for (int i = 0; i < n; i++)
                                          SizedBox(
                                            height: itemH,
                                            width: double.infinity,
                                            child: _SideRailTab(
                                              item: widget.items[i],
                                              extended: false,
                                              compactFolded: true,
                                              closeness: (1.0 - (pos - i).abs())
                                                  .clamp(0.0, 1.0),
                                              reduceMotion: rm,
                                              activeColor: c.dockActive,
                                              inactiveColor: c.dockInactive,
                                              badgeBg: c.bad,
                                              onTap: () {
                                                HapticFeedback.selectionClick();
                                                widget.onTap(i);
                                              },
                                            ),
                                          ),
                                      ],
                                    ),
                                  ],
                                );
                              },
                            ),
                          ),
                        ),
                      ),
                    ),
                  ),
                );
              },
            ),
          ),
        ),
      );
    }

    final railW = widget.extended
        ? OasisResponsive.extendedRailWidth
        : OasisResponsive.railWidth;
    final itemH = widget.extended ? 50.0 : 62.0;
    final groupH = itemH * n;

    return SafeArea(
      right: false,
      child: Padding(
        padding: EdgeInsets.fromLTRB(
          math.max(10, viewPad.left > 0 ? 4 : 10),
          10,
          4,
          10,
        ),
        child: RepaintBoundary(
          child: SizedBox(
            width: railW,
            child: DecoratedBox(
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(24),
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: c.dockShell,
                ),
                border: Border.all(
                  color: c.isDark
                      ? Colors.white.withAlpha(46)
                      : Colors.black.withAlpha(22),
                  width: 0.9,
                ),
                boxShadow: [
                  BoxShadow(
                    color: Colors.black.withAlpha(c.isDark ? 120 : 20),
                    blurRadius: 20,
                    offset: const Offset(0, 6),
                    spreadRadius: -4,
                  ),
                ],
              ),
              child: Padding(
                padding:
                    const EdgeInsets.symmetric(horizontal: 6, vertical: 14),
                child: Column(
                  children: [
                    Padding(
                      padding: EdgeInsets.symmetric(
                        horizontal: widget.extended ? 10 : 0,
                        vertical: 4,
                      ),
                      child: Row(
                        mainAxisAlignment: widget.extended
                            ? MainAxisAlignment.start
                            : MainAxisAlignment.center,
                        children: [
                          const OasisBrandMark(size: 26),
                          if (widget.extended) ...[
                            const SizedBox(width: 10),
                            Flexible(
                              child: Text(
                                'Oasis',
                                maxLines: 1,
                                overflow: TextOverflow.ellipsis,
                                style: TextStyle(
                                  fontSize: 16,
                                  fontWeight: FontWeight.w700,
                                  color: c.text,
                                  letterSpacing: -0.2,
                                ),
                              ),
                            ),
                          ],
                        ],
                      ),
                    ),
                    const SizedBox(height: 16),
                    Expanded(
                      child: Align(
                        alignment: Alignment.topCenter,
                        child: SingleChildScrollView(
                          physics: const BouncingScrollPhysics(),
                          child: SizedBox(
                            height: groupH,
                            child: GestureDetector(
                              behavior: HitTestBehavior.translucent,
                              onVerticalDragStart: (d) {
                                _dragging = true;
                                _posCtrl.stop();
                                _scrubUpdate(d.localPosition.dy, itemH, n);
                              },
                              onVerticalDragUpdate: (d) {
                                _scrubUpdate(d.localPosition.dy, itemH, n);
                              },
                              onVerticalDragEnd: (d) {
                                _scrubEnd(d.primaryVelocity ?? 0, itemH, n);
                              },
                              onVerticalDragCancel: () {
                                _scrubEnd(0, itemH, n);
                              },
                              child: AnimatedBuilder(
                                animation: _posCtrl,
                                builder: (_, __) {
                                  final pos = _posCtrl.value
                                      .clamp(0.0, (n - 1).toDouble());
                                  final vel = _posCtrl.velocity;
                                  final stretch = rm
                                      ? 0.0
                                      : (vel.abs() / 18.0).clamp(0.0, 0.16);
                                  final dy = pos * itemH;

                                  return Stack(
                                    clipBehavior: Clip.none,
                                    children: [
                                      Positioned(
                                        left: 0,
                                        right: 0,
                                        top: 0,
                                        height: itemH,
                                        child: Transform.translate(
                                          offset: Offset(0, dy),
                                          child: Transform(
                                            alignment: Alignment.center,
                                            transform:
                                                Matrix4.diagonal3Values(
                                              1.0 - stretch * 0.25,
                                              1.0 + stretch * 0.45,
                                              1.0,
                                            ),
                                            child: DecoratedBox(
                                              decoration: BoxDecoration(
                                                borderRadius:
                                                    BorderRadius.circular(16),
                                                gradient: LinearGradient(
                                                  begin: Alignment.topCenter,
                                                  end: Alignment.bottomCenter,
                                                  colors: c.dockLens,
                                                ),
                                                border: Border.all(
                                                  color: c.dockLensBorder,
                                                  width: 0.8,
                                                ),
                                              ),
                                            ),
                                          ),
                                        ),
                                      ),
                                      Column(
                                        children: [
                                          for (int i = 0; i < n; i++)
                                            SizedBox(
                                              height: itemH,
                                              width: double.infinity,
                                              child: _SideRailTab(
                                                item: widget.items[i],
                                                extended: widget.extended,
                                                closeness:
                                                    (1.0 - (pos - i).abs())
                                                        .clamp(0.0, 1.0),
                                                reduceMotion: rm,
                                                activeColor: c.dockActive,
                                                inactiveColor: c.dockInactive,
                                                badgeBg: c.bad,
                                                onTap: () {
                                                  HapticFeedback
                                                      .selectionClick();
                                                  widget.onTap(i);
                                                },
                                              ),
                                            ),
                                        ],
                                      ),
                                    ],
                                  );
                                },
                              ),
                            ),
                          ),
                        ),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

class _SideRailTab extends StatelessWidget {
  final GlassDockItem item;
  final bool extended;
  final bool compactFolded;
  final double closeness;
  final bool reduceMotion;
  final Color activeColor;
  final Color inactiveColor;
  final Color badgeBg;
  final VoidCallback onTap;

  const _SideRailTab({
    required this.item,
    required this.extended,
    this.compactFolded = false,
    required this.closeness,
    required this.reduceMotion,
    required this.activeColor,
    required this.inactiveColor,
    required this.badgeBg,
    required this.onTap,
  });

  Widget _badge() => Container(
        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
        constraints: const BoxConstraints(minWidth: 16),
        decoration: BoxDecoration(
          color: badgeBg,
          borderRadius: BorderRadius.circular(999),
        ),
        child: Text(
          item.badgeCount > 99 ? '99+' : '${item.badgeCount}',
          textAlign: TextAlign.center,
          style: const TextStyle(
            color: Colors.white,
            fontSize: 9.5,
            fontWeight: FontWeight.w700,
            height: 1.15,
          ),
        ),
      );

  @override
  Widget build(BuildContext context) {
    final color = Color.lerp(inactiveColor, activeColor, closeness)!;
    final scale = reduceMotion ? 1.0 : (1.0 + closeness * 0.06);
    final iconWidget = Icon(
      closeness > 0.5 ? item.activeIcon : item.icon,
      size: compactFolded ? 19 : 21,
      color: color,
    );

    if (extended) {
      return GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: onTap,
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14),
          child: Row(
            children: [
              Transform.scale(scale: scale, child: iconWidget),
              const SizedBox(width: 12),
              Expanded(
                child: Text(
                  item.label,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                    fontSize: 13.5,
                    fontWeight:
                        closeness > 0.5 ? FontWeight.w600 : FontWeight.w500,
                    color: color,
                  ),
                ),
              ),
              if (item.badgeCount > 0) _badge(),
            ],
          ),
        ),
      );
    }

    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: onTap,
      child: Column(
        mainAxisAlignment: MainAxisAlignment.center,
        children: [
          Transform.scale(
            scale: scale,
            child: Stack(
              clipBehavior: Clip.none,
              children: [
                iconWidget,
                if (item.badgeCount > 0)
                  Positioned(right: -9, top: -4, child: _badge()),
              ],
            ),
          ),
          SizedBox(height: compactFolded ? 2 : 3),
          Text(
            item.label,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
              fontSize: compactFolded ? 9.5 : 10.5,
              fontWeight: closeness > 0.5 ? FontWeight.w600 : FontWeight.w500,
              color: color,
              letterSpacing: -0.1,
            ),
          ),
        ],
      ),
    );
  }
}

/// Crisp iOS-style Liquid Glass back button (>= 44x44 touch target).
class OasisBackButton extends StatelessWidget {
  final VoidCallback? onBack;
  final String tooltip;

  const OasisBackButton({
    super.key,
    this.onBack,
    this.tooltip = '返回',
  });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return Center(
      child: Tooltip(
        message: tooltip,
        child: Material(
          type: MaterialType.transparency,
          child: InkWell(
            customBorder: const CircleBorder(),
            onTap: () {
              HapticFeedback.lightImpact();
              if (onBack != null) {
                onBack!();
              } else {
                Navigator.of(context).maybePop();
              }
            },
            child: SizedBox.square(
              dimension: 44,
              child: Center(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: c.glassFill,
                    ),
                    border: Border.all(color: c.glassBorder, width: 0.85),
                  ),
                  child: SizedBox.square(
                    dimension: 34,
                    child: Icon(
                      Icons.arrow_back_ios_new_rounded,
                      size: 16,
                      color: c.text,
                    ),
                  ),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Vertical Liquid Glass back & action rail for:
/// - Unfolded iPhone Duo / landscape displays (leading edge, `foldedEdgeMode: false`).
/// - Folded iPhone Duo outer screen inside the status chrome strip (`foldedEdgeMode: true`).
/// Places optional actions at top AND a thumb-reachable 「返回」 pill at bottom.
class GlassSubPageBackRail extends StatelessWidget {
  final VoidCallback onBack;
  final List<Widget>? railActions;
  final bool foldedEdgeMode;
  final double? availableWidth;
  final double topClearance;

  const GlassSubPageBackRail({
    super.key,
    required this.onBack,
    this.railActions,
    this.foldedEdgeMode = false,
    this.availableWidth,
    this.topClearance = 0.0,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final viewPad = MediaQuery.paddingOf(context);

    Widget backPill({required double width, required double height}) =>
        Semantics(
          button: true,
          label: '返回',
          child: Tooltip(
            message: '返回上一页',
            child: Material(
              type: MaterialType.transparency,
              borderRadius: BorderRadius.circular(18),
              clipBehavior: Clip.antiAlias,
              child: InkWell(
                key: const Key('duo_back_button'),
                onTap: () {
                  HapticFeedback.lightImpact();
                  onBack();
                },
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    borderRadius: BorderRadius.circular(18),
                    gradient: LinearGradient(
                      begin: Alignment.topCenter,
                      end: Alignment.bottomCenter,
                      colors: c.dockLens,
                    ),
                    border: Border.all(
                      color: c.dockLensBorder,
                      width: 0.85,
                    ),
                  ),
                  child: SizedBox(
                    width: width,
                    height: height,
                    child: Column(
                      mainAxisAlignment: MainAxisAlignment.center,
                      children: [
                        Icon(
                          Icons.arrow_back_ios_new_rounded,
                          size: 18,
                          color: c.dockActive,
                        ),
                        const SizedBox(height: 3),
                        Text(
                          '返回',
                          style: TextStyle(
                            fontSize: 11,
                            fontWeight: FontWeight.w600,
                            color: c.dockActive,
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );

    if (foldedEdgeMode) {
      final stripW = availableWidth ?? OasisResponsive.subPageBackRailWidth;
      final pillW = (stripW - 10.0).clamp(52.0, 68.0);
      final bottomPad = math.max(12.0, viewPad.bottom + 6.0);
      final hasActions = railActions != null && railActions!.isNotEmpty;

      return Padding(
        padding: EdgeInsets.only(top: topClearance, bottom: bottomPad),
        child: Align(
          alignment: Alignment.bottomCenter,
          child: RepaintBoundary(
            child: SizedBox(
              width: pillW,
              child: DecoratedBox(
                decoration: BoxDecoration(
                  borderRadius: BorderRadius.circular(pillW / 2),
                  gradient: LinearGradient(
                    begin: Alignment.topCenter,
                    end: Alignment.bottomCenter,
                    colors: c.dockShell,
                  ),
                  border: Border.all(
                    color: c.isDark
                        ? Colors.white.withAlpha(46)
                        : Colors.black.withAlpha(22),
                    width: 0.9,
                  ),
                  boxShadow: [
                    BoxShadow(
                      color: Colors.black.withAlpha(c.isDark ? 120 : 20),
                      blurRadius: 18,
                      offset: const Offset(0, 6),
                      spreadRadius: -4,
                    ),
                  ],
                ),
                child: Padding(
                  padding: const EdgeInsets.symmetric(
                    horizontal: 4,
                    vertical: 8,
                  ),
                  child: Column(
                    mainAxisSize: MainAxisSize.max,
                    children: [
                      if (hasActions) ...[
                        Expanded(
                          child: SingleChildScrollView(
                            physics: const BouncingScrollPhysics(),
                            child: Column(
                              children: [
                                for (final act in railActions!)
                                  Padding(
                                    padding:
                                        const EdgeInsets.symmetric(vertical: 2),
                                    child: act,
                                  ),
                              ],
                            ),
                          ),
                        ),
                        Divider(
                          height: 8,
                          indent: 8,
                          endIndent: 8,
                          color: c.divider,
                        ),
                        const SizedBox(height: 4),
                      ] else
                        const Spacer(),
                      backPill(width: pillW - 10, height: 60),
                    ],
                  ),
                ),
              ),
            ),
          ),
        ),
      );
    }

    return SafeArea(
      right: false,
      child: Padding(
        padding: EdgeInsets.fromLTRB(
          math.max(10, viewPad.left > 0 ? 4 : 10),
          10,
          4,
          10,
        ),
        child: RepaintBoundary(
          child: SizedBox(
            width: OasisResponsive.subPageBackRailWidth,
            child: DecoratedBox(
              decoration: BoxDecoration(
                borderRadius: BorderRadius.circular(24),
                gradient: LinearGradient(
                  begin: Alignment.topCenter,
                  end: Alignment.bottomCenter,
                  colors: c.dockShell,
                ),
                border: Border.all(
                  color: c.isDark
                      ? Colors.white.withAlpha(46)
                      : Colors.black.withAlpha(22),
                  width: 0.9,
                ),
                boxShadow: [
                  BoxShadow(
                    color: Colors.black.withAlpha(c.isDark ? 120 : 20),
                    blurRadius: 20,
                    offset: const Offset(0, 6),
                    spreadRadius: -4,
                  ),
                ],
              ),
              child: Padding(
                padding:
                    const EdgeInsets.symmetric(horizontal: 6, vertical: 12),
                child: Column(
                  children: [
                    OasisBackButton(onBack: onBack),
                    if (railActions != null && railActions!.isNotEmpty) ...[
                      const SizedBox(height: 10),
                      Divider(
                        height: 1,
                        indent: 10,
                        endIndent: 10,
                        color: c.divider,
                      ),
                      const SizedBox(height: 8),
                      for (final act in railActions!)
                        Padding(
                          padding: const EdgeInsets.symmetric(vertical: 2),
                          child: act,
                        ),
                    ],
                    const Spacer(),
                    backPill(width: 56, height: 62),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// Drop-in adaptive scaffold for pushed sub-pages:
/// - Standard portrait phone: crisp Glass [OasisBackButton] in AppBar + swipe-back.
/// - iPhone Duo folded (vertical edge chrome): content clears the status cluster edge,
///   actions + thumb-reachable 「返回」 pill live inside [GlassSubPageBackRail] on that edge.
/// - iPhone Duo unfolded / landscape: vertical leading [GlassSubPageBackRail] + 「返回」 pill.
/// - Keyboard Escape shortcut pops automatically on hardware keyboards / simulators.
class OasisSubPageScaffold extends StatelessWidget {
  final Widget? title;
  final List<Widget>? actions;
  final PreferredSizeWidget? bottom;
  final Widget body;
  final Color? backgroundColor;
  final VoidCallback? onBack;
  final List<Widget>? railActions;

  const OasisSubPageScaffold({
    super.key,
    this.title,
    this.actions,
    this.bottom,
    required this.body,
    this.backgroundColor,
    this.onBack,
    this.railActions,
  });

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final sideEdge = OasisResponsive.systemSideEdge(context);
    final expanded = OasisResponsive.isExpanded(context);
    final canPop = Navigator.of(context).canPop() || onBack != null;
    final handleBack = onBack ?? () => Navigator.of(context).maybePop();
    final useNativeIOS = NativeNavBridge.instance.enabled;

    final Widget content;
    if (useNativeIOS) {
      content = Scaffold(
        backgroundColor: backgroundColor,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          leading: canPop && sideEdge == DuoChromeEdge.none
              ? const SizedBox.shrink()
              : null,
          leadingWidth: canPop && sideEdge == DuoChromeEdge.none ? 52 : null,
          title: title,
          actions: actions,
          bottom: bottom,
        ),
        body: SafeArea(
          top: false,
          bottom: false,
          child: body,
        ),
      );
    } else if (sideEdge != DuoChromeEdge.none) {
      final edgeWidth = OasisResponsive.systemSideEdgeWidth(context);
      final topClearance = OasisResponsive.systemEdgeTopClearance(context);
      final hasRailActions = railActions != null && railActions!.isNotEmpty;
      content = ColoredBox(
        color: backgroundColor ?? c.bg,
        child: Stack(
          children: [
            SafeArea(
              top: false,
              bottom: false,
              child: Scaffold(
                backgroundColor: backgroundColor ?? Colors.transparent,
                appBar: AppBar(
                  automaticallyImplyLeading: false,
                  title: title,
                  actions: hasRailActions ? null : actions,
                  bottom: bottom,
                ),
                body: body,
              ),
            ),
            if (canPop)
              Positioned(
                top: 0,
                bottom: 0,
                right: sideEdge == DuoChromeEdge.right ? 0 : null,
                left: sideEdge == DuoChromeEdge.left ? 0 : null,
                width: edgeWidth,
                child: GlassSubPageBackRail(
                  onBack: handleBack,
                  railActions: railActions,
                  foldedEdgeMode: true,
                  availableWidth: edgeWidth,
                  topClearance: topClearance,
                ),
              ),
          ],
        ),
      );
    } else if (expanded) {
      content = ColoredBox(
        color: backgroundColor ?? c.bg,
        child: Row(
          children: [
            if (canPop)
              GlassSubPageBackRail(
                onBack: handleBack,
                railActions: railActions,
              ),
            Expanded(
              child: Scaffold(
                backgroundColor: backgroundColor ?? Colors.transparent,
                appBar: AppBar(
                  automaticallyImplyLeading: false,
                  title: title,
                  actions: actions,
                  bottom: bottom,
                ),
                body: SafeArea(
                  left: false,
                  top: false,
                  child: body,
                ),
              ),
            ),
          ],
        ),
      );
    } else {
      content = Scaffold(
        backgroundColor: backgroundColor,
        appBar: AppBar(
          automaticallyImplyLeading: false,
          leading: canPop ? OasisBackButton(onBack: handleBack) : null,
          title: title,
          actions: actions,
          bottom: bottom,
        ),
        body: SafeArea(
          top: false,
          bottom: false,
          child: body,
        ),
      );
    }

    if (!canPop) return content;
    return CallbackShortcuts(
      bindings: {
        const SingleActivator(LogicalKeyboardKey.escape): handleBack,
      },
      child: content,
    );
  }
}
