import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';

/// V1 flat charcoal palette enriched with 120fps Liquid Glass optical tokens
/// and Oasis brand Emerald (#10B981).
class OasisColors extends ThemeExtension<OasisColors> {
  final Brightness brightness;
  final Color bg;
  final Color bar;
  final Color surface;
  final Color surface2;
  final Color field;
  final Color border;
  final Color divider;
  final Color text;
  final Color text2;
  final Color muted;
  final Color faint;
  final Color accent;
  final Color onAccent;
  final Color rate;
  final Color ok;
  final Color okText;
  final Color okBg;
  final Color bad;
  final Color badText;
  final Color badBg;
  final Color amber;
  final Color amberText;
  final Color amberBg;
  final Color blue;
  final Color blueText;
  final Color blueBg;
  final Color greyBg;
  final Color chartTemp;
  final List<Color> glassFill;
  final Color glassBorder;
  final Color glassTopSheen;
  final List<Color> dockShell;
  final List<Color> dockLens;
  final Color dockLensBorder;
  final Color dockActive;
  final Color dockInactive;

  const OasisColors({
    required this.brightness,
    required this.bg,
    required this.bar,
    required this.surface,
    required this.surface2,
    required this.field,
    required this.border,
    required this.divider,
    required this.text,
    required this.text2,
    required this.muted,
    required this.faint,
    required this.accent,
    required this.onAccent,
    required this.rate,
    required this.ok,
    required this.okText,
    required this.okBg,
    required this.bad,
    required this.badText,
    required this.badBg,
    required this.amber,
    required this.amberText,
    required this.amberBg,
    required this.blue,
    required this.blueText,
    required this.blueBg,
    required this.greyBg,
    required this.chartTemp,
    required this.glassFill,
    required this.glassBorder,
    required this.glassTopSheen,
    required this.dockShell,
    required this.dockLens,
    required this.dockLensBorder,
    required this.dockActive,
    required this.dockInactive,
  });

  bool get isDark => brightness == Brightness.dark;

  Color get red => bad;
  Color get green => ok;
  Color get borderSubtle => divider;

  static const OasisColors dark = OasisColors(
    brightness: Brightness.dark,
    bg: Color(0xFF0E0F11),
    bar: Color(0xFF0E0F11),
    surface: Color(0xFF16171A),
    surface2: Color(0xFF1E2024),
    field: Color(0xFF1A1C20),
    border: Color(0xFF26282E),
    divider: Color(0xFF202227),
    text: Color(0xFFF2F3F5),
    text2: Color(0xFFC4C7CE),
    muted: Color(0xFF848994),
    faint: Color(0xFF555963),
    accent: Color(0xFF10B981),
    onAccent: Color(0xFF041A12),
    rate: Color(0xFF34D399),
    ok: Color(0xFF10B981),
    okText: Color(0xFF34D399),
    okBg: Color(0xFF102A20),
    bad: Color(0xFFEF4444),
    badText: Color(0xFFF87171),
    badBg: Color(0xFF311619),
    amber: Color(0xFFF59E0B),
    amberText: Color(0xFFFBBF24),
    amberBg: Color(0xFF2F2312),
    blue: Color(0xFF60A5FA),
    blueText: Color(0xFF93C5FD),
    blueBg: Color(0xFF162235),
    greyBg: Color(0xFF23262C),
    chartTemp: Color(0xFFF59E0B),
    glassFill: [Color(0xFF16171A), Color(0xFF16171A)],
    glassBorder: Color(0xFF26282E),
    glassTopSheen: Color(0x00000000),
    dockShell: [Color(0xCC1E2025), Color(0xD816171A)],
    dockLens: [Color(0x3D10B981), Color(0x1F10B981)],
    dockLensBorder: Color(0x6634D399),
    dockActive: Color(0xFF34D399),
    dockInactive: Color(0xD9D4D8DF),
  );

  static const OasisColors light = OasisColors(
    brightness: Brightness.light,
    bg: Color(0xFFF7F6F2),
    bar: Color(0xFFF7F6F2),
    surface: Color(0xFFFFFFFF),
    surface2: Color(0xFFEFEEE9),
    field: Color(0xFFEFEEE9),
    border: Color(0xFFE5E3DC),
    divider: Color(0xFFECEAE3),
    text: Color(0xFF111111),
    text2: Color(0xFF444446),
    muted: Color(0xFF76767A),
    faint: Color(0xFFA3A3A7),
    accent: Color(0xFF059669),
    onAccent: Color(0xFFFFFFFF),
    rate: Color(0xFF047857),
    ok: Color(0xFF059669),
    okText: Color(0xFF047857),
    okBg: Color(0xFFE6F6EF),
    bad: Color(0xFFDC2626),
    badText: Color(0xFFB91C1C),
    badBg: Color(0xFFFDECEC),
    amber: Color(0xFFD97706),
    amberText: Color(0xFFA15600),
    amberBg: Color(0xFFFEF3C7),
    blue: Color(0xFF2563EB),
    blueText: Color(0xFF1D4ED8),
    blueBg: Color(0xFFEBF2FE),
    greyBg: Color(0xFFECEAE3),
    chartTemp: Color(0xFFEA580C),
    glassFill: [Color(0xFFFFFFFF), Color(0xFFFFFFFF)],
    glassBorder: Color(0xFFE5E3DC),
    glassTopSheen: Color(0x00000000),
    dockShell: [Color(0xD9FFFFFF), Color(0xE6F7F6F2)],
    dockLens: [Color(0x28059669), Color(0x14059669)],
    dockLensBorder: Color(0x52059669),
    dockActive: Color(0xFF059669),
    dockInactive: Color(0xCC444446),
  );

  @override
  OasisColors copyWith({
    Brightness? brightness,
    Color? bg,
    Color? bar,
    Color? surface,
    Color? surface2,
    Color? field,
    Color? border,
    Color? divider,
    Color? text,
    Color? text2,
    Color? muted,
    Color? faint,
    Color? accent,
    Color? onAccent,
    Color? rate,
    Color? ok,
    Color? okText,
    Color? okBg,
    Color? bad,
    Color? badText,
    Color? badBg,
    Color? amber,
    Color? amberText,
    Color? amberBg,
    Color? blue,
    Color? blueText,
    Color? blueBg,
    Color? greyBg,
    Color? chartTemp,
    List<Color>? glassFill,
    Color? glassBorder,
    Color? glassTopSheen,
    List<Color>? dockShell,
    List<Color>? dockLens,
    Color? dockLensBorder,
    Color? dockActive,
    Color? dockInactive,
  }) =>
      OasisColors(
        brightness: brightness ?? this.brightness,
        bg: bg ?? this.bg,
        bar: bar ?? this.bar,
        surface: surface ?? this.surface,
        surface2: surface2 ?? this.surface2,
        field: field ?? this.field,
        border: border ?? this.border,
        divider: divider ?? this.divider,
        text: text ?? this.text,
        text2: text2 ?? this.text2,
        muted: muted ?? this.muted,
        faint: faint ?? this.faint,
        accent: accent ?? this.accent,
        onAccent: onAccent ?? this.onAccent,
        rate: rate ?? this.rate,
        ok: ok ?? this.ok,
        okText: okText ?? this.okText,
        okBg: okBg ?? this.okBg,
        bad: bad ?? this.bad,
        badText: badText ?? this.badText,
        badBg: badBg ?? this.badBg,
        amber: amber ?? this.amber,
        amberText: amberText ?? this.amberText,
        amberBg: amberBg ?? this.amberBg,
        blue: blue ?? this.blue,
        blueText: blueText ?? this.blueText,
        blueBg: blueBg ?? this.blueBg,
        greyBg: greyBg ?? this.greyBg,
        chartTemp: chartTemp ?? this.chartTemp,
        glassFill: glassFill ?? this.glassFill,
        glassBorder: glassBorder ?? this.glassBorder,
        glassTopSheen: glassTopSheen ?? this.glassTopSheen,
        dockShell: dockShell ?? this.dockShell,
        dockLens: dockLens ?? this.dockLens,
        dockLensBorder: dockLensBorder ?? this.dockLensBorder,
        dockActive: dockActive ?? this.dockActive,
        dockInactive: dockInactive ?? this.dockInactive,
      );

  @override
  OasisColors lerp(ThemeExtension<OasisColors>? other, double t) {
    if (other is! OasisColors) return this;
    return OasisColors(
      brightness: t < 0.5 ? brightness : other.brightness,
      bg: Color.lerp(bg, other.bg, t)!,
      bar: Color.lerp(bar, other.bar, t)!,
      surface: Color.lerp(surface, other.surface, t)!,
      surface2: Color.lerp(surface2, other.surface2, t)!,
      field: Color.lerp(field, other.field, t)!,
      border: Color.lerp(border, other.border, t)!,
      divider: Color.lerp(divider, other.divider, t)!,
      text: Color.lerp(text, other.text, t)!,
      text2: Color.lerp(text2, other.text2, t)!,
      muted: Color.lerp(muted, other.muted, t)!,
      faint: Color.lerp(faint, other.faint, t)!,
      accent: Color.lerp(accent, other.accent, t)!,
      onAccent: Color.lerp(onAccent, other.onAccent, t)!,
      rate: Color.lerp(rate, other.rate, t)!,
      ok: Color.lerp(ok, other.ok, t)!,
      okText: Color.lerp(okText, other.okText, t)!,
      okBg: Color.lerp(okBg, other.okBg, t)!,
      bad: Color.lerp(bad, other.bad, t)!,
      badText: Color.lerp(badText, other.badText, t)!,
      badBg: Color.lerp(badBg, other.badBg, t)!,
      amber: Color.lerp(amber, other.amber, t)!,
      amberText: Color.lerp(amberText, other.amberText, t)!,
      amberBg: Color.lerp(amberBg, other.amberBg, t)!,
      blue: Color.lerp(blue, other.blue, t)!,
      blueText: Color.lerp(blueText, other.blueText, t)!,
      blueBg: Color.lerp(blueBg, other.blueBg, t)!,
      greyBg: Color.lerp(greyBg, other.greyBg, t)!,
      chartTemp: Color.lerp(chartTemp, other.chartTemp, t)!,
      glassFill: [
        Color.lerp(glassFill[0], other.glassFill[0], t)!,
        Color.lerp(glassFill[1], other.glassFill[1], t)!,
      ],
      glassBorder: Color.lerp(glassBorder, other.glassBorder, t)!,
      glassTopSheen: Color.lerp(glassTopSheen, other.glassTopSheen, t)!,
      dockShell: [
        Color.lerp(dockShell[0], other.dockShell[0], t)!,
        Color.lerp(dockShell[1], other.dockShell[1], t)!,
      ],
      dockLens: [
        Color.lerp(dockLens[0], other.dockLens[0], t)!,
        Color.lerp(dockLens[1], other.dockLens[1], t)!,
      ],
      dockLensBorder: Color.lerp(dockLensBorder, other.dockLensBorder, t)!,
      dockActive: Color.lerp(dockActive, other.dockActive, t)!,
      dockInactive: Color.lerp(dockInactive, other.dockInactive, t)!,
    );
  }
}

extension OasisThemeContext on BuildContext {
  OasisColors get c =>
      Theme.of(this).extension<OasisColors>() ?? OasisColors.dark;
  bool get isDark => Theme.of(this).brightness == Brightness.dark;
}

class OasisTheme {
  OasisTheme._();

  static const Color bg = Color(0xFF0E0F11);
  static const Color bar = Color(0xFF0E0F11);
  static const Color surface = Color(0xFF16171A);
  static const Color surface2 = Color(0xFF1E2024);
  static const Color accent = Color(0xFF10B981);

  static const ScrollPhysics scrollPhysics =
      AlwaysScrollableScrollPhysics(parent: BouncingScrollPhysics());

  static const List<FontFeature> tabular = <FontFeature>[
    FontFeature.tabularFigures(),
  ];

  static const TextStyle tabularStyle = TextStyle(
    fontFeatures: tabular,
  );

  static const TextStyle monoStyle = TextStyle(
    fontFamily: 'monospace',
    fontFeatures: tabular,
  );

  static ThemeData dark() => _build(OasisColors.dark);
  static ThemeData light() => _build(OasisColors.light);

  static ThemeData _build(OasisColors c) {
    final scheme = ColorScheme(
      brightness: c.brightness,
      primary: c.accent,
      onPrimary: c.onAccent,
      secondary: c.accent,
      onSecondary: c.onAccent,
      error: c.bad,
      onError: Colors.white,
      surface: c.bg,
      onSurface: c.text,
      surfaceContainerHighest: c.surface2,
      surfaceContainerHigh: c.surface,
      surfaceContainer: c.surface,
      outline: c.border,
      outlineVariant: c.divider,
    );

    final base = ThemeData(
      useMaterial3: true,
      brightness: c.brightness,
      colorScheme: scheme,
      scaffoldBackgroundColor: c.bg,
      splashFactory: InkRipple.splashFactory,
      pageTransitionsTheme: const PageTransitionsTheme(
        builders: {
          TargetPlatform.android: CupertinoPageTransitionsBuilder(),
          TargetPlatform.iOS: CupertinoPageTransitionsBuilder(),
        },
      ),
      extensions: [c],
    );

    final inputBorderColor = c.isDark ? const Color(0xFF2F363E) : c.border;

    return base.copyWith(
      textTheme: base.textTheme.apply(bodyColor: c.text, displayColor: c.text),
      appBarTheme: AppBarTheme(
        backgroundColor: c.bg,
        foregroundColor: c.text,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
        scrolledUnderElevation: 0,
        centerTitle: false,
        titleTextStyle: TextStyle(
          fontSize: 18,
          fontWeight: FontWeight.w600,
          color: c.text,
        ),
      ),
      tabBarTheme: TabBarThemeData(
        labelColor: c.text,
        unselectedLabelColor: c.muted,
        indicatorColor: c.text,
        indicatorSize: TabBarIndicatorSize.label,
        dividerColor: c.divider,
        tabAlignment: TabAlignment.start,
        labelStyle: const TextStyle(fontSize: 14, fontWeight: FontWeight.w600),
        unselectedLabelStyle: const TextStyle(fontSize: 14, fontWeight: FontWeight.w400),
      ),
      dividerTheme: DividerThemeData(color: c.divider, space: 1, thickness: 0.6),
      inputDecorationTheme: InputDecorationTheme(
        filled: true,
        fillColor: c.field,
        isDense: true,
        contentPadding: const EdgeInsets.symmetric(horizontal: 12, vertical: 13),
        labelStyle: TextStyle(color: c.muted),
        hintStyle: TextStyle(color: c.faint),
        helperStyle: TextStyle(color: c.muted, fontSize: 12),
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: inputBorderColor),
        ),
        enabledBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: inputBorderColor),
        ),
        focusedBorder: OutlineInputBorder(
          borderRadius: BorderRadius.circular(12),
          borderSide: BorderSide(color: c.accent),
        ),
      ),
      filledButtonTheme: FilledButtonThemeData(
        style: FilledButton.styleFrom(
          backgroundColor: c.accent,
          foregroundColor: c.onAccent,
          minimumSize: const Size(64, 46),
          textStyle: const TextStyle(fontSize: 15, fontWeight: FontWeight.w700),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        ),
      ),
      outlinedButtonTheme: OutlinedButtonThemeData(
        style: OutlinedButton.styleFrom(
          foregroundColor: c.text,
          backgroundColor: c.surface2,
          minimumSize: const Size(64, 44),
          side: BorderSide(color: inputBorderColor),
          textStyle: const TextStyle(fontSize: 14, fontWeight: FontWeight.w500),
          shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(12)),
        ),
      ),
      textButtonTheme: TextButtonThemeData(
        style: TextButton.styleFrom(
          foregroundColor: c.accent,
          minimumSize: const Size(44, 44),
        ),
      ),
      chipTheme: ChipThemeData(
        backgroundColor: c.isDark ? const Color(0xFF1A2027) : Colors.transparent,
        selectedColor: c.accent,
        side: BorderSide(color: inputBorderColor),
        labelStyle: TextStyle(fontSize: 13, color: c.text2),
        secondaryLabelStyle: TextStyle(
          fontSize: 13,
          color: c.onAccent,
          fontWeight: FontWeight.w600,
        ),
        showCheckmark: false,
        shape: const StadiumBorder(),
      ),
      bottomSheetTheme: BottomSheetThemeData(
        backgroundColor: Colors.transparent,
        surfaceTintColor: Colors.transparent,
        elevation: 0,
      ),
      dialogTheme: DialogThemeData(
        backgroundColor: c.surface,
        surfaceTintColor: Colors.transparent,
        shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(20),
          side: BorderSide(color: c.glassBorder),
        ),
      ),
      snackBarTheme: SnackBarThemeData(
        behavior: SnackBarBehavior.floating,
        backgroundColor: c.surface2,
        contentTextStyle: TextStyle(color: c.text),
        actionTextColor: c.accent,
      ),
      switchTheme: SwitchThemeData(
        thumbColor: WidgetStateProperty.resolveWith(
          (s) => s.contains(WidgetState.selected) ? c.onAccent : c.text2,
        ),
        trackColor: WidgetStateProperty.resolveWith(
          (s) => s.contains(WidgetState.selected)
              ? c.accent
              : (c.isDark ? const Color(0xFF3A424A) : c.border),
        ),
        trackOutlineColor: const WidgetStatePropertyAll(Colors.transparent),
      ),
      progressIndicatorTheme: ProgressIndicatorThemeData(color: c.accent),
      segmentedButtonTheme: SegmentedButtonThemeData(
        style: ButtonStyle(
          side: WidgetStatePropertyAll(BorderSide(color: inputBorderColor)),
          backgroundColor: WidgetStateProperty.resolveWith(
            (s) => s.contains(WidgetState.selected)
                ? c.accent.withValues(alpha: 0.16)
                : Colors.transparent,
          ),
          foregroundColor: WidgetStateProperty.resolveWith(
            (s) => s.contains(WidgetState.selected) ? c.accent : c.text2,
          ),
        ),
      ),
    );
  }
}
