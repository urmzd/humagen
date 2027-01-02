import HumagenKit
import SwiftUI
import UserNotifications

/// Tells the person what waits on them, as their own notification settings
/// on the server say. The app reads those updates itself: a push from Apple
/// needs a signed app.
@MainActor
final class Notifier {
  private let key = "told"
  private var center: UNUserNotificationCenter { .current() }

  func ask() async -> Bool {
    (try? await center.requestAuthorization(options: [.alert, .badge, .sound])) ?? false
  }

  /// Shows what has not been shown. What is already on screen is not said twice.
  func show(_ deliveries: [Delivery], waiting: Int, quiet: Bool) async {
    guard await center.notificationSettings().authorizationStatus == .authorized else { return }
    try? await center.setBadgeCount(waiting)
    var told = UserDefaults.standard.stringArray(forKey: key) ?? []
    for delivery in deliveries where !told.contains(delivery.id) {
      told.append(delivery.id)
      if quiet { continue }
      let content = UNMutableNotificationContent()
      // A lock screen is read by anyone near it, so it says what kind of
      // update came and nothing of what is in it.
      content.title = delivery.items.count == 1 ? Self.line(delivery.items[0].kind) : "\(delivery.items.count) updates"
      content.sound = .default
      if let thread = delivery.items.first?.thread {
        content.threadIdentifier = thread
        content.userInfo = ["link": Place.session(thread).link.absoluteString]
      }
      try? await center.add(UNNotificationRequest(identifier: delivery.id, content: content, trigger: nil))
    }
    UserDefaults.standard.set(Array(told.suffix(200)), forKey: key)
  }

  func clear() {
    center.removeAllDeliveredNotifications()
    UserDefaults.standard.removeObject(forKey: key)
    Task { try? await center.setBadgeCount(0) }
  }

  /// The words a push carries (internal/platform/push_copy_generated.go).
  static func line(_ kind: String) -> String {
    switch kind {
    case "alert": "An alert needs a look"
    case "announcement": "There is a new announcement"
    case "approval": "An approval is waiting"
    case "artifact": "A file is ready"
    case "budget": "A limit needs a look"
    case "clarification": "A question is waiting"
    case "failure": "Something failed"
    case "memory": "A memory is waiting for review"
    case "mention": "Someone mentioned you"
    case "operation": "Work needs a person"
    case "result": "A result is ready"
    case "source": "A source needs a look"
    default: "There is a new update"
    }
  }
}

/// Opens what a pressed notification is about.
@MainActor
final class Delegate: NSObject, @preconcurrency UNUserNotificationCenterDelegate {
  fileprivate func launched() { UNUserNotificationCenter.current().delegate = self }

  // Not the `async` form: that one answers the system off the main thread, and
  // UIKit ends the app for it.
  func userNotificationCenter(
    _ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
    withCompletionHandler done: @escaping () -> Void
  ) {
    if let text = response.notification.request.content.userInfo["link"] as? String, let link = URL(string: text) {
      AppModel.shared.open(link)
      #if os(macOS)
        NSApp.activate()
      #endif
    }
    done()
  }
}

#if os(macOS)
  extension Delegate: NSApplicationDelegate {
    func applicationDidFinishLaunching(_ notification: Notification) {
      launched()
      #if DEBUG
        Capture.start()
      #endif
    }
    /// Closing the window leaves the menu bar's place to ask from.
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }
  }
#else
  extension Delegate: UIApplicationDelegate {
    func application(
      _ application: UIApplication,
      didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil
    ) -> Bool {
      launched()
      // Back is an arrow with a shaft: no chevrons (docs/reference/ui-standards.md).
      let arrow = UIImage(systemName: "arrow.left")
      let bar = UINavigationBar.appearance()
      bar.backIndicatorImage = arrow
      bar.backIndicatorTransitionMaskImage = arrow
      return true
    }
  }
#endif
