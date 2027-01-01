import Foundation
import Testing

@testable import HumagenKit

@Suite struct ServerTests {
  @Test(arguments: [
    ("humagen.example.com", "https://humagen.example.com"),
    (" https://Humagen.example.com/sessions/s_1 ", "https://humagen.example.com"),
    ("localhost:8080", "http://localhost:8080"),
    ("127.0.0.1:8181", "http://127.0.0.1:8181"),
    ("http://[::1]:8080", "http://[::1]:8080"),
  ])
  func readsAnAddress(typed: String, url: String) throws {
    #expect(try Server(typed).url.absoluteString == url)
  }

  @Test func refusesATokenInTheClear() {
    #expect(throws: Server.Invalid.insecure) { try Server("http://humagen.example.com") }
    #expect(throws: Server.Invalid.insecure) { try Server("http://127.0.0.1.evil.example") }
  }

  @Test(arguments: ["", "ftp://humagen.example.com", "https://", "https://me:pw@humagen.example.com"])
  func refusesWhatIsNoServer(typed: String) {
    #expect(throws: Server.Invalid.address) { try Server(typed) }
  }
}

@Suite struct SignInTests {
  let signIn: SignIn

  init() throws {
    signIn = SignIn(
      server: try Server("humagen.example.com"),
      verifier: "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk", state: "a-state-the-app-made")
  }

  @Test func asksWithADigestOfItsSecret() throws {
    let items = try #require(URLComponents(url: signIn.page, resolvingAgainstBaseURL: false)?.queryItems)
    // The pair RFC 7636 gives as its example.
    #expect(items.contains(URLQueryItem(name: "challenge", value: "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM")))
    #expect(items.contains(URLQueryItem(name: "app", value: "1")))
    #expect(!signIn.page.absoluteString.contains(signIn.verifier))
  }

  @Test func takesOnlyTheAnswerToItself() throws {
    let link = { (query: String) in URL(string: "humagen://signed-in?\(query)")! }
    #expect(try signIn.code(from: link("code=abc&state=a-state-the-app-made")) == "abc")
    #expect(throws: SignIn.Failure.mismatch) { try signIn.code(from: link("code=abc&state=another")) }
    #expect(throws: SignIn.Failure.mismatch) {
      try signIn.code(from: URL(string: "https://evil.example/signed-in?code=abc&state=a-state-the-app-made")!)
    }
    #expect(throws: SignIn.Failure.refused) {
      try signIn.code(from: link("error=refused&state=a-state-the-app-made"))
    }
  }

  @Test func makesASecretTheServerTakes() throws {
    let made = SignIn(server: signIn.server)
    #expect(made.state.wholeMatch(of: /[A-Za-z0-9_-]{16,128}/) != nil)
    #expect(made.verifier.count == 43)
    #expect(made.verifier != SignIn(server: signIn.server).verifier)
  }
}

@Suite struct AnswerTests {
  @Test func readsWhatTheServerAnswers() throws {
    let me = try Fixture.read("me.json", as: Me.self)
    #expect(me.name == "Developer")
    #expect(me.may("alerts:read") && !me.may("nothing:read"))
    let page = try Fixture.read("sessions.json", as: SessionPage.self)
    #expect(Set(page.sessions.map(\.status)) == [.done, .failed, .waiting])
    #expect(page.sessions.filter(\.waitsOnYou).map(\.agent) == ["writer"])
    let alerts = try Fixture.read("alerts.json", as: AlertPage.self).alerts
    #expect(Set(alerts.map(Words.title)) == ["Annual prices are missing", "Helper failed", "Writer wants to write a file"])
    #expect(alerts.filter(\.asks).count == 1)
    #expect(try !Fixture.read("notifications.json", as: DeliveryPage.self).notifications.isEmpty)
    #expect(try Fixture.read("agents.json", as: Agents.self).hues["writer"] == 120)
  }

  @Test func asksAPersonInWords() throws {
    let session = try Fixture.read("session-waiting.json", as: Session.self)
    let run = try #require(session.messages.last?.run)
    let question = try #require(run.open.first)
    #expect(session.messages.last?.ask?.yours == true)
    #expect(Words.ask(question, agent: run.agent) == "Writer wants to write a file")
    // The path is read first, and a name is shown as the tool has it.
    #expect(question.tool?.arguments?.fields.map(\.name) == ["path", "content"])
  }

  @Test func saysAFailureInItsLastWords() throws {
    let session = try Fixture.read("session-failed.json", as: Session.self)
    #expect(Words.failure(session.messages.last?.run?.error) == "The model refused this request.")
    #expect(Words.failure(nil) == "It did not finish.")
    #expect(Words.failure("timed out") == "Timed out.")
  }

  @Test func keepsAToolsOwnNames() throws {
    let value = try JSONDecoder.api.decode(JSONValue.self, from: Data(#"{"file_name":"a","on":true,"n":2}"#.utf8))
    #expect(value == .object(["file_name": .string("a"), "on": .bool(true), "n": .number(2)]))
    #expect(value.text == "file_name: a\nn: 2\non: yes")
  }

  @Test func showsATextFilesFirstLines() {
    let lines = { (data: Data) in Upload(name: "f", data: data).firstLines }
    #expect(lines(Data("plan,annual\nTeam,\n".utf8)) == "plan,annual\nTeam,\n")
    #expect(lines(Data(String(repeating: "é\n", count: 400).utf8)) == Array(repeating: "é", count: 8).joined(separator: "\n"))
    #expect(lines(Data(("x" + String(repeating: "é", count: 400)).utf8))?.count == 300)
    #expect(lines(Data([0x89, 0x50, 0x4E, 0x47, 0])) == nil)
    #expect(lines(Data()) == nil)
  }

  @Test(arguments: [
    ("2026-12-31T18:22:51.429779-06:00", 1_798_762_971.429779),
    ("2027-01-01T00:22:51.401077Z", 1_798_762_971.401077),
    ("2027-01-01T00:22:51Z", 1_798_762_971),
  ])
  func readsGosTimes(text: String, seconds: Double) throws {
    #expect(abs(try #require(Date(api: text)).timeIntervalSince1970 - seconds) < 0.001)
  }
}

/// A list read further down, against a server that pages as Humagen's does.
@Suite(.serialized) struct SessionListTests {
  /// Answers `/api/v1/sessions` from `order`.
  final class Paged: URLProtocol {
    nonisolated(unsafe) static var order: [String] = []
    nonisolated(unsafe) static var asked: [Int] = []

    override static func canInit(with request: URLRequest) -> Bool { true }
    override static func canonicalRequest(for request: URLRequest) -> URLRequest { request }
    override func stopLoading() {}
    override func startLoading() {
      let items = URLComponents(url: request.url!, resolvingAgainstBaseURL: false)?.queryItems ?? []
      let value = { (name: String) in items.first { $0.name == name }?.value }
      let limit = value("limit").flatMap { Int($0) } ?? 0
      Self.asked.append(limit)
      let start = value("after").flatMap { Self.order.firstIndex(of: $0) }.map { $0 + 1 } ?? 0
      let page = Self.order.dropFirst(start).prefix(limit)
      let rows = page.map {
        #"{"id":"\#($0)","agent":"a","title":"\#($0)","status":"done","updated_at":"2026-12-31T00:00:00Z","conversation":{}}"#
      }
      let next = page.last == Self.order.last ? "" : page.last ?? ""
      let status = (1...200).contains(limit) ? 200 : 400
      let response = HTTPURLResponse(url: request.url!, statusCode: status, httpVersion: nil, headerFields: nil)!
      client?.urlProtocol(self, didReceive: response, cacheStoragePolicy: .notAllowed)
      client?.urlProtocol(self, didLoad: Data(#"{"sessions":[\#(rows.joined(separator: ","))],"next":"\#(next)"}"#.utf8))
      client?.urlProtocolDidFinishLoading(self)
    }
  }

  let api: API

  init() throws {
    let configuration = URLSessionConfiguration.ephemeral
    configuration.protocolClasses = [Paged.self]
    api = API(server: try Server("humagen.example.com"), token: nil, configuration: configuration)
    Paged.order = (1...300).reversed().map { "s\($0)" }
    Paged.asked = []
  }

  @Test func losesNoSessionWhenOthersMoveAboveIt() async throws {
    #expect(try await api.sessions(first: 0).sessions.map(\.id) == Array(Paged.order.prefix(50)))
    // One is started, one waits on the person, and one is gone.
    Paged.order.insert("new", at: 0)
    Paged.order.insert(Paged.order.remove(at: 90), at: 0)
    Paged.order.removeAll { $0 == "s290" }
    let page = try await api.sessions(first: 100)
    #expect(page.sessions.map(\.id) == Array(Paged.order.prefix(100)))
    #expect(try await api.sessions(after: page.next).sessions.map(\.id) == Array(Paged.order[100..<150]))
  }

  @Test func readsALongListInAsFewPagesAsTheServerAllows() async throws {
    #expect(try await api.sessions(first: 250).sessions.map(\.id) == Array(Paged.order.prefix(250)))
    #expect(Paged.asked == [200, 50])
    let all = try await api.sessions(first: 900)
    #expect(all.sessions.map(\.id) == Paged.order)
    #expect(all.next == nil)
  }
}

@Suite struct TranscriptTests {
  @Test func foldsARecordedAnswer() throws {
    var transcript = Transcript()
    var said: [String] = []
    for update in try Fixture.updates() {
      transcript.apply(update)
      if let answer = transcript.messages.last, answer.isAgent { said.append(transcript.text(answer)) }
    }
    let whole = "Dana approved the last draft this morning."
    #expect(said.last == whole)
    #expect(Set(said).count > 2, "the answer must grow as it is said")
    #expect(said.allSatisfy { whole.hasPrefix($0) })
    #expect(transcript.working == false)
  }

  @Test func countsNoEventTwice() throws {
    let updates = try Fixture.updates()
    var once = Transcript(), twice = Transcript()
    for update in updates {
      once.apply(update)
      twice.apply(update)
      twice.apply(update)
    }
    #expect(once == twice)
  }

  @Test func startsOverWhenATryFails() throws {
    var transcript = Transcript()
    let event = { (seq: UInt64, type: String, data: JSONValue) in
      SessionUpdate.run(
        RunEvent(type: type, run: "r1", agent: "helper", session: "s", time: .now, seq: seq, data: data))
    }
    transcript.apply(.session(working))
    transcript.apply(event(1, "run.delta.text.v1", .object(["text": .string("Half an")])))
    transcript.apply(event(2, "run.failed.v1", .object(["error": .string("dropped")])))
    transcript.apply(event(3, "run.delta.tool.call.v1", .object(["name": .string("web_search")])))
    #expect(transcript.live(transcript.messages[0])?.tool == "web_search")
    transcript.apply(event(4, "run.delta.text.v1", .object(["text": .string("A whole answer")])))
    #expect(transcript.text(transcript.messages[0]) == "A whole answer")
    #expect(transcript.live(transcript.messages[0])?.tool == nil)
  }

  /// The server sends no snapshot when a run starts, only what the run does.
  @Test func showsARunBeforeASnapshotHasIt() throws {
    let said = JSONValue.object(["text": .string("On it")])
    let event = { (run: String, session: String) in
      SessionUpdate.run(
        RunEvent(
          type: "run.delta.text.v1", run: run, agent: "writer", session: session, time: .now, seq: 1, data: said))
    }
    var transcript = Transcript()
    transcript.apply(.session(working))
    transcript.apply(event("r2", "s"))
    #expect(transcript.messages.map(\.id) == ["r1", "r2"])
    #expect(transcript.messages.last?.author.name == "writer")
    #expect(transcript.messages.last.map(transcript.text) == "On it")
    // A child session's run is read there.
    transcript.apply(event("r3", "child"))
    #expect(transcript.messages.map(\.id) == ["r1", "r2"])
  }

  /// The server reads a session and its turns one after the other.
  @Test func worksUntilItsLastTurnIsOver() {
    var transcript = Transcript()
    transcript.apply(.session(session("done")))
    #expect(transcript.status == .working)
    transcript.apply(
      .run(
        RunEvent(
          type: "run.completed.v1", run: "r1", agent: "helper", session: "s", time: .now, seq: 9,
          data: .object(["text": .string("All done")]))))
    #expect(transcript.status == .done)
    #expect(transcript.messages.map(transcript.text) == ["All done"])
  }

  private var working: Session { session("working") }

  private func session(_ status: String) -> Session {
    let json = """
      {"id":"s","agent":"helper","title":"t","status":"\(status)","messages":[{"id":"r1","author":{"kind":"agent","name":"helper"},
      "status":"working","parts":[{"type":"text"}],"at":"2027-01-01T00:00:00Z","run":{"id":"r1","agent":"helper","status":"running"}}]}
      """
    return try! JSONDecoder.api.decode(Session.self, from: Data(json.utf8))
  }
}

@Suite struct EventParserTests {
  @Test func readsEventsAndPassesOverTheRest() {
    var parser = EventParser()
    let text = ": keep-alive\n\nid: 7\nevent: run\ndata: {\"a\":\ndata: 1}\r\n\r\ndata: é\n\ndata: unfinished"
    let events = Array(text.utf8).compactMap { parser.take($0) }
    #expect(events.map(\.data) == ["{\"a\":\n1}", "é"])
    #expect(events.map(\.name) == ["run", "message"])
    #expect(events.first?.id == "7")
  }
}

@Suite struct PlaceTests {
  @Test func opensOnlyItsOwnPlaces() {
    for place in [Place.session("s_12ab"), .new("Write & send 50%"), .alerts] {
      #expect(Place(place.link) == place)
    }
    #expect(Place(URL(string: "humagen://session/a%2Fb")!) == nil)
    #expect(Place(URL(string: "humagen://signed-in?code=x")!) == nil)
    #expect(Place(URL(string: "https://session/s_1")!) == nil)
  }
}

@Suite struct MarkdownTests {
  @Test func readsAnAnswersBlocks() {
    let text = """
      ## Left to do

      The launch is **on track**.
      Two lines are one paragraph.

      1. First
         goes on
      - Second
        - Nested

      > Quoted

      | Page | State |
      |------|:-----:|
      | Pricing | Draft |

      ---
      ```sh
      make release

      # not a heading
      ```
      """
    #expect(
      Markdown.blocks(text) == [
        .heading(level: 2, "Left to do"),
        .paragraph("The launch is **on track**.\nTwo lines are one paragraph."),
        .item(mark: "1.", depth: 0, "First\ngoes on"),
        .item(mark: "•", depth: 0, "Second"),
        .item(mark: "•", depth: 1, "Nested"),
        .quote("Quoted"),
        .table([["Page", "State"], ["Pricing", "Draft"]]),
        .rule,
        .code("make release\n\n# not a heading"),
      ])
  }

  @Test func readsAnAnswerStillBeingWritten() {
    #expect(Markdown.blocks("Run this:\n```sh\nmake") == [.paragraph("Run this:"), .code("make")])
    #expect(Markdown.blocks("") == [])
  }
}

@Suite struct AgentColorTests {
  @Test func isTheConsolesAccent() {
    let red = AgentColor(hue: 27, dark: false)
    #expect([red.red, red.green, red.blue].map { ($0 * 255).rounded() } == [176, 43, 39])
  }
}
