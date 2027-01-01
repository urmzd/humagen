import HumagenKit
import SwiftUI

/// The places: tabs on a phone, a sidebar where there is room for one.
struct Shell: View {
  @Environment(AppModel.self) private var model
  #if os(iOS)
    @Environment(\.horizontalSizeClass) private var width
  #endif

  var body: some View {
    #if os(iOS)
      if width == .compact { PhoneShell() } else { WideShell() }
    #else
      WideShell()
    #endif
  }
}

#if os(iOS)
  private struct PhoneShell: View {
    private enum Tab { case home, sessions, alerts }
    @Environment(AppModel.self) private var model
    @State private var tab = Tab.home
    @State private var path: [String] = []
    @State private var account = false

    var body: some View {
      TabView(selection: $tab) {
        SwiftUI.Tab("Home", systemImage: "house", value: Tab.home) {
          stack {
            HomeView()
              .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                  Button("You", systemImage: "person.crop.circle") { account = true }
                }
              }
          }
        }
        .badge(model.needs.count)
        SwiftUI.Tab("Sessions", systemImage: "bubble.left.and.bubble.right", value: Tab.sessions) {
          stack { SessionsView().navigationTitle("Sessions") }
        }
        SwiftUI.Tab("Alerts", systemImage: "bell", value: Tab.alerts) {
          stack { AlertsView().navigationTitle("Alerts") }
        }
        .badge(model.alerts?.count ?? 0)
      }
      .sheet(isPresented: $account) { NavigationStack { AccountView() } }
      .onChange(of: model.place, initial: true) { _, place in
        switch place {
        case .session(let id): if path.last != id { path.append(id) }
        case .alerts: (tab, path) = (.alerts, [])
        case .new, nil: if !path.isEmpty { (tab, path) = (.home, []) }
        }
      }
      // Going back with a swipe is the person's own move, and the place follows.
      .onChange(of: path) { _, now in
        if let id = now.last { model.place = .session(id) } else if model.place != .alerts { model.place = nil }
      }
    }

    private func stack(@ViewBuilder _ root: () -> some View) -> some View {
      NavigationStack(path: $path) {
        root().navigationDestination(for: String.self) { ConversationView(id: $0).toolbar(.hidden, for: .tabBar) }
      }
    }
  }
#endif

private struct WideShell: View {
  private enum Row: Hashable { case new, alerts, session(String) }
  @Environment(AppModel.self) private var model

  private var row: Binding<Row?> {
    Binding {
      switch model.place {
      case .session(let id): .session(id)
      case .alerts: .alerts
      case .new, nil: .new
      }
    } set: { row in
      switch row {
      case .session(let id): model.place = .session(id)
      case .alerts: model.place = .alerts
      case .new, nil: model.place = nil
      }
    }
  }

  var body: some View {
    NavigationSplitView {
      List(selection: row) {
        Label("New", systemImage: "square.and.pencil").tag(Row.new)
        Label("Alerts", systemImage: "bell").badge(model.alerts?.count ?? 0).tag(Row.alerts)
        if !model.needs.isEmpty {
          Section("Needs you") { ForEach(model.needs) { SidebarRow(session: $0).tag(Row.session($0.id)) } }
        }
        Section("Sessions") {
          ForEach((model.sessions ?? []).filter { !$0.waitsOnYou }) { SidebarRow(session: $0).tag(Row.session($0.id)) }
          if model.next != nil {
            Button("See More") { Task { await model.loadMore() } }.buttonStyle(.plain).underline()
          }
        }
      }
      .navigationSplitViewColumnWidth(min: 220, ideal: 280, max: 360)
      #if os(iOS)
        .navigationTitle("Humagen")
        .toolbar { NavigationLink { AccountView() } label: { Label("You", systemImage: "person.crop.circle") } }
      #endif
    } detail: {
      NavigationStack {
        switch model.place {
        case .session(let id): ConversationView(id: id).id(id)
        case .alerts: AlertsView().navigationTitle("Alerts")
        case .new, nil: HomeView()
        }
      }
    }
  }
}

private struct SidebarRow: View {
  let session: SessionSummary

  var body: some View {
    // The same columns as the places over it.
    Label {
      Text(session.title).lineLimit(1)
    } icon: {
      AgentMark(agent: session.agent, size: 20, live: session.status == .working)
    }
    .accessibilityElement(children: .combine)
    .accessibilityHint(Words.status(session.status))
  }
}
