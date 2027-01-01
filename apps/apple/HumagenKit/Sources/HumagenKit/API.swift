import Foundation

public enum APIError: Error, Equatable, Sendable {
  /// The sign-in ended, or there is none.
  case signedOut
  /// The server said no, in words for a person.
  case refused(status: Int, code: String, detail: String)
  /// Nothing answered.
  case unreachable
  /// It answered as no Humagen server does.
  case unreadable

  /// The line a person reads.
  public var line: String {
    switch self {
    case .signedOut: "Your sign-in ended. Sign in again."
    case .refused(_, _, let detail): detail.prefix(1).uppercased() + detail.dropFirst()
    case .unreachable: "The server did not answer. Check your connection."
    case .unreadable: "That address answered, but not as a Humagen server."
    }
  }
}

/// The routes the apps use, as one person.
public struct API: Sendable {
  public let server: Server
  let token: String?
  let session: URLSession

  public init(server: Server, token: String?) {
    self.init(server: server, token: token, configuration: .ephemeral)
  }

  init(server: Server, token: String?, configuration: URLSessionConfiguration) {
    self.server = server
    self.token = token
    // The token is the whole credential, and no answer is kept on disk.
    configuration.httpCookieStorage = nil
    configuration.urlCache = nil
    configuration.timeoutIntervalForRequest = 30
    session = URLSession(configuration: configuration, delegate: StayHere(), delegateQueue: nil)
  }

  // MARK: Signing in

  public enum SignInKind: Sendable, Equatable {
    /// Every request is the same person: a development server.
    case none
    case browser
    /// The server is from before the apps, and would not come back to one.
    case tooOld
  }

  /// How this server takes a person, asked before anything is opened.
  public func signInKind() async throws(APIError) -> SignInKind {
    do {
      _ = try await me()
      return .none
    } catch .signedOut {
      // The server says here whether it can sign an app in at all.
      let answer: [String: String] = try await get(SignIn(server: server).page)
      return answer["returns"] == "app" ? .browser : .tooOld
    }
  }

  /// Trades a sign-in's code, once, for the token the app keeps.
  public func trade(code: String, for signIn: SignIn) async throws(APIError) -> String {
    struct Traded: Decodable { let token: String }
    let traded: Traded = try await send(
      "POST", "auth/cli/token", body: ["code": code, "code_verifier": signIn.verifier])
    return traded.token
  }

  public func signOut() async throws(APIError) {
    _ = try await data(request("POST", "auth/logout", body: [String: String]()))
  }

  // MARK: Reading

  public func me() async throws(APIError) -> Me { try await get("api/v1/me") }

  public func agents() async throws(APIError) -> Agents { try await get("api/v1/agents") }

  /// How many sessions a page holds, and the most the server gives in one.
  public static let page = 50, most = 200

  /// The first `count` of the person's conversations, and never less than a
  /// page: a list a person has read further down, read again. Any of them may
  /// have moved, so none is kept from the last read.
  public func sessions(first count: Int) async throws(APIError) -> (sessions: [SessionSummary], next: String?) {
    var (all, next) = try await sessions(limit: min(max(count, Self.page), Self.most))
    while let after = next, all.count < count {
      let more = try await sessions(after: after, limit: min(count - all.count, Self.most))
      let here = Set(all.map(\.id))
      all += more.sessions.filter { !here.contains($0.id) }
      next = more.next
    }
    return (all, next)
  }

  /// A page of the person's conversations: what needs them, then the newest.
  public func sessions(
    after: String? = nil, limit: Int = API.page
  ) async throws(APIError) -> (sessions: [SessionSummary], next: String?) {
    var query = [
      URLQueryItem(name: "roots", value: "true"), URLQueryItem(name: "mine", value: "true"),
      URLQueryItem(name: "limit", value: String(limit)),
    ]
    if let after { query.append(URLQueryItem(name: "after", value: after)) }
    let page: SessionPage = try await get("api/v1/sessions", query)
    return (page.sessions, page.next.isEmpty ? nil : page.next)
  }

  public func session(_ id: String, before: String? = nil) async throws(APIError) -> Session {
    try await get("api/v1/sessions/\(id)", before.map { [URLQueryItem(name: "before", value: $0)] } ?? [])
  }

  /// A file sent with a message, by its place in the message from 0.
  public func file(_ index: Int, of message: String, in session: String) async throws(APIError) -> Data {
    try await data(
      request("GET", server.url.appending(path: "api/v1/sessions/\(session)/messages/\(message)/attachments/\(index)/content")))
  }

  public func alerts() async throws(APIError) -> [Alert] {
    let page: AlertPage = try await get(
      "api/v1/alerts",
      [URLQueryItem(name: "mine", value: "true"), URLQueryItem(name: "state", value: "open")])
    return page.alerts
  }

  /// What the person's own settings say to tell them now.
  public func deliveries() async throws(APIError) -> [Delivery] {
    let page: DeliveryPage = try await get("api/v1/me/notifications")
    return page.notifications
  }

  // MARK: Acting

  private struct Post: Encodable {
    let text: String
    let fresh: Bool?
    let uploads: [Upload]?
  }

  /// Starts a conversation. With no agent named in the text, the workspace's
  /// entry agent answers.
  public func start(_ text: String, uploads: [Upload] = []) async throws(APIError) -> Session {
    try await send(
      "POST", "api/v1/sessions",
      body: Post(text: text, fresh: true, uploads: uploads.isEmpty ? nil : uploads))
  }

  public func post(_ text: String, in session: String, uploads: [Upload] = []) async throws(APIError) {
    _ = try await data(
      request(
        "POST", "api/v1/sessions/\(session)/messages",
        body: Post(text: text, fresh: nil, uploads: uploads.isEmpty ? nil : uploads)))
  }

  public func stop(session: String) async throws(APIError) {
    _ = try await data(request("POST", "api/v1/sessions/\(session)/stop", body: [String: String]()))
  }

  public func retry(run: String) async throws(APIError) {
    _ = try await data(request("POST", "api/v1/runs/\(run)/retry", body: nil as String?))
  }

  public func answer(_ answer: Answer, question: String, run: String) async throws(APIError) {
    _ = try await data(
      request("POST", "api/v1/runs/\(run)/questions/\(question)/answer", body: answer.body))
  }

  public func settle(alert: String) async throws(APIError) {
    _ = try await data(request("POST", "api/v1/alerts/\(alert)/ack", body: nil as String?))
  }

  public func settle(delivery: String) async throws(APIError) {
    _ = try await data(request("POST", "api/v1/me/notifications/\(delivery)/ack", body: nil as String?))
  }

  // MARK: Requests

  private func get<T: Decodable>(_ path: String, _ query: [URLQueryItem] = []) async throws(APIError) -> T {
    let url = server.url.appending(path: path)
    return try await get(query.isEmpty ? url : url.appending(queryItems: query))
  }

  private func get<T: Decodable>(_ url: URL) async throws(APIError) -> T {
    try read(try await data(request("GET", url)))
  }

  private func send<T: Decodable>(_ method: String, _ path: String, body: some Encodable) async throws(APIError) -> T {
    try read(try await data(request(method, path, body: body)))
  }

  private func read<T: Decodable>(_ data: Data) throws(APIError) -> T {
    do { return try JSONDecoder.api.decode(T.self, from: data) } catch { throw .unreadable }
  }

  private func request(_ method: String, _ path: String, body: (some Encodable)?) throws(APIError) -> URLRequest {
    var request = request(method, server.url.appending(path: path))
    guard let body else { return request }
    guard let data = try? JSONEncoder().encode(body) else { throw .unreadable }
    request.httpBody = data
    request.setValue("application/json", forHTTPHeaderField: "Content-Type")
    return request
  }

  func request(_ method: String, _ url: URL) -> URLRequest {
    var request = URLRequest(url: url)
    request.httpMethod = method
    request.setValue("application/json", forHTTPHeaderField: "Accept")
    if let token { request.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
    return request
  }

  private func data(_ request: URLRequest) async throws(APIError) -> Data {
    let data: Data
    let response: URLResponse
    do { (data, response) = try await session.data(for: request) } catch { throw .unreachable }
    try Self.check(response, data)
    return data
  }

  static func check(_ response: URLResponse, _ data: Data) throws(APIError) {
    guard let http = response as? HTTPURLResponse else { throw .unreadable }
    if (200..<300).contains(http.statusCode) { return }
    if http.statusCode == 401 { throw .signedOut }
    struct Problem: Decodable { let detail, code: String? }
    guard let problem = try? JSONDecoder().decode(Problem.self, from: data), let detail = problem.detail
    else { throw .unreadable }
    throw .refused(status: http.statusCode, code: problem.code ?? "", detail: detail)
  }
}

/// Follows no redirect: the API makes none, and a token sent on would reach
/// another server.
private final class StayHere: NSObject, URLSessionTaskDelegate {
  func urlSession(
    _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
    newRequest request: URLRequest
  ) async -> URLRequest? { nil }
}
