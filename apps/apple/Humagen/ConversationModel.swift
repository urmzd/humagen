import HumagenKit
import SwiftUI

/// One conversation on screen: what it says now, and what a person does in it.
@MainActor @Observable
final class ConversationModel {
  let id: String
  private(set) var transcript = Transcript()
  private(set) var problem: String?
  private(set) var reconnecting = false
  /// Sent and not yet on the stream, so a message is seen the moment it is sent.
  private(set) var sending: String?
  /// What a person is doing now, by the id it is done to, so it is done once.
  private(set) var busy: Set<String> = []

  private let app: AppModel
  init(id: String, app: AppModel) {
    self.id = id
    self.app = app
  }

  var title: String { transcript.session?.title ?? app.sessions?.first { $0.id == id }?.title ?? "" }
  var agent: String? { transcript.session?.agent }
  var canStop: Bool { transcript.session?.status == .working && !busy.contains(id) }

  /// Follows the session for as long as it is on screen.
  func follow() async {
    guard let api = app.api else { return }
    do {
      for try await update in api.stream(session: id) {
        reconnecting = update == .reconnecting
        transcript.apply(update)
        if !reconnecting { problem = nil }
        if sending != nil, case .session = update { sending = nil }
      }
    } catch let error as APIError {
      problem = app.fail(error)
    } catch { problem = APIError.unreachable.line }
  }

  func loadEarlier() async {
    guard let api = app.api, let before = transcript.next, !before.isEmpty else { return }
    await act("earlier") { transcript.prepend(try await api.session(id, before: before)) }
  }

  /// Sends a message, and says why when it was not sent.
  func send(_ text: String, _ files: [Upload]) async -> String? {
    guard let api = app.api else { return nil }
    sending = text
    do throws(APIError) {
      try await api.post(text, in: id, uploads: files)
      return nil
    } catch {
      sending = nil
      return app.fail(error)
    }
  }

  func stop() async {
    guard let api = app.api else { return }
    await act(id) { try await api.stop(session: id) }
  }

  func retry(_ run: Run) async {
    guard let api = app.api else { return }
    await act(run.id) { try await api.retry(run: run.id) }
  }

  func answer(_ answer: Answer, _ question: Question, run: Run) async {
    guard let api = app.api else { return }
    await act(question.id) { try await api.answer(answer, question: question.id, run: run.id) }
    await app.refresh()
  }

  private func act(_ key: String, _ work: () async throws -> Void) async {
    guard busy.insert(key).inserted else { return }
    defer { busy.remove(key) }
    do {
      try await work()
      problem = nil
    } catch let error as APIError { problem = app.fail(error) } catch { problem = APIError.unreachable.line }
  }
}
