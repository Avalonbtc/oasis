import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_svg/flutter_svg.dart';

import '../core/theme.dart';
import '../features/fleet/fleet_model.dart';
import 'oasis_glass_motion.dart';

/// Navigates with silky iOS swipe-back [OasisPageRoute].
Future<T?> pushOasisPage<T>(BuildContext context, Widget page) =>
    Navigator.of(context).push<T>(OasisPageRoute<T>(builder: (_) => page));

/// Zero-BackdropFilter optical Liquid Glass card (locked 120fps inside scrolling lists).
/// Stateless by default (zero State/ValueNotifier allocation on static KPI/GPU/hardware cards).
class OasisPanel extends StatelessWidget {
  const OasisPanel({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(14),
    this.color,
    this.borderColor,
    this.onTap,
    this.radius = 16,
  });

  final Widget child;
  final EdgeInsetsGeometry padding;
  final Color? color;
  final Color? borderColor;
  final VoidCallback? onTap;
  final double radius;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final hasCustomColor = color != null;
    final surface = DecoratedBox(
      decoration: BoxDecoration(
        color: hasCustomColor ? color : null,
        gradient: hasCustomColor
            ? null
            : LinearGradient(
                begin: Alignment.topCenter,
                end: Alignment.bottomCenter,
                colors: c.glassFill,
              ),
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(
          color: borderColor ?? c.glassBorder,
          width: 0.85,
        ),
        boxShadow: c.isDark
            ? null
            : const [
                BoxShadow(
                  color: Color(0x0A000000),
                  blurRadius: 10,
                  offset: Offset(0, 2),
                ),
              ],
      ),
      child: Stack(
        fit: StackFit.passthrough,
        children: [
          if (c.isDark && !hasCustomColor)
            Positioned(
              top: 0,
              left: 16,
              right: 16,
              height: 1.0,
              child: IgnorePointer(
                child: DecoratedBox(
                  decoration: BoxDecoration(
                    gradient: LinearGradient(
                      colors: [
                        Colors.white.withAlpha(0),
                        c.glassTopSheen,
                        Colors.white.withAlpha(0),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          if (onTap == null)
            Padding(padding: padding, child: child)
          else
            Material(
              type: MaterialType.transparency,
              borderRadius: BorderRadius.circular(radius),
              clipBehavior: Clip.antiAlias,
              child: Padding(padding: padding, child: child),
            ),
        ],
      ),
    );

    if (onTap == null) return surface;
    return _PressableScale(
      radius: radius,
      onTap: onTap!,
      child: surface,
    );
  }
}

class _PressableScale extends StatefulWidget {
  const _PressableScale({
    required this.radius,
    required this.onTap,
    required this.child,
  });

  final double radius;
  final VoidCallback onTap;
  final Widget child;

  @override
  State<_PressableScale> createState() => _PressableScaleState();
}

class _PressableScaleState extends State<_PressableScale> {
  final ValueNotifier<bool> _down = ValueNotifier<bool>(false);

  @override
  void dispose() {
    _down.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final tap = Material(
      type: MaterialType.transparency,
      borderRadius: BorderRadius.circular(widget.radius),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: () {
          HapticFeedback.selectionClick();
          widget.onTap();
        },
        onTapDown: (_) => _down.value = true,
        onTapUp: (_) => _down.value = false,
        onTapCancel: () => _down.value = false,
        child: widget.child,
      ),
    );

    if (OasisMotion.reduceMotion(context)) return tap;

    return ValueListenableBuilder<bool>(
      valueListenable: _down,
      child: tap,
      builder: (_, pressed, child) => AnimatedScale(
        scale: pressed ? 0.978 : 1.0,
        duration: const Duration(milliseconds: 95),
        curve: Curves.easeOutCubic,
        child: child,
      ),
    );
  }
}

class StatusDot extends StatelessWidget {
  const StatusDot(this.color, {super.key, this.size = 8});
  final Color color;
  final double size;

  @override
  Widget build(BuildContext context) => SizedBox.square(
        dimension: size,
        child: DecoratedBox(
          decoration: BoxDecoration(color: color, shape: BoxShape.circle),
        ),
      );
}

class StatusTag extends StatelessWidget {
  const StatusTag(
    this.text, {
    super.key,
    required this.fg,
    required this.bg,
  });

  final String text;
  final Color fg;
  final Color bg;

  @override
  Widget build(BuildContext context) => DecoratedBox(
        decoration: BoxDecoration(
          color: bg,
          borderRadius: BorderRadius.circular(6),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 2),
          child: Text(
            text,
            style: TextStyle(
              color: fg,
              fontSize: 11,
              fontWeight: FontWeight.w700,
            ),
          ),
        ),
      );
}

class SectionLabel extends StatelessWidget {
  const SectionLabel(this.text, {super.key, this.trailing});
  final String text;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(4, 10, 0, 4),
        child: Row(
          children: [
            Expanded(
              child: Text(
                text,
                style: TextStyle(fontSize: 12, color: context.c.muted),
              ),
            ),
            if (trailing != null) trailing!,
          ],
        ),
      );
}

class KeyValueRow extends StatelessWidget {
  const KeyValueRow(
    this.label,
    this.value, {
    super.key,
    this.valueStyle,
    this.onTap,
    this.trailing,
  });

  final String label;
  final String value;
  final TextStyle? valueStyle;
  final VoidCallback? onTap;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final row = Padding(
      padding: const EdgeInsets.symmetric(vertical: 6),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SizedBox(
            width: 92,
            child: Text(
              label,
              style: TextStyle(color: c.muted, fontSize: 13),
            ),
          ),
          Expanded(
            child: Text(
              value,
              textAlign: TextAlign.right,
              style: valueStyle ?? TextStyle(fontSize: 13, color: c.text),
            ),
          ),
          if (trailing != null) ...[
            const SizedBox(width: 6),
            trailing!,
          ],
        ],
      ),
    );
    if (onTap == null) return row;
    return InkWell(
      borderRadius: BorderRadius.circular(8),
      onTap: onTap,
      child: row,
    );
  }
}

class NoticeBox extends StatelessWidget {
  const NoticeBox(
    this.text, {
    super.key,
    this.fg,
    this.bg,
    this.border,
    this.icon = Icons.warning_amber_rounded,
  });

  final String text;
  final Color? fg;
  final Color? bg;
  final Color? border;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final effFg = fg ?? c.amberText;
    final effBg = bg ?? (c.isDark ? const Color(0xFF211A12) : c.amberBg);
    final effBorder = border ?? (c.isDark ? const Color(0xFF5A4220) : c.amber);
    return OasisPanel(
      color: effBg,
      borderColor: effBorder,
      padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Icon(icon, color: effFg, size: 18),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text,
              style: TextStyle(color: effFg, fontSize: 13, height: 1.45),
            ),
          ),
        ],
      ),
    );
  }
}

class EmptyHint extends StatelessWidget {
  const EmptyHint(
    this.text, {
    super.key,
    this.icon = Icons.inbox_outlined,
  });

  final String text;
  final IconData icon;

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(32),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(icon, color: c.faint, size: 40),
            const SizedBox(height: 12),
            Text(
              text,
              textAlign: TextAlign.center,
              style: TextStyle(color: c.muted, height: 1.5),
            ),
          ],
        ),
      ),
    );
  }
}

class OasisBrandMark extends StatelessWidget {
  final double size;
  const OasisBrandMark({super.key, this.size = 36});

  @override
  Widget build(BuildContext context) {
    final asset = context.isDark
        ? 'assets/brand/oasis-mark-dark.svg'
        : 'assets/brand/oasis-mark-light.svg';
    return SizedBox.square(
      dimension: size,
      child: SvgPicture.asset(
        asset,
        fit: BoxFit.contain,
        placeholderBuilder: (_) => Container(
          decoration: BoxDecoration(
            color: context.c.accent,
            borderRadius: BorderRadius.circular(size * 0.25),
          ),
        ),
      ),
    );
  }
}

/// Flat canvas area line chart with 4 gridlines.
class OasisLineChart extends StatelessWidget {
  const OasisLineChart({
    super.key,
    required this.ys,
    required this.color,
    this.height = 104,
    this.fill = true,
  });

  final List<double> ys;
  final Color color;
  final double height;
  final bool fill;

  @override
  Widget build(BuildContext context) => RepaintBoundary(
        child: SizedBox(
          height: height,
          width: double.infinity,
          child: CustomPaint(
            painter: _OasisLinePainter(
              ys: ys,
              color: color,
              gridColor: context.c.divider,
              fill: fill,
            ),
          ),
        ),
      );
}

class _OasisLinePainter extends CustomPainter {
  _OasisLinePainter({
    required this.ys,
    required this.color,
    required this.gridColor,
    required this.fill,
  });

  final List<double> ys;
  final Color color;
  final Color gridColor;
  final bool fill;

  @override
  void paint(Canvas canvas, Size size) {
    final grid = Paint()
      ..color = gridColor
      ..strokeWidth = 1;
    for (var k = 1; k < 4; k++) {
      final y = size.height * k / 4;
      canvas.drawLine(Offset(0, y), Offset(size.width, y), grid);
    }
    if (ys.length < 2) return;
    var lo = ys.first, hi = ys.first;
    for (final v in ys) {
      if (v < lo) lo = v;
      if (v > hi) hi = v;
    }
    final span = (hi - lo).abs() < 1e-9 ? 1.0 : hi - lo;
    const top = 6.0;
    final h = size.height - 12;
    final dx = size.width / (ys.length - 1);
    final line = Path();
    for (var i = 0; i < ys.length; i++) {
      final x = i * dx;
      final y = top + h * (1 - (ys[i] - lo) / span);
      if (i == 0) {
        line.moveTo(x, y);
      } else {
        line.lineTo(x, y);
      }
    }
    if (fill) {
      final area = Path.from(line)
        ..lineTo(size.width, size.height)
        ..lineTo(0, size.height)
        ..close();
      canvas.drawPath(area, Paint()..color = color.withValues(alpha: 0.14));
    }
    canvas.drawPath(
      line,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2
        ..strokeJoin = StrokeJoin.round,
    );
  }

  @override
  bool shouldRepaint(_OasisLinePainter old) =>
      !identical(old.ys, ys) || old.color != color || old.gridColor != gridColor;
}

({Color dot, String label, Color fg, Color bg}) machineLook(
  OasisColors c,
  DerivedMachine r,
) {
  if (!r.online) {
    return r.raw.offlineReason != 'never_connected'
        ? (dot: c.bad, label: '离线', fg: c.badText, bg: c.badBg)
        : (dot: c.faint, label: '未连接', fg: c.text2, bg: c.greyBg);
  }
  if (r.issues.any((e) => e.contains('矿池未连接'))) {
    return (dot: c.amber, label: '矿池离线', fg: c.amberText, bg: c.amberBg);
  }
  if (r.hasIssue) {
    return (dot: c.amber, label: '有问题', fg: c.amberText, bg: c.amberBg);
  }
  return (dot: c.ok, label: '在线', fg: c.okText, bg: c.okBg);
}

Future<bool> showOasisConfirm(
  BuildContext context,
  String title,
  String body, {
  String action = '确定',
  bool danger = false,
}) async {
  final c = context.c;
  final ok = await showDialog<bool>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(title),
      content: Text(body, style: const TextStyle(height: 1.5)),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(ctx, false),
          child: Text('取消', style: TextStyle(color: c.text2)),
        ),
        FilledButton(
          style: danger
              ? FilledButton.styleFrom(
                  backgroundColor: c.bad,
                  foregroundColor: Colors.white,
                )
              : null,
          onPressed: () => Navigator.pop(ctx, true),
          child: Text(action),
        ),
      ],
    ),
  );
  return ok == true;
}

void showOasisSnack(
  BuildContext context,
  String text, {
  String? action,
  VoidCallback? onAction,
  bool isError = false,
}) {
  final c = context.c;
  final m = ScaffoldMessenger.maybeOf(context);
  if (m == null) return;
  m.hideCurrentSnackBar();
  m.showSnackBar(
    SnackBar(
      backgroundColor: isError ? c.badBg : c.surface2,
      content: Text(
        text,
        style: TextStyle(color: isError ? c.badText : c.text),
      ),
      duration: Duration(seconds: isError ? 5 : 3),
      action: action == null
          ? null
          : SnackBarAction(
              label: action,
              onPressed: onAction ?? () {},
            ),
    ),
  );
}

String formatAgo(String iso, {DateTime? now}) {
  final dt = DateTime.tryParse(iso)?.toUtc();
  if (dt == null) return iso.isEmpty ? '—' : iso;
  final diff = (now ?? DateTime.now().toUtc()).difference(dt);
  if (diff.isNegative || diff.inSeconds < 10) return '刚刚';
  if (diff.inSeconds < 60) return '${diff.inSeconds} 秒前';
  if (diff.inMinutes < 60) return '${diff.inMinutes} 分钟前';
  if (diff.inHours < 24) return '${diff.inHours} 小时前';
  if (diff.inDays < 30) return '${diff.inDays} 天前';
  return '${dt.toLocal().year}-${dt.toLocal().month.toString().padLeft(2, '0')}-${dt.toLocal().day.toString().padLeft(2, '0')}';
}

String formatClock(String iso) {
  final dt = DateTime.tryParse(iso)?.toLocal();
  if (dt == null) return '—';
  final h = dt.hour.toString().padLeft(2, '0');
  final m = dt.minute.toString().padLeft(2, '0');
  return '$h:$m';
}

String formatDayLabel(String iso) {
  final dt = DateTime.tryParse(iso)?.toLocal();
  if (dt == null) return '历史';
  final now = DateTime.now();
  final today = DateTime(now.year, now.month, now.day);
  final target = DateTime(dt.year, dt.month, dt.day);
  final days = today.difference(target).inDays;
  if (days == 0) return '今天';
  if (days == 1) return '昨天';
  return '${dt.year}-${dt.month.toString().padLeft(2, '0')}-${dt.day.toString().padLeft(2, '0')}';
}
