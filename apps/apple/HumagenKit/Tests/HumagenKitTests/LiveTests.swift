import Foundation
import Testing

@testable import HumagenKit

/// The client against a real server: scripts/native/serve.mjs, named by
/// HUMAGEN_URL. Without one these are left out.
private let address = ProcessInfo.processInfo.environment["HUMAGEN_URL"]

@Suite(.enabled(if: address != nil), .timeLimit(.minutes(1))) struct LiveTests {
  let api: API

  init() throws { api = API(server: try Server(address ?? ""), token: nil) }

  private func follow(_ id: String, until done: (Transcript) -> Bool) async throws -> Transcript {
    var transcript = Transcript()
    for try await update in api.stream(session: id) {
      transcript.apply(update)
      if done(transcript) { return transcript }
    }
    return transcript
  }

  @Test func asksAndIsAnswered() async throws {
    #expect(try await api.signInKind() == .none)
    let session = try await api.start("@helper Did Dana see the email?")
    let done = try await follow(session.id) { $0.status == .done }
    #expect(done.messages.last.map(done.text) == "Dana approved the last draft this morning.")
    try await api.post("And the email after that?", in: session.id)
    let again = try await follow(session.id) { $0.status == .done && $0.messages.count == 4 }
    #expect(again.messages.count == 4)
    #expect(try await api.sessions().sessions.contains { $0.id == session.id })
  }

  @Test func approvesWhatAnAgentAsks() async throws {
    let session = try await api.start("@writer Write the release note for version 2.5")
    let waiting = try await follow(session.id) { $0.status == .waiting }
    let run = try #require(waiting.messages.last?.run)
    let question = try #require(run.open.first)
    try await api.answer(.approve, question: question.id, run: run.id)
    let done = try await follow(session.id) { $0.status == .done }
    #expect(done.messages.last.map(done.text)?.contains("release-note.md") == true)
  }

  @Test func stopsAndRetries() async throws {
    let slow = try await api.start("@helper Where are we with the launch? Take your time")
    _ = try await follow(slow.id) { t in t.messages.last.map { !t.text($0).isEmpty && $0.isAgent } ?? false }
    try await api.stop(session: slow.id)
    _ = try await follow(slow.id) { $0.status == .stopped }

    let failed = try await api.start("@helper A question that cannot be answered")
    let ended = try await follow(failed.id) { $0.status == .failed }
    try await api.retry(run: try #require(ended.messages.last?.run?.id))
  }

  @Test func saysWhatTheServerRefuses() async throws {
    await #expect(throws: APIError.self) { try await api.session("s_none") }
    let nowhere = API(server: try Server("127.0.0.1:9"), token: nil)
    await #expect(throws: APIError.unreachable) { try await nowhere.me() }
  }

  @Test func carriesAFile() async throws {
    let session = try await api.start(
      "@helper What does the email say?", uploads: [Upload(name: "notes.txt", data: Data("Prices on Friday.".utf8))])
    let done = try await follow(session.id) { $0.status == .done }
    let message = try #require(done.messages.first)
    #expect(message.message?.attachments?.first?.name == "notes.txt")
    #expect(try await api.file(0, of: message.id, in: session.id) == Data("Prices on Friday.".utf8))
  }
}
