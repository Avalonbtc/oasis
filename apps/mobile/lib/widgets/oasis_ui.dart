import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_svg/flutter_svg.dart';

import '../core/theme.dart';
import '../features/fleet/fleet_model.dart';
import 'oasis_glass_motion.dart';

/// Navigates with silky iOS swipe-back [OasisPageRoute].
Future<T?> pushOasisPage<T>(BuildContext context, Widget page) =>
    Navigator.of(context).push<T>(OasisPageRoute<T>(builder: (_) => page));

/// Crisp Swiss editorial surface card with hairline border and zero nested blur.
class OasisPanel extends StatelessWidget {
  const OasisPanel({
    super.key,
    required this.child,
    this.padding = const EdgeInsets.all(16),
    this.color,
    this.borderColor,
    this.onTap,
    this.radius = 18,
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
    final surface = DecoratedBox(
      decoration: BoxDecoration(
        color: color ?? c.surface,
        borderRadius: BorderRadius.circular(radius),
        border: Border.all(
          color: borderColor ?? c.border,
          width: c.isDark ? 0.75 : 0.65,
        ),
        boxShadow: c.isDark
            ? null
            : const [
                BoxShadow(
                  color: Color(0x06000000),
                  blurRadius: 12,
                  offset: Offset(0, 3),
                ),
              ],
      ),
      child: Material(
        type: MaterialType.transparency,
        borderRadius: BorderRadius.circular(radius),
        clipBehavior: Clip.antiAlias,
        child: Padding(padding: padding, child: child),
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

/// Smooth Swiss editorial line/area chart with optional drag/tap scrub crosshair.
class OasisLineChart extends StatelessWidget {
  const OasisLineChart({
    super.key,
    required this.ys,
    required this.color,
    this.height = 120,
    this.fill = true,
    this.showAverageLine = true,
    this.activeIndex,
    this.onScrubIndexChanged,
  });

  final List<double> ys;
  final Color color;
  final double height;
  final bool fill;
  final bool showAverageLine;
  final int? activeIndex;
  final ValueChanged<int?>? onScrubIndexChanged;

  void _emitScrub(double dx, double width) {
    if (onScrubIndexChanged == null || ys.length < 2 || width <= 0) return;
    final ratio = (dx / width).clamp(0.0, 1.0);
    final idx = (ratio * (ys.length - 1)).round().clamp(0, ys.length - 1);
    onScrubIndexChanged!(idx);
  }

  @override
  Widget build(BuildContext context) {
    final c = context.c;
    final paint = RepaintBoundary(
      child: SizedBox(
        height: height,
        width: double.infinity,
        child: CustomPaint(
          painter: _OasisLinePainter(
            ys: ys,
            color: color,
            surfaceColor: c.surface,
            gridColor: c.border,
            fill: fill,
            showAverageLine: showAverageLine,
            activeIndex: activeIndex,
          ),
        ),
      ),
    );
    if (onScrubIndexChanged == null) return paint;
    return LayoutBuilder(
      builder: (_, constraints) => GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTapDown: (d) => _emitScrub(d.localPosition.dx, constraints.maxWidth),
        onTapUp: (_) => onScrubIndexChanged!(null),
        onHorizontalDragStart: (d) =>
            _emitScrub(d.localPosition.dx, constraints.maxWidth),
        onHorizontalDragUpdate: (d) =>
            _emitScrub(d.localPosition.dx, constraints.maxWidth),
        onHorizontalDragEnd: (_) => onScrubIndexChanged!(null),
        onHorizontalDragCancel: () => onScrubIndexChanged!(null),
        child: paint,
      ),
    );
  }
}

class _OasisLinePainter extends CustomPainter {
  _OasisLinePainter({
    required this.ys,
    required this.color,
    required this.surfaceColor,
    required this.gridColor,
    required this.fill,
    required this.showAverageLine,
    this.activeIndex,
  });

  final List<double> ys;
  final Color color;
  final Color surfaceColor;
  final Color gridColor;
  final bool fill;
  final bool showAverageLine;
  final int? activeIndex;

  @override
  void paint(Canvas canvas, Size size) {
    if (ys.length < 2) return;
    var lo = ys.first, hi = ys.first, sum = 0.0;
    for (final v in ys) {
      if (v < lo) lo = v;
      if (v > hi) hi = v;
      sum += v;
    }
    final avg = sum / ys.length;
    final rawSpan = (hi - lo).abs();
    final span = rawSpan < 1e-6 ? (hi.abs() < 1e-6 ? 1.0 : hi * 0.1) : rawSpan;
    final minVal = lo - span * 0.18;
    final maxVal = hi + span * 0.16;
    final range = (maxVal - minVal).abs() < 1e-9 ? 1.0 : maxVal - minVal;
    const padT = 8.0;
    const padB = 8.0;
    final drawH = size.height - padT - padB;
    final dx = size.width / (ys.length - 1);

    final pts = <Offset>[
      for (var i = 0; i < ys.length; i++)
        Offset(
          i * dx,
          padT + drawH * (1 - (ys[i] - minVal) / range),
        ),
    ];

    if (showAverageLine) {
      final avgY = padT + drawH * (1 - (avg - minVal) / range);
      final dashPaint = Paint()
        ..color = gridColor
        ..strokeWidth = 0.8;
      for (double x = 0; x < size.width; x += 6) {
        final end = (x + 3).clamp(0.0, size.width);
        canvas.drawLine(Offset(x, avgY), Offset(end, avgY), dashPaint);
      }
    }

    final line = Path()..moveTo(pts.first.dx, pts.first.dy);
    for (var i = 0; i < pts.length - 1; i++) {
      final p0 = pts[i];
      final p1 = pts[i + 1];
      final cx = (p0.dx + p1.dx) / 2;
      line.cubicTo(cx, p0.dy, cx, p1.dy, p1.dx, p1.dy);
    }

    if (fill) {
      final area = Path.from(line)
        ..lineTo(size.width, size.height)
        ..lineTo(0, size.height)
        ..close();
      final rect = Rect.fromLTWH(0, 0, size.width, size.height);
      canvas.drawPath(
        area,
        Paint()
          ..shader = LinearGradient(
            begin: Alignment.topCenter,
            end: Alignment.bottomCenter,
            colors: [
              color.withValues(alpha: 0.22),
              color.withValues(alpha: 0.0),
            ],
          ).createShader(rect),
      );
    }

    canvas.drawPath(
      line,
      Paint()
        ..color = color
        ..style = PaintingStyle.stroke
        ..strokeWidth = 2.0
        ..strokeCap = StrokeCap.round
        ..strokeJoin = StrokeJoin.round,
    );

    final idx = (activeIndex != null && activeIndex! >= 0 && activeIndex! < pts.length)
        ? activeIndex!
        : pts.length - 1;
    final p = pts[idx];
    if (activeIndex != null) {
      canvas.drawLine(
        Offset(p.dx, 0),
        Offset(p.dx, size.height),
        Paint()
          ..color = color.withValues(alpha: 0.35)
          ..strokeWidth = 1,
      );
    }
    canvas.drawCircle(p, activeIndex != null ? 5.0 : 3.5, Paint()..color = surfaceColor);
    canvas.drawCircle(p, activeIndex != null ? 3.5 : 2.5, Paint()..color = color);
  }

  @override
  bool shouldRepaint(_OasisLinePainter old) =>
      !identical(old.ys, ys) ||
      old.color != color ||
      old.gridColor != gridColor ||
      old.surfaceColor != surfaceColor ||
      old.activeIndex != activeIndex ||
      old.showAverageLine != showAverageLine;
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

const Map<String, String> kBundledCoinAssets = {
  'ADA': 'assets/coins/ada.svg',
  'ALEO': 'assets/coins/aleo.png',
  'ALPH': 'assets/coins/alph.png',
  'AVAX': 'assets/coins/avax.svg',
  'BCH': 'assets/coins/bch.svg',
  'BNB': 'assets/coins/bnb.svg',
  'BNT': 'assets/coins/bnt.png',
  'BTC': 'assets/coins/btc.svg',
  'CFX': 'assets/coins/cfx.png',
  'DASH': 'assets/coins/dash.svg',
  'DNX': 'assets/coins/dnx.png',
  'DOGE': 'assets/coins/doge.svg',
  'DOT': 'assets/coins/dot.svg',
  'ERG': 'assets/coins/erg.png',
  'ETC': 'assets/coins/etc.svg',
  'ETH': 'assets/coins/eth.svg',
  'ETHW': 'assets/coins/eth.svg',
  'FLUX': 'assets/coins/flux.png',
  'KAS': 'assets/coins/kas.png',
  'LTC': 'assets/coins/ltc.svg',
  'MATIC': 'assets/coins/matic.svg',
  'QUBIC': 'assets/coins/qubic.png',
  'RVN': 'assets/coins/rvn.svg',
  'SAL': 'assets/coins/sal.png',
  'SOL': 'assets/coins/sol.svg',
  'TRX': 'assets/coins/trx.svg',
  'USDC': 'assets/coins/usdc.svg',
  'USDT': 'assets/coins/usdt.svg',
  'XEL': 'assets/coins/xel.png',
  'XMR': 'assets/coins/xmr.svg',
  'XRP': 'assets/coins/xrp.svg',
  'ZEC': 'assets/coins/zec.svg',
  'ZEPH': 'assets/coins/zeph.png',
};

const Map<String, Color> _kCoinBrandColors = {
  'XMR': Color(0xFFFF6600),
  'QUBIC': Color(0xFF0891B2),
  'BNT': Color(0xFF65A30D),
  'BTC': Color(0xFFF7931A),
  'ETH': Color(0xFF627EEA),
  'ETHW': Color(0xFF627EEA),
  'ETC': Color(0xFF3AB83A),
  'KAS': Color(0xFF70C7BA),
  'ZEPH': Color(0xFF2563EB),
  'RVN': Color(0xFF384182),
  'ERG': Color(0xFFFF5E18),
  'FLUX': Color(0xFF2B61D1),
  'ALPH': Color(0xFFFF5B5B),
  'DNX': Color(0xFF0EA5E9),
  'ALEO': Color(0xFF111827),
  'ZEC': Color(0xFFF4B728),
  'LTC': Color(0xFF345D9D),
  'DOGE': Color(0xFFC2A633),
  'USDT': Color(0xFF26A17B),
  'USDC': Color(0xFF2775CA),
};

const List<Color> _kCoinFallbackPalette = [
  Color(0xFF2563EB),
  Color(0xFF0891B2),
  Color(0xFF059669),
  Color(0xFFD97706),
  Color(0xFFDC2626),
  Color(0xFF7C3AED),
  Color(0xFFDB2777),
  Color(0xFF4F46E5),
];

String _normalizeCoinSymbol(String symbol) =>
    symbol.trim().toUpperCase().replaceAll(RegExp(r'[^A-Z0-9]'), '');

/// Returns the bundled Flutter asset path for a known coin symbol, or `null`.
String? coinIconAssetPath(String symbol) {
  final sym = _normalizeCoinSymbol(symbol);
  if (sym.isEmpty) return null;
  return kBundledCoinAssets[sym];
}

Color _coinBrandColor(String symbol) {
  final sym = _normalizeCoinSymbol(symbol);
  if (sym.isEmpty) return const Color(0xFF475569);
  final known = _kCoinBrandColors[sym];
  if (known != null) return known;
  var hash = 0;
  for (var i = 0; i < sym.length; i++) {
    hash = ((hash * 31) + sym.codeUnitAt(i)) & 0xFFFFFFFF;
  }
  return _kCoinFallbackPalette[hash % _kCoinFallbackPalette.length];
}

/// Renders authentic self-hosted token logos bundled in `assets/coins/`,
/// falling back to a crisp deterministic monogram circle for custom symbols.
class OasisCoinIcon extends StatelessWidget {
  const OasisCoinIcon({
    super.key,
    required this.symbol,
    this.size = 16,
  });

  final String symbol;
  final double size;

  @override
  Widget build(BuildContext context) {
    final sym = _normalizeCoinSymbol(symbol);
    final asset = coinIconAssetPath(sym);
    if (asset != null) {
      if (asset.endsWith('.svg')) {
        return SizedBox.square(
          dimension: size,
          child: ClipOval(
            child: SvgPicture.asset(
              asset,
              width: size,
              height: size,
              fit: BoxFit.contain,
            ),
          ),
        );
      }
      return SizedBox.square(
        dimension: size,
        child: ClipOval(
          child: Image.asset(
            asset,
            width: size,
            height: size,
            fit: BoxFit.cover,
            errorBuilder: (_, __, ___) => _buildFallback(sym),
          ),
        ),
      );
    }
    return _buildFallback(sym);
  }

  Widget _buildFallback(String sym) {
    final label = sym.isEmpty
        ? '?'
        : (sym.length <= 3 ? sym : sym.substring(0, 3));
    return Container(
      width: size,
      height: size,
      alignment: Alignment.center,
      decoration: BoxDecoration(
        color: _coinBrandColor(sym),
        shape: BoxShape.circle,
      ),
      child: FittedBox(
        fit: BoxFit.scaleDown,
        child: Padding(
          padding: EdgeInsets.all(size * 0.14),
          child: Text(
            label,
            style: TextStyle(
              color: Colors.white,
              fontWeight: FontWeight.w700,
              fontSize: size * 0.42,
              height: 1.0,
            ),
          ),
        ),
      ),
    );
  }
}
