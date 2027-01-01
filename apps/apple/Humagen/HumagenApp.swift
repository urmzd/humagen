import HumagenKit
import SwiftUI

@main
struct HumagenApp: App {
  @State private var model = AppModel.shared
  #if os(macOS)
    @NSApplicationDelegateAdaptor private var delegate: Delegate
  #else
    @UIApplicationDelegateAdaptor private var delegate: Delegate
  #endif

  var body: some Scene {
    #if os(macOS)
      // One window: the menu bar and a notification bring this one forward.
      Window("Humagen", id: "main") { Root().environment(model) }
        .defaultSize(width: 1080, height: 760)
        .commands { Commands(model: model) }
      Settings { AccountView().environment(model).frame(width: 440) }
      MenuBarExtra {
        MenuBarView().environment(model)
      } label: {
        // The number is what waits on the person, and nothing when nothing does.
        Image("Mark").accessibilityLabel("Humagen")
        if model.waiting > 0 { Text(model.waiting, format: .number) }
      }
      .menuBarExtraStyle(.window)
    #else
      WindowGroup { Root().environment(model) }
        .backgroundTask(.appRefresh(AppModel.refreshTask)) {
          await AppModel.shared.scheduleRefresh()
          await AppModel.shared.refresh()
        }
    #endif
  }
}

/// The first thing on screen: where to connect, or the work.
struct Root: View {
  @Environment(AppModel.self) private var model
  @Environment(\.scenePhase) private var phase

  var body: some View {
    Group {
      switch model.phase {
      case .starting: Color.clear
      case .connect: ConnectView()
      case .ready: Shell()
      }
    }
    .tint(Theme.fg)
    .background(Theme.bg)
    .task { await model.start() }
    .onOpenURL { model.open($0) }
    .onChange(of: phase) { _, now in
      model.front = now == .active
      #if os(iOS)
        if now == .background { model.scheduleRefresh() }
      #endif
    }
  }
}

#if os(macOS)
  /// The Mac's menus: what the window does, with a key for each.
  struct Commands: SwiftUI.Commands {
    let model: AppModel

    var body: some SwiftUI.Commands {
      CommandGroup(replacing: .newItem) {
        Button("New Session") { model.go(.new("")) }.keyboardShortcut("n")
      }
      CommandMenu("Session") {
        Button("Stop") { Task { await model.conversation?.stop() } }
          .keyboardShortcut(".")
          .disabled(model.conversation?.canStop != true)
        Button("Open in Browser") {
          if let id = model.conversation?.id, let server = model.server {
            NSWorkspace.shared.open(server.console(session: id))
          }
        }
        .keyboardShortcut("o", modifiers: [.command, .shift])
        .disabled(model.conversation == nil)
        Divider()
        Button("Alerts") { model.go(.alerts) }.keyboardShortcut("1")
      }
    }
  }
#endif
