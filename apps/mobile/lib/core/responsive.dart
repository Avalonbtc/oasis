import 'dart:math' as math;
import 'dart:ui' show DisplayFeatureType;

import 'package:flutter/material.dart';

import 'native_nav_bridge.dart';

enum DuoChromeEdge { none, left, right }

/// Responsive layout breakpoints and geometry helpers for standard phones,
/// compact outer cover screens (iPhone Duo closed), and unfolded wide displays
/// (iPhone Duo open / landscape / split-view multitasking).
///
/// Follows Apple's iPhone Duo & iOS 27 guidelines: adapt dynamically from
/// available window bounds, asymmetric safe-area insets, and display features
/// rather than hardcoding device idioms or orientations.
class OasisResponsive {
  OasisResponsive._();

  /// Width threshold where unfolded / regular-width sidebar layout kicks in.
  static const double expandedWidth = 600.0;

  /// Horizontal safe-area inset threshold signaling iPhone Duo folded side-edge chrome.
  static const double foldedEdgeInsetThreshold = 36.0;

  /// Width threshold where wide multi-column canvases are comfortable.
  static const double wideCanvasWidth = 760.0;

  /// Width threshold where the vertical sidebar expands to show inline labels.
  static const double extendedSidebarWidth = 960.0;

  /// Comfortable max width for centered reading/settings/form pages.
  static const double maxReadingWidth = 760.0;

  /// Comfortable max width for multi-column dashboard/detail canvases.
  static const double maxCanvasWidth = 920.0;

  /// Comfortable max width for compact floating bottom dock & push banners.
  static const double maxDockWidth = 460.0;

  /// Comfortable max width for modal bottom sheets on wide screens.
  static const double maxSheetWidth = 560.0;

  /// Compact Liquid Glass vertical sidebar width (icon + short label stacked).
  static const double railWidth = 84.0;

  /// Extended Liquid Glass vertical sidebar width (icon + inline label).
  static const double extendedRailWidth = 204.0;

  /// Leading vertical back-button rail width for pushed sub-pages on Duo/wide screens.
  static const double subPageBackRailWidth = 72.0;

  static bool isExpandedWidth(double width) => width >= expandedWidth;

  static bool isExpanded(BuildContext context) =>
      isExpandedWidth(MediaQuery.sizeOf(context).width);

  static bool isExtendedSidebar(BuildContext context) =>
      MediaQuery.sizeOf(context).width >= extendedSidebarWidth;

  /// Detects which edge hosts iOS 27 vertical system chrome (status cluster + side rail)
  /// on BOTH folded AND unfolded iPhone Duo displays (asymmetric horizontal safe-area inset).
  static DuoChromeEdge systemSideEdge(BuildContext context) {
    final pad = MediaQuery.paddingOf(context);
    if (pad.right >= foldedEdgeInsetThreshold && pad.right >= pad.left) {
      return DuoChromeEdge.right;
    }
    if (pad.left >= foldedEdgeInsetThreshold) {
      return DuoChromeEdge.left;
    }
    return DuoChromeEdge.none;
  }

  /// Width (pt) of the iOS 27 vertical system chrome edge inset.
  static double systemSideEdgeWidth(BuildContext context) {
    final pad = MediaQuery.paddingOf(context);
    return switch (systemSideEdge(context)) {
      DuoChromeEdge.right => pad.right,
      DuoChromeEdge.left => pad.left,
      DuoChromeEdge.none => 0.0,
    };
  }

  /// Top clearance below the iPhone Duo vertical status cluster (clock/battery/Wi-Fi).
  /// Clamped to [142, 176] so folded (~625pt) and unfolded (~880pt) both align tightly.
  static double systemEdgeTopClearance(BuildContext context) =>
      math.max(142.0, math.min(176.0, MediaQuery.sizeOf(context).height * 0.245));

  /// True whenever primary navigation & sub-page back rail live vertically on a side edge
  /// (iOS 27 vertical system sidebar edge on folded/unfolded Duo OR generic wide screen).
  static bool usesVerticalNavigation(BuildContext context) =>
      systemSideEdge(context) != DuoChromeEdge.none || isExpanded(context);

  /// Returns the bounding rect of a vertical hinge/fold when reported by the OS.
  static Rect? verticalHingeBounds(BuildContext context) {
    final features = MediaQuery.displayFeaturesOf(context);
    for (final f in features) {
      if (f.type == DisplayFeatureType.hinge ||
          f.type == DisplayFeatureType.fold) {
        if (f.bounds.height > f.bounds.width && f.bounds.width >= 0) {
          return f.bounds;
        }
      }
    }
    return null;
  }

  /// Returns the raw asymmetric safe-area insets (never symmetrized).
  static EdgeInsets asymmetricSafePadding(BuildContext context) =>
      MediaQuery.paddingOf(context);

  /// Computes horizontal padding that centers content on wide displays while
  /// preserving [baseHorizontal] on compact screens.
  static double adaptiveHorizontalPadding(
    double availableWidth, {
    double maxContentWidth = maxCanvasWidth,
    double baseHorizontal = 16,
  }) {
    if (availableWidth <= maxContentWidth + baseHorizontal * 2) {
      return baseHorizontal;
    }
    return ((availableWidth - maxContentWidth) / 2).floorToDouble();
  }

  /// Bottom scroll padding: roomy under the floating dock on compact phones,
  /// slim when navigation moves into native iOS chrome or vertical sidebar.
  static double bottomScrollPadding(BuildContext context) {
    final bottomInset = MediaQuery.paddingOf(context).bottom;
    return (NativeNavBridge.instance.enabled || usesVerticalNavigation(context))
        ? math.max(24.0, bottomInset + 16.0)
        : math.max(108.0, bottomInset + 96.0);
  }

  /// KPI column count: 4-across on wide unfolded displays, 2×2 on compact screens.
  static int kpiColumns(double width) => width >= 720 ? 4 : 2;

  /// Multi-column card grid count: 2 on unfolded inner displays, 1 on compact screens.
  static int cardColumns(double width) => width >= 700 ? 2 : 1;
}

/// Centers [child] with a comfortable [maxWidth] on unfolded / wide displays
/// while remaining full-width on compact phone and iPhone Duo outer screens.
class AdaptiveWidthFrame extends StatelessWidget {
  final Widget child;
  final double maxWidth;
  final AlignmentGeometry alignment;

  const AdaptiveWidthFrame({
    super.key,
    required this.child,
    this.maxWidth = OasisResponsive.maxCanvasWidth,
    this.alignment = Alignment.topCenter,
  });

  @override
  Widget build(BuildContext context) {
    return Align(
      alignment: alignment,
      child: ConstrainedBox(
        constraints: BoxConstraints(maxWidth: maxWidth),
        child: child,
      ),
    );
  }
}
