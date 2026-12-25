import Flutter
import UIKit

/// Hosts the single `FlutterViewController` inside a genuine native UIKit
/// `UITabBarController` + `UINavigationController` hierarchy so iOS 26/27 renders
/// real Metal `UIGlassEffect` Liquid Glass chrome and automatically promotes
/// tabs and back buttons into the iPhone Duo vertical system sidebar.
final class OasisNativeShellCoordinator: NSObject, UITabBarControllerDelegate, UINavigationControllerDelegate {
  private weak var window: UIWindow?
  private let flutterVC: FlutterViewController
  private let channel: FlutterMethodChannel
  let tabBarController: UITabBarController
  private var navControllers: [UINavigationController] = []
  private var syncingFromFlutter = false
  private var shellVisible = false

  private static let emeraldTint = UIColor(
    red: 16.0 / 255.0,
    green: 185.0 / 255.0,
    blue: 129.0 / 255.0,
    alpha: 1.0
  )
  private static let obsidianBg = UIColor(
    red: 14.0 / 255.0,
    green: 18.0 / 255.0,
    blue: 22.0 / 255.0,
    alpha: 1.0
  )

  init(window: UIWindow, flutterVC: FlutterViewController) {
    self.window = window
    self.flutterVC = flutterVC
    self.tabBarController = UITabBarController()
    self.channel = FlutterMethodChannel(
      name: "ops.oasis.oasis_mobile/native_nav",
      binaryMessenger: flutterVC.binaryMessenger
    )
    super.init()

    flutterVC.view.backgroundColor = Self.obsidianBg
    flutterVC.edgesForExtendedLayout = .all
    flutterVC.extendedLayoutIncludesOpaqueBars = true

    configureTabBar()
    registerChannel()

    // Hide native tab bar until Flutter confirms an active signed-in session.
    applyTabBarVisibility(false, animated: false)
    if let rootHost = navControllers.first?.viewControllers.first {
      attachFlutter(to: rootHost)
    }
  }

  private func configureTabBar() {
    let specs: [(title: String, symbol: String, selectedSymbol: String)] = [
      ("总览", "square.grid.2x2", "square.grid.2x2.fill"),
      ("矿机", "server.rack", "server.rack"),
      ("飞行表", "paperplane", "paperplane.fill"),
      ("通知", "bell", "bell.fill"),
      ("更多", "ellipsis.circle", "ellipsis.circle.fill"),
    ]

    let transparentBar = UINavigationBarAppearance()
    transparentBar.configureWithTransparentBackground()
    transparentBar.backgroundColor = .clear
    transparentBar.shadowColor = .clear
    transparentBar.titleTextAttributes = [.foregroundColor: UIColor.clear]
    transparentBar.largeTitleTextAttributes = [.foregroundColor: UIColor.clear]

    var controllers: [UINavigationController] = []
    for (idx, spec) in specs.enumerated() {
      let host = OasisFlutterHostViewController()
      host.title = spec.title
      host.edgesForExtendedLayout = .all
      host.extendedLayoutIncludesOpaqueBars = true
      host.view.backgroundColor = Self.obsidianBg

      let item = UITabBarItem(
        title: spec.title,
        image: UIImage(systemName: spec.symbol),
        selectedImage: UIImage(systemName: spec.selectedSymbol)
      )
      item.tag = idx
      host.tabBarItem = item

      let nav = UINavigationController(rootViewController: host)
      nav.delegate = self
      nav.navigationBar.standardAppearance = transparentBar
      nav.navigationBar.scrollEdgeAppearance = transparentBar
      nav.navigationBar.compactAppearance = transparentBar
      nav.navigationBar.tintColor = Self.emeraldTint
      nav.setNavigationBarHidden(true, animated: false)
      nav.tabBarItem = item
      controllers.append(nav)
    }

    navControllers = controllers
    tabBarController.viewControllers = controllers
    tabBarController.delegate = self
    tabBarController.tabBar.tintColor = Self.emeraldTint
    window?.overrideUserInterfaceStyle = .dark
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
        if let idx = call.arguments as? Int, idx >= 0, idx < self.navControllers.count {
          self.syncingFromFlutter = true
          self.tabBarController.selectedIndex = idx
          let nav = self.navControllers[idx]
          if let active = nav.topViewController {
            self.attachFlutter(to: active)
          }
          self.syncingFromFlutter = false
        }
        result(nil)
      case "setBadge":
        let count = (call.arguments as? Int) ?? 0
        if self.navControllers.count > 3 {
          self.navControllers[3].tabBarItem.badgeValue =
            count > 0 ? (count > 99 ? "99+" : "\(count)") : nil
        }
        result(nil)
      case "setThemeMode":
        let mode = (call.arguments as? String) ?? "dark"
        switch mode {
        case "light":
          self.window?.overrideUserInterfaceStyle = .light
          self.flutterVC.view.backgroundColor = UIColor(
            red: 242.0 / 255.0,
            green: 244.0 / 255.0,
            blue: 247.0 / 255.0,
            alpha: 1.0
          )
        case "system":
          self.window?.overrideUserInterfaceStyle = .unspecified
        default:
          self.window?.overrideUserInterfaceStyle = .dark
          self.flutterVC.view.backgroundColor = Self.obsidianBg
        }
        result(nil)
      case "setNavDepth":
        let depth = max(0, (call.arguments as? Int) ?? 0)
        self.syncNavDepth(depth)
        result(nil)
      default:
        result(FlutterMethodNotImplemented)
      }
    }
  }

  private func applyTabBarVisibility(_ visible: Bool, animated: Bool) {
    shellVisible = visible
    if #available(iOS 18.0, *) {
      tabBarController.setTabBarHidden(!visible, animated: animated)
    } else {
      tabBarController.tabBar.isHidden = !visible
    }
  }

  private func activeNavController() -> UINavigationController? {
    let idx = tabBarController.selectedIndex
    guard idx >= 0 && idx < navControllers.count else { return navControllers.first }
    return navControllers[idx]
  }

  private func attachFlutter(to host: UIViewController) {
    guard flutterVC.parent !== host else { return }
    flutterVC.willMove(toParent: nil)
    flutterVC.view.removeFromSuperview()
    flutterVC.removeFromParent()

    host.addChild(flutterVC)
    flutterVC.view.frame = host.view.bounds
    flutterVC.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
    host.view.addSubview(flutterVC.view)
    flutterVC.didMove(toParent: host)
  }

  private func syncNavDepth(_ targetDepth: Int) {
    guard let nav = activeNavController() else { return }
    syncingFromFlutter = true
    defer { syncingFromFlutter = false }

    let currentDepth = max(0, nav.viewControllers.count - 1)
    if targetDepth > currentDepth {
      for _ in currentDepth..<targetDepth {
        let sub = OasisSubPageHostViewController()
        sub.hidesBottomBarWhenPushed = true
        sub.edgesForExtendedLayout = .all
        sub.extendedLayoutIncludesOpaqueBars = true
        sub.view.backgroundColor = .clear
        sub.navigationItem.title = ""
        sub.navigationItem.backButtonDisplayMode = .minimal
        nav.pushViewController(sub, animated: false)
      }
    } else if targetDepth < currentDepth {
      let targetIdx = max(0, min(targetDepth, nav.viewControllers.count - 1))
      nav.popToViewController(nav.viewControllers[targetIdx], animated: false)
    }

    nav.setNavigationBarHidden(targetDepth == 0, animated: false)
    if let top = nav.topViewController {
      attachFlutter(to: top)
    }
  }

  // MARK: - UITabBarControllerDelegate

  func tabBarController(
    _ tabBarController: UITabBarController,
    didSelect viewController: UIViewController
  ) {
    if let nav = viewController as? UINavigationController,
       let top = nav.topViewController {
      attachFlutter(to: top)
      nav.setNavigationBarHidden(nav.viewControllers.count <= 1, animated: false)
    }
    if !syncingFromFlutter {
      channel.invokeMethod("onNativeTabSelected", arguments: tabBarController.selectedIndex)
    }
  }

  // MARK: - UINavigationControllerDelegate

  func navigationController(
    _ navigationController: UINavigationController,
    willShow viewController: UIViewController,
    animated: Bool
  ) {
    let atRoot = navigationController.viewControllers.first === viewController
    navigationController.setNavigationBarHidden(atRoot, animated: animated)
    attachFlutter(to: viewController)
    if !syncingFromFlutter {
      channel.invokeMethod("onNativePop", arguments: nil)
    }
  }
}

final class OasisFlutterHostViewController: UIViewController {}

final class OasisSubPageHostViewController: UIViewController {}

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
    window.rootViewController = coordinator.tabBarController
    window.makeKeyAndVisible()
  }
}
