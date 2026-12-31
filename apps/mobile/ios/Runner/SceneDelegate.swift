import Flutter
import UIKit

/// Permanent root container that keeps the single `FlutterViewController`
/// mounted once as Child 0 forever (never removed or reparented, so its
/// Metal surface, CADisplayLink, and touch responder chain never stall) and
/// overlays a transparent touch-passthrough `UITabBarController` above it
/// for genuine iOS 26/27 Liquid Glass bars and iPhone Duo vertical sidebars.
final class OasisRootContainerViewController: UIViewController {
  let flutterVC: FlutterViewController
  let shellTabController: UITabBarController
  let chromeOverlayView: OasisChromeOverlayView
  weak var shellCoordinator: OasisNativeShellCoordinator?

  init(flutterVC: FlutterViewController, tabBarController: UITabBarController) {
    self.flutterVC = flutterVC
    self.shellTabController = tabBarController
    self.chromeOverlayView = OasisChromeOverlayView()
    super.init(nibName: nil, bundle: nil)
    self.chromeOverlayView.tabBarController = tabBarController
  }

  @available(*, unavailable)
  required init?(coder: NSCoder) {
    fatalError("init(coder:) has not been implemented")
  }

  override func viewDidLoad() {
    super.viewDidLoad()
    view.backgroundColor = OasisNativeShellCoordinator.adaptiveBg

    // Child 0: permanent full-bleed FlutterViewController.
    addChild(flutterVC)
    flutterVC.view.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(flutterVC.view)
    NSLayoutConstraint.activate([
      flutterVC.view.leadingAnchor.constraint(equalTo: view.leadingAnchor),
      flutterVC.view.trailingAnchor.constraint(equalTo: view.trailingAnchor),
      flutterVC.view.topAnchor.constraint(equalTo: view.topAnchor),
      flutterVC.view.bottomAnchor.constraint(equalTo: view.bottomAnchor),
    ])
    flutterVC.didMove(toParent: self)

    // Overlay container for native UIKit chrome with surgical touch passthrough.
    chromeOverlayView.backgroundColor = .clear
    chromeOverlayView.isOpaque = false
    chromeOverlayView.translatesAutoresizingMaskIntoConstraints = false
    view.addSubview(chromeOverlayView)
    NSLayoutConstraint.activate([
      chromeOverlayView.leadingAnchor.constraint(equalTo: view.leadingAnchor),
      chromeOverlayView.trailingAnchor.constraint(equalTo: view.trailingAnchor),
      chromeOverlayView.topAnchor.constraint(equalTo: view.topAnchor),
      chromeOverlayView.bottomAnchor.constraint(equalTo: view.bottomAnchor),
    ])

    // Child 1: native UITabBarController hosting transparent UINavigationControllers.
    addChild(shellTabController)
    shellTabController.view.backgroundColor = .clear
    shellTabController.view.isOpaque = false
    shellTabController.view.translatesAutoresizingMaskIntoConstraints = false
    chromeOverlayView.addSubview(shellTabController.view)
    NSLayoutConstraint.activate([
      shellTabController.view.leadingAnchor.constraint(equalTo: chromeOverlayView.leadingAnchor),
      shellTabController.view.trailingAnchor.constraint(equalTo: chromeOverlayView.trailingAnchor),
      shellTabController.view.topAnchor.constraint(equalTo: chromeOverlayView.topAnchor),
      shellTabController.view.bottomAnchor.constraint(equalTo: chromeOverlayView.bottomAnchor),
    ])
    shellTabController.didMove(toParent: self)
  }

  override var childForStatusBarStyle: UIViewController? { flutterVC }
  override var childForStatusBarHidden: UIViewController? { flutterVC }
  override var childForHomeIndicatorAutoHidden: UIViewController? { flutterVC }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    shellCoordinator?.syncSafeAreaInsets()
  }

  override func viewSafeAreaInsetsDidChange() {
    super.viewSafeAreaInsetsDidChange()
    shellCoordinator?.syncSafeAreaInsets()
  }

  override func viewWillTransition(
    to size: CGSize,
    with coordinator: UIViewControllerTransitionCoordinator
  ) {
    super.viewWillTransition(to: size, with: coordinator)
    coordinator.animate(alongsideTransition: { [weak self] _ in
      self?.shellCoordinator?.syncSafeAreaInsets()
    }, completion: { [weak self] _ in
      self?.shellCoordinator?.syncSafeAreaInsets()
    })
  }
}

/// Transparent hit-test filter placed above `FlutterViewController`:
/// passes all touches on empty canvas or bare navigation bar backgrounds
/// directly through to Flutter, while keeping interactive native tab bar,
/// iOS 27 vertical bar, sidebar, and back button controls responsive.
final class OasisChromeOverlayView: UIView {
  weak var tabBarController: UITabBarController?

  private static let chromeClassKeywords: [String] = [
    "TabBar",
    "FloatingBar",
    "VerticalBar",
    "Sidebar",
    "TabOverview",
    "TabStrip",
    "BarButton",
    "Platter",
    "Glass",
    "Liquid",
  ]

  override func hitTest(_ point: CGPoint, with event: UIEvent?) -> UIView? {
    guard isUserInteractionEnabled, !isHidden, alpha >= 0.01 else {
      return nil
    }
    guard let hit = super.hitTest(point, with: event) else {
      return nil
    }
    if hit is OasisTransparentCanvasView || hit === self || hit === tabBarController?.view {
      return nil
    }

    var cursor: UIView? = hit
    var insideNavBar = false
    while let node = cursor, node !== self {
      if node is UINavigationBar {
        insideNavBar = true
        break
      }
      cursor = node.superview
    }

    cursor = hit
    while let node = cursor, node !== self {
      if node is UIControl {
        return hit
      }
      if node is UITabBar || node is UICollectionView || node is UITableView || node is UIToolbar {
        return hit
      }
      if node is UIVisualEffectView && !insideNavBar {
        return hit
      }
      let className = NSStringFromClass(type(of: node))
      if !insideNavBar {
        for keyword in Self.chromeClassKeywords where className.contains(keyword) {
          return hit
        }
      }
      cursor = node.superview
    }

    return nil
  }
}

final class OasisTransparentCanvasView: UIView {
  override init(frame: CGRect) {
    super.init(frame: frame)
    backgroundColor = .clear
    isOpaque = false
  }

  @available(*, unavailable)
  required init?(coder: NSCoder) {
    fatalError("init(coder:) has not been implemented")
  }
}

class OasisTransparentHostViewController: UIViewController {
  var onInsetsChanged: (() -> Void)?

  override func loadView() {
    view = OasisTransparentCanvasView()
  }

  override func viewDidLoad() {
    super.viewDidLoad()
    edgesForExtendedLayout = .all
    extendedLayoutIncludesOpaqueBars = true
  }

  override func viewSafeAreaInsetsDidChange() {
    super.viewSafeAreaInsetsDidChange()
    onInsetsChanged?()
  }

  override func viewDidLayoutSubviews() {
    super.viewDidLayoutSubviews()
    onInsetsChanged?()
  }
}

final class OasisTransparentSubPageViewController: OasisTransparentHostViewController {
  override init(nibName nibNameOrNil: String?, bundle nibBundleOrNil: Bundle?) {
    super.init(nibName: nibNameOrNil, bundle: nibBundleOrNil)
    hidesBottomBarWhenPushed = true
  }

  @available(*, unavailable)
  required init?(coder: NSCoder) {
    fatalError("init(coder:) has not been implemented")
  }
}

/// Coordinates Flutter navigation state with the native UIKit
/// `UITabBarController` + `UINavigationController` overlay shell without
/// ever reparenting `FlutterViewController`.
final class OasisNativeShellCoordinator: NSObject, UITabBarControllerDelegate, UINavigationControllerDelegate {
  private weak var window: UIWindow?
  private let flutterVC: FlutterViewController
  private let channel: FlutterMethodChannel
  let tabBarController: UITabBarController
  let rootContainer: OasisRootContainerViewController

  private let tabIds = ["overview", "machines", "flights", "alerts", "more"]
  private var navControllers: [UINavigationController] = []
  private var navDepthByIndex: [Int: Int] = [:]
  private var syncingFromFlutter = false
  private var shellVisible = false
  private var lastSelectedIndex = 0
  private var lastNotifyTime: CFTimeInterval = 0
  private var lastNotifiedIndex = -1

  static let emeraldTint = UIColor(
    red: 16.0 / 255.0,
    green: 185.0 / 255.0,
    blue: 129.0 / 255.0,
    alpha: 1.0
  )
  static let obsidianBg = UIColor(
    red: 14.0 / 255.0,
    green: 15.0 / 255.0,
    blue: 17.0 / 255.0,
    alpha: 1.0
  )
  static let lightBg = UIColor(
    red: 247.0 / 255.0,
    green: 246.0 / 255.0,
    blue: 242.0 / 255.0,
    alpha: 1.0
  )
  static let adaptiveBg = UIColor { traits in
    traits.userInterfaceStyle == .dark ? obsidianBg : lightBg
  }

  init(window: UIWindow, flutterVC: FlutterViewController) {
    self.window = window
    self.flutterVC = flutterVC
    self.tabBarController = UITabBarController()
    self.rootContainer = OasisRootContainerViewController(
      flutterVC: flutterVC,
      tabBarController: tabBarController
    )
    self.channel = FlutterMethodChannel(
      name: "ops.oasis.oasis_mobile/native_nav",
      binaryMessenger: flutterVC.binaryMessenger
    )
    super.init()

    rootContainer.shellCoordinator = self
    flutterVC.view.backgroundColor = Self.adaptiveBg
    flutterVC.edgesForExtendedLayout = .all
    flutterVC.extendedLayoutIncludesOpaqueBars = true

    configureTabBar()
    registerChannel()

    // Avoid calling setTabBarHidden(true) before the window is onscreen
    // (known iOS 27.1 cold-launch _UIFloatingBarContainerView drop hazard).
    shellVisible = false
    rootContainer.chromeOverlayView.isUserInteractionEnabled = false
    tabBarController.view.alpha = 0.0
  }

  private func configureTabBar() {
    let specs: [(id: String, title: String, symbol: String, selectedSymbol: String)] = [
      ("overview", "总览", "square.grid.2x2", "square.grid.2x2.fill"),
      ("machines", "矿机", "server.rack", "server.rack"),
      ("flights", "飞行表", "paperplane", "paperplane.fill"),
      ("alerts", "通知", "bell", "bell.fill"),
      ("more", "更多", "ellipsis.circle", "ellipsis.circle.fill"),
    ]

    let transparentBar = UINavigationBarAppearance()
    transparentBar.configureWithTransparentBackground()
    transparentBar.backgroundColor = .clear
    transparentBar.shadowColor = .clear
    transparentBar.titleTextAttributes = [.foregroundColor: UIColor.clear]
    transparentBar.largeTitleTextAttributes = [.foregroundColor: UIColor.clear]

    var controllers: [UINavigationController] = []
    for (idx, spec) in specs.enumerated() {
      let host = OasisTransparentHostViewController()
      host.title = spec.title
      host.onInsetsChanged = { [weak self] in
        self?.syncSafeAreaInsets()
      }

      let nav = UINavigationController(rootViewController: host)
      nav.view.backgroundColor = .clear
      nav.view.isOpaque = false
      nav.delegate = self
      nav.interactivePopGestureRecognizer?.isEnabled = false
      nav.navigationBar.standardAppearance = transparentBar
      nav.navigationBar.scrollEdgeAppearance = transparentBar
      nav.navigationBar.compactAppearance = transparentBar
      nav.navigationBar.tintColor = Self.emeraldTint
      nav.setNavigationBarHidden(true, animated: false)

      navDepthByIndex[idx] = 0
      controllers.append(nav)
    }

    navControllers = controllers
    tabBarController.delegate = self
    tabBarController.tabBar.tintColor = Self.emeraldTint

    if #available(iOS 18.0, *) {
      tabBarController.mode = .tabSidebar
      let tabs: [UITab] = zip(specs, controllers).map { spec, nav in
        let tab = UITab(
          title: spec.title,
          image: UIImage(systemName: spec.symbol),
          identifier: spec.id
        ) { _ in nav }
        tab.preferredPlacement = .fixed
        return tab
      }
      tabBarController.tabs = tabs
    } else {
      for (idx, spec) in specs.enumerated() {
        let item = UITabBarItem(
          title: spec.title,
          image: UIImage(systemName: spec.symbol),
          selectedImage: UIImage(systemName: spec.selectedSymbol)
        )
        item.tag = idx
        controllers[idx].tabBarItem = item
      }
      tabBarController.viewControllers = controllers
    }

    window?.overrideUserInterfaceStyle = .unspecified
    window?.backgroundColor = Self.adaptiveBg
  }

  private func registerChannel() {
    channel.setMethodCallHandler { [weak self] call, result in
      guard let self else {
        result(nil)
        return
      }
      switch call.method {
      case "isSupported":
        result(true)
      case "setShellVisible":
        let visible = (call.arguments as? Bool) ?? false
        self.applyTabBarVisibility(visible, animated: true)
        result(nil)
      case "setTab":
        if let idx = call.arguments as? Int {
          self.selectTabFromFlutter(idx)
        }
        result(nil)
      case "setBadge":
        let count = (call.arguments as? Int) ?? 0
        self.updateBadge(count)
        result(nil)
      case "setThemeMode":
        let mode = (call.arguments as? String) ?? "dark"
        switch mode {
        case "light":
          self.window?.overrideUserInterfaceStyle = .light
          self.flutterVC.view.backgroundColor = Self.lightBg
          self.rootContainer.view.backgroundColor = Self.lightBg
        case "system":
          self.window?.overrideUserInterfaceStyle = .unspecified
          self.flutterVC.view.backgroundColor = Self.adaptiveBg
          self.rootContainer.view.backgroundColor = Self.adaptiveBg
        default:
          self.window?.overrideUserInterfaceStyle = .dark
          self.flutterVC.view.backgroundColor = Self.obsidianBg
          self.rootContainer.view.backgroundColor = Self.obsidianBg
        }
        result(nil)
      case "setNavDepth":
        let depth = max(0, (call.arguments as? Int) ?? 0)
        self.syncNavDepth(depth)
        result(nil)
      case "getAppVersion":
        let info = Bundle.main.infoDictionary
        let versionName = (info?["CFBundleShortVersionString"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
        let buildRaw = (info?["CFBundleVersion"] as? String)?.trimmingCharacters(in: .whitespacesAndNewlines)
        let buildCode = Int(buildRaw ?? "") ?? 1
        result([
          "versionName": (versionName?.isEmpty == false ? versionName! : "2.0.0"),
          "versionCode": max(1, buildCode),
        ])
      case "openUrl":
        guard let raw = call.arguments as? String,
              let url = URL(string: raw),
              url.scheme?.lowercased() == "https" else {
          result(false)
          return
        }
        UIApplication.shared.open(url, options: [:]) { ok in
          result(ok)
        }
      default:
        result(FlutterMethodNotImplemented)
      }
    }
  }

  private func applyTabBarVisibility(_ visible: Bool, animated: Bool) {
    shellVisible = visible
    rootContainer.chromeOverlayView.isUserInteractionEnabled = visible

    let targetAlpha: CGFloat = visible ? 1.0 : 0.0
    if animated {
      UIView.animate(withDuration: 0.18) {
        self.tabBarController.view.alpha = targetAlpha
      }
    } else {
      tabBarController.view.alpha = targetAlpha
    }

    if #available(iOS 18.0, *) {
      tabBarController.setTabBarHidden(!visible, animated: animated)
    } else {
      tabBarController.tabBar.isHidden = !visible
    }

    if !visible {
      resetAllNavStacksToRoot()
    }

    syncSafeAreaInsets()
    DispatchQueue.main.async { [weak self] in
      self?.syncSafeAreaInsets()
    }
  }

  private func selectTabFromFlutter(_ idx: Int) {
    guard idx >= 0 && idx < navControllers.count else { return }
    syncingFromFlutter = true
    defer { syncingFromFlutter = false }
    lastSelectedIndex = idx

    if #available(iOS 18.0, *) {
      let targetId = tabIds[idx]
      if let tab = tabBarController.tabs.first(where: { $0.identifier == targetId }) {
        tabBarController.selectedTab = tab
      } else {
        tabBarController.selectedIndex = idx
      }
    } else {
      tabBarController.selectedIndex = idx
    }
    syncSafeAreaInsets()
  }

  private func updateBadge(_ count: Int) {
    let badge = count > 0 ? (count > 99 ? "99+" : "\(count)") : nil
    if #available(iOS 18.0, *),
       let alertsTab = tabBarController.tabs.first(where: { $0.identifier == "alerts" }) {
      alertsTab.badgeValue = badge
    }
    if navControllers.count > 3 {
      navControllers[3].tabBarItem.badgeValue = badge
    }
  }

  private func activeNavController() -> UINavigationController? {
    if #available(iOS 18.0, *), let selectedId = tabBarController.selectedTab?.identifier,
       let idx = tabIds.firstIndex(of: selectedId), idx < navControllers.count {
      return navControllers[idx]
    }
    let idx = tabBarController.selectedIndex
    guard idx >= 0 && idx < navControllers.count else { return navControllers.first }
    return navControllers[idx]
  }

  private func resetAllNavStacksToRoot() {
    syncingFromFlutter = true
    defer { syncingFromFlutter = false }

    for (idx, nav) in navControllers.enumerated() {
      if nav.viewControllers.count > 1 {
        nav.popToRootViewController(animated: false)
      }
      nav.setNavigationBarHidden(true, animated: false)
      navDepthByIndex[idx] = 0
    }
  }

  private func syncNavDepth(_ targetDepth: Int) {
    if targetDepth == 0 {
      resetAllNavStacksToRoot()
      syncSafeAreaInsets()
      return
    }
    guard let nav = activeNavController(),
          let activeIdx = navControllers.firstIndex(where: { $0 === nav }) else {
      return
    }

    syncingFromFlutter = true
    defer { syncingFromFlutter = false }

    let currentDepth = max(0, nav.viewControllers.count - 1)
    if targetDepth > currentDepth {
      for _ in currentDepth..<targetDepth {
        let sub = OasisTransparentSubPageViewController()
        sub.navigationItem.title = ""
        sub.navigationItem.backButtonDisplayMode = .minimal
        sub.onInsetsChanged = { [weak self] in
          self?.syncSafeAreaInsets()
        }
        nav.pushViewController(sub, animated: false)
      }
    } else if targetDepth < currentDepth {
      let targetIdx = max(0, min(targetDepth, nav.viewControllers.count - 1))
      nav.popToViewController(nav.viewControllers[targetIdx], animated: false)
    }

    let finalDepth = max(0, nav.viewControllers.count - 1)
    navDepthByIndex[activeIdx] = finalDepth
    nav.setNavigationBarHidden(finalDepth == 0, animated: false)
    syncSafeAreaInsets()
  }

  func syncSafeAreaInsets() {
    guard rootContainer.isViewLoaded,
          let rootView = rootContainer.view,
          let activeVC = activeNavController()?.topViewController,
          activeVC.isViewLoaded else {
      return
    }
    let base = rootView.safeAreaInsets
    let active = activeVC.view.safeAreaInsets
    let delta = UIEdgeInsets(
      top: 0,
      left: shellVisible ? max(0, active.left - base.left) : 0,
      bottom: shellVisible ? max(0, active.bottom - base.bottom) : 0,
      right: shellVisible ? max(0, active.right - base.right) : 0
    )
    if flutterVC.additionalSafeAreaInsets != delta {
      flutterVC.additionalSafeAreaInsets = delta
    }
  }

  private func notifyFlutterTabSelected(_ idx: Int) {
    guard idx >= 0 && idx < navControllers.count else { return }
    syncSafeAreaInsets()
    guard !syncingFromFlutter else { return }

    let now = CACurrentMediaTime()
    // Deduplicate back-to-back calls emitted by both didSelectTab and didSelect.
    if idx == lastNotifiedIndex && (now - lastNotifyTime) < 0.05 {
      return
    }
    lastNotifiedIndex = idx
    lastNotifyTime = now
    lastSelectedIndex = idx
    channel.invokeMethod("onNativeTabSelected", arguments: idx)
  }

  // MARK: - UITabBarControllerDelegate

  @available(iOS 18.0, *)
  func tabBarController(
    _ tabBarController: UITabBarController,
    didSelectTab selectedTab: UITab,
    previousTab: UITab?
  ) {
    guard let idx = tabIds.firstIndex(of: selectedTab.identifier) else { return }
    notifyFlutterTabSelected(idx)
  }

  func tabBarController(
    _ tabBarController: UITabBarController,
    didSelect viewController: UIViewController
  ) {
    let idx = navControllers.firstIndex(where: { $0 === viewController }) ?? tabBarController.selectedIndex
    notifyFlutterTabSelected(idx)
  }

  // MARK: - UINavigationControllerDelegate

  func navigationController(
    _ navigationController: UINavigationController,
    willShow viewController: UIViewController,
    animated: Bool
  ) {
    let atRoot = navigationController.viewControllers.first === viewController
    navigationController.setNavigationBarHidden(atRoot, animated: animated)

    guard let tabIdx = navControllers.firstIndex(where: { $0 === navigationController }) else {
      return
    }
    let newDepth = max(0, navigationController.viewControllers.count - 1)
    let oldDepth = navDepthByIndex[tabIdx] ?? 0
    if newDepth != oldDepth {
      navDepthByIndex[tabIdx] = newDepth
      if !syncingFromFlutter && newDepth < oldDepth {
        channel.invokeMethod("onNativePop", arguments: oldDepth - newDepth)
      }
    }
    syncSafeAreaInsets()
  }

  func navigationController(
    _ navigationController: UINavigationController,
    didShow viewController: UIViewController,
    animated: Bool
  ) {
    if let tabIdx = navControllers.firstIndex(where: { $0 === navigationController }) {
      navDepthByIndex[tabIdx] = max(0, navigationController.viewControllers.count - 1)
    }
    syncSafeAreaInsets()
  }
}

class SceneDelegate: FlutterSceneDelegate {
  private var nativeShell: OasisNativeShellCoordinator?

  override func scene(
    _ scene: UIScene,
    willConnectTo session: UISceneSession,
    options connectionOptions: UIScene.ConnectionOptions
  ) {
    super.scene(scene, willConnectTo: session, options: connectionOptions)
    guard let window = self.window,
          let flutterVC = window.rootViewController as? FlutterViewController else {
      return
    }
    let coordinator = OasisNativeShellCoordinator(window: window, flutterVC: flutterVC)
    nativeShell = coordinator
    window.rootViewController = coordinator.rootContainer
    window.makeKeyAndVisible()
  }
}
