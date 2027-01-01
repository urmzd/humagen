#if DEBUG && os(macOS)
  import HumagenKit
  @preconcurrency import ScreenCaptureKit
  import SwiftUI

  /// Draws the Mac app's windows to pictures, light and dark, and quits. The
  /// app draws itself, so this needs no permission to record the screen and
  /// takes nobody's focus (scripts/native/capture-mac.sh):
  ///
  ///     Humagen -server http://127.0.0.1:8181 -capture all -place humagen://alerts
  ///
  /// The pictures are in the app's own temporary folder, which it prints.
  @MainActor
  enum Capture {
    static func start() {
      guard UserDefaults.standard.string(forKey: "capture") != nil else { return }
      Task {
        try? await Task.sleep(for: .seconds(4))
        let folder = URL.temporaryDirectory.appending(path: "capture")
        // Nothing an earlier run drew is taken for this one's.
        try? FileManager.default.removeItem(at: folder)
        try? FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        var windows = [
          "menu": window(MenuBarView(), width: 360), "account": window(AccountView().frame(width: 440), width: 440),
        ]
        if let main = NSApp.windows.first(where: { $0.identifier?.rawValue == "main" }) {
          // Out of Stage Manager's strip, which skews it. It takes no focus.
          main.collectionBehavior = [.canJoinAllSpaces, .stationary]
          main.level = .floating
          main.setContentSize(NSSize(width: 1080, height: 720))
          windows["main"] = main
        }
        for (name, look) in [("light", NSAppearance.Name.aqua), ("dark", .darkAqua)] {
          NSApp.appearance = NSAppearance(named: look)
          try? await Task.sleep(for: .seconds(1))
          for window in windows {
            await write(window.value, to: folder.appending(path: "\(window.key)-\(name).png"))
          }
        }
        print(folder.path())
        NSApp.terminate(nil)
      }
    }

    /// A window no one sees, as tall as what it holds.
    private static func window(_ view: some View, width: CGFloat) -> NSWindow {
      let host = NSHostingView(rootView: view.environment(AppModel.shared))
      let window = NSWindow(
        contentRect: NSRect(x: -4000, y: 0, width: width, height: 10), styleMask: .borderless, backing: .buffered,
        defer: false)
      window.isReleasedWhenClosed = false
      window.contentView = host
      window.setContentSize(NSSize(width: width, height: max(host.fittingSize.height, 260)))
      window.orderBack(nil)
      return window
    }

    /// Keeps a picture of a window. The system draws the one on screen, with no
    /// need to ask the person, since it is this app's own. One that no one sees
    /// draws itself, which loses only glass, and it has none.
    private static func write(_ window: NSWindow, to url: URL) async {
      do {
        let picture = window.level == .floating ? try await shown(window) : drawn(window)
        try picture?.representation(using: .png, properties: [:])?.write(to: url)
      } catch { print("capture: \(url.lastPathComponent): \(error)") }
    }

    private static func drawn(_ window: NSWindow) -> NSBitmapImageRep? {
      guard let view = window.contentView, let picture = view.bitmapImageRepForCachingDisplay(in: view.bounds)
      else { return nil }
      view.cacheDisplay(in: view.bounds, to: picture)
      return picture
    }

    private static func shown(_ window: NSWindow) async throws -> NSBitmapImageRep? {
      let windows = try await SCShareableContent.currentProcess.windows
      guard let found = windows.first(where: { $0.windowID == CGWindowID(window.windowNumber) }) else { return nil }
      let size = SCStreamConfiguration()
      size.width = Int(window.frame.width * 2)
      size.height = Int(window.frame.height * 2)
      size.ignoreShadowsSingleWindow = true
      size.showsCursor = false
      return NSBitmapImageRep(
        cgImage: try await SCScreenshotManager.captureImage(
          contentFilter: SCContentFilter(desktopIndependentWindow: found), configuration: size))
    }
  }
#endif
