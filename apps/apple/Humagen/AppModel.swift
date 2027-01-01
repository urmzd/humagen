import HumagenKit
import SwiftUI

#if os(iOS)
  import BackgroundTasks
#endif

/// What the app knows: the server, the person, and what waits on them. One
/// for the process, since a Siri request and a notification act outside any
/// window.
@MainActor @Observable
final class AppModel {
  static let shared = AppModel()
  nonisolated static let refreshTask = "com.withhumagen.app.refresh"

  enum Phase { case starting, connect, ready }

  private(set) var phase = Phase.starting
  private(set) var server: Server?
  private(set) var api: API?
  private(set) var me: Me?
  private(set) var agents: Agents?
  private(set) var sessions: [SessionSummary]?
  private(set) var next: String?
  private(set) var alerts: [HumagenKit.Alert]?
  /// Why the lists are not up to date, in words.
  private(set) var problem: String?
  /// Why the person is asked to connect again.
  private(set) var ended: String?

  /// Where the window is. Nothing is a new session.
  var place: Place?
  /// What a new session's box starts with.
  var draft = ""
  /// The conversation on screen, for the Mac's menus.
  var conversation: ConversationModel?
  var front = true {
    didSet {
      guard front != oldValue else { return }
      if front { Task { await refresh() } }
      #if os(iOS)
        front ? stopStaying() : stay()
      #endif
    }
  }

  private let tokens = TokenStore()
  private let notifier = Notifier()
  private var polling: Task<Void, Never>?

  /// What waits on the person: questions first, then alerts on sessions.
  var waiting: Int { needs.count + (alerts?.count ?? 0) }
  var needs: [SessionSummary] { sessions?.filter(\.waitsOnYou) ?? [] }

  // MARK: Connecting

  func start() async {
    guard phase == .starting else { return }
    guard let typed = UserDefaults.standard.string(forKey: "server"), let server = try? Server(typed) else {
      phase = .connect
      return
    }
    begin(server, token: tokens.token(for: server))
    #if DEBUG
      // Where a launch that only takes pictures starts (scripts/native).
      if let link = UserDefaults.standard.string(forKey: "place").flatMap(URL.init(string:)) { open(link) }
    #endif
  }

  /// Keeps the server and its token, and opens the work.
  func connect(_ server: Server, token: String?) throws(ConnectProblem) {
    if let token, !tokens.keep(token, for: server) { throw .keychain }
    UserDefaults.standard.set(server.url.absoluteString, forKey: "server")
    begin(server, token: token)
  }

  enum ConnectProblem: Error { case keychain }

  private func begin(_ server: Server, token: String?) {
    self.server = server
    api = API(server: server, token: token)
    ended = nil
    phase = .ready
    polling?.cancel()
    polling = Task { [weak self] in
      while !Task.isCancelled {
        await self?.refresh()
        try? await Task.sleep(for: .seconds(self?.front == true ? 10 : Self.away))
      }
    }
  }

  func signOut() async {
    try? await api?.signOut()
    leave(nil)
    UserDefaults.standard.removeObject(forKey: "server")
    server = nil
  }

  private func leave(_ why: String?) {
    polling?.cancel()
    if let server { tokens.forget(server) }
    notifier.clear()
    (api, me, agents, sessions, alerts, next) = (nil, nil, nil, nil, nil, nil)
    (place, conversation, problem, draft) = (nil, nil, nil, "")
    ended = why
    phase = .connect
  }

  /// Says what went wrong, and asks the person to sign in when that is it.
  func fail(_ error: APIError) -> String {
    if error == .signedOut { leave(error.line) }
    return error.line
  }

  // MARK: Reading

  func refresh() async {
    guard let api else { return }
    do throws(APIError) {
      let who = if let me { me } else { try await api.me() }
      me = who
      // A read a person's role does not allow is left out, so it stops no other.
      if agents == nil, who.may("agents:read") { agents = try await api.agents() }
      let page = try await api.sessions()
      let waiting = who.may("alerts:read") ? try await api.alerts() : []
      guard self.api?.server == api.server else { return }
      // Pages a person asked for stay under the newest one.
      let fresh = Set(page.sessions.map(\.id))
      let older = (sessions ?? []).dropFirst(page.sessions.count).filter { !fresh.contains($0.id) }
      if older.isEmpty { next = page.next }
      sessions = page.sessions + older
      // A question already under "Needs you" is not said again as an alert.
      let asked = Set(needs.map(\.id))
      alerts = waiting.filter { alert in
        guard let session = alert.session, alert.priority != "low" else { return false }
        return !alert.asks || !asked.contains(session)
      }
      problem = nil
      await notifier.show(try await api.deliveries(), waiting: self.waiting, quiet: front)
    } catch {
      problem = fail(error)
    }
  }

  func loadMore() async {
    guard let api, let cursor = next else { return }
    do throws(APIError) {
      let page = try await api.sessions(after: cursor)
      let here = Set((sessions ?? []).map(\.id))
      sessions = (sessions ?? []) + page.sessions.filter { !here.contains($0.id) }
      next = page.next
    } catch { problem = fail(error) }
  }

  func settle(_ alert: HumagenKit.Alert) async {
    guard let api else { return }
    do throws(APIError) {
      try await api.settle(alert: alert.id)
      alerts?.removeAll { $0.id == alert.id }
    } catch { problem = fail(error) }
  }

  // MARK: Going places

  func go(_ place: Place) {
    if case .new(let text) = place {
      draft = text
      self.place = nil
    } else {
      self.place = place
    }
  }

  func open(_ link: URL) { if let place = Place(link) { go(place) } }

  /// Asks for what the person must allow, in answer to them turning it on.
  func allowNotifications() async -> Bool { await notifier.ask() }

  // MARK: Agents

  func hue(_ agent: String) -> Double { agents?.hues[agent] ?? Words.hue(agent) }
  func character(_ agent: String) -> String {
    let kept = agents?.looks?[agent]?.character ?? ""
    return kept.isEmpty ? Words.character(agent) : kept
  }
  func name(_ agent: String) -> String {
    let kept = agents?.looks?[agent]?.displayName ?? ""
    return kept.isEmpty ? Words.name(agent) : kept
  }

  #if os(macOS)
    /// How often, in seconds, an app that is not in front reads what changed.
    private static let away = 30
  #else
    private static let away = 5
    private var staying = UIBackgroundTaskIdentifier.invalid

    /// The system lets an app that leaves the screen run on for about 30
    /// seconds, if it asks. An agent often asks for an approval within them.
    private func stay() {
      staying = UIApplication.shared.beginBackgroundTask { [weak self] in self?.stopStaying() }
    }

    private func stopStaying() {
      guard staying != .invalid else { return }
      UIApplication.shared.endBackgroundTask(staying)
      staying = .invalid
    }

    /// Asks the system for a turn while the app is away. It decides when.
    func scheduleRefresh() {
      let request = BGAppRefreshTaskRequest(identifier: Self.refreshTask)
      request.earliestBeginDate = Date(timeIntervalSinceNow: 15 * 60)
      try? BGTaskScheduler.shared.submit(request)
    }
  #endif
}
