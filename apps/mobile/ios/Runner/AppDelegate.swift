import Flutter
import UIKit
import UserNotifications

@main
@objc class AppDelegate: FlutterAppDelegate, FlutterImplicitEngineDelegate {
  private var apnsChannel: FlutterMethodChannel?
  private var pendingTokenResult: FlutterResult?
  private var lastDeviceTokenHex: String?
  private var pendingTapRoute: String?

  override func application(
    _ application: UIApplication,
    didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]?
  ) -> Bool {
    UNUserNotificationCenter.current().delegate = self
    return super.application(application, didFinishLaunchingWithOptions: launchOptions)
  }

  func didInitializeImplicitFlutterEngine(_ engineBridge: FlutterImplicitEngineBridge) {
    GeneratedPluginRegistrant.register(with: engineBridge.pluginRegistry)
    let channel = FlutterMethodChannel(
      name: "ops.oasis.oasis_mobile/apns",
      binaryMessenger: engineBridge.applicationRegistrar.messenger()
    )
    apnsChannel = channel
    channel.setMethodCallHandler { [weak self] call, result in
      guard let self = self else {
        result(nil)
        return
      }
      switch call.method {
      case "checkPermission":
        UNUserNotificationCenter.current().getNotificationSettings { settings in
          let granted =
            settings.authorizationStatus == .authorized ||
            settings.authorizationStatus == .provisional ||
            settings.authorizationStatus == .ephemeral
          DispatchQueue.main.async {
            if granted {
              UIApplication.shared.registerForRemoteNotifications()
            }
            result(granted)
          }
        }
      case "requestPermission":
        UNUserNotificationCenter.current().requestAuthorization(
          options: [.alert, .badge, .sound]
        ) { granted, _ in
          DispatchQueue.main.async {
            if granted {
              UIApplication.shared.registerForRemoteNotifications()
            }
            result(granted)
          }
        }
      case "registerAndGetToken":
        if let token = self.lastDeviceTokenHex {
          result(token)
          return
        }
        self.pendingTokenResult = result
        DispatchQueue.main.async {
          UIApplication.shared.registerForRemoteNotifications()
        }
      case "consumeInitialRoute":
        let route = self.pendingTapRoute
        self.pendingTapRoute = nil
        result(route)
      default:
        result(FlutterMethodNotImplemented)
      }
    }
  }

  override func application(
    _ application: UIApplication,
    didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data
  ) {
    let hex = deviceToken.map { String(format: "%02x", $0) }.joined()
    lastDeviceTokenHex = hex
    pendingTokenResult?(hex)
    pendingTokenResult = nil
    apnsChannel?.invokeMethod("onTokenRefresh", arguments: hex)
    super.application(application, didRegisterForRemoteNotificationsWithDeviceToken: deviceToken)
  }

  override func application(
    _ application: UIApplication,
    didFailToRegisterForRemoteNotificationsWithError error: Error
  ) {
    pendingTokenResult?(nil)
    pendingTokenResult = nil
    super.application(application, didFailToRegisterForRemoteNotificationsWithError: error)
  }

  override func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    willPresent notification: UNNotification,
    withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void
  ) {
    let content = notification.request.content
    let userInfo = content.userInfo
    let payload: [String: String] = [
      "title": content.title,
      "body": content.body,
      "route": (userInfo["route"] as? String) ?? "",
      "event": (userInfo["event"] as? String) ?? "info",
      "delivery_id": (userInfo["delivery_id"] as? String) ?? "",
    ]
    DispatchQueue.main.async { [weak self] in
      self?.apnsChannel?.invokeMethod("onForegroundNotification", arguments: payload)
    }
    // Suppress native system foreground banner so Oasis's in-app Liquid Glass banner doesn't double-stack.
    completionHandler([.sound, .badge])
  }

  override func userNotificationCenter(
    _ center: UNUserNotificationCenter,
    didReceive response: UNNotificationResponse,
    withCompletionHandler completionHandler: @escaping () -> Void
  ) {
    let userInfo = response.notification.request.content.userInfo
    if let route = userInfo["route"] as? String, !route.isEmpty {
      if let channel = apnsChannel {
        channel.invokeMethod("onNotificationTap", arguments: route)
      } else {
        pendingTapRoute = route
      }
    }
    completionHandler()
  }
}
