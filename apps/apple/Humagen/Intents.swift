import AppIntents
import HumagenKit

/// Asks from Siri, Shortcuts, Spotlight or the Action button.
struct AskHumagen: AppIntent {
  static let title: LocalizedStringResource = "Ask Humagen"
  static let description = IntentDescription("Sends a message to your agents and reads back the answer.")

  @Parameter(title: "Message", requestValueDialog: "What should we work on?")
  var message: String

  static var parameterSummary: some ParameterSummary { Summary("Ask Humagen \(\.$message)") }

  @MainActor
  func perform() async throws -> some IntentResult & ReturnsValue<String> & ProvidesDialog {
    let model = AppModel.shared
    await model.start()
    guard let api = model.api else { throw Unconnected() }
    let session = try await api.start(message)
    // The system gives an intent about 30 seconds. Work that takes longer
    // goes on, and its answer is in the app.
    let answer = try await Self.answer(api, session.id, within: .seconds(20))
    return .result(value: answer, dialog: "\(answer)")
  }

  private static func answer(_ api: API, _ id: String, within limit: Duration) async throws -> String {
    try await withThrowingTaskGroup(of: String?.self) { race in
      race.addTask {
        var transcript = Transcript()
        for try await update in api.stream(session: id) {
          transcript.apply(update)
          guard let last = transcript.messages.last, last.isAgent else { continue }
          switch transcript.session?.status {
          case .done: return transcript.text(last)
          case .waiting: return "It needs you to answer in Humagen before it goes on."
          case .failed: return Words.failure(last.run?.error)
          default: continue
          }
        }
        return nil
      }
      race.addTask {
        try await Task.sleep(for: limit)
        return nil
      }
      let first = try await race.next() ?? nil
      race.cancelAll()
      return first ?? "It is working on it. The answer will be in Humagen."
    }
  }
}

/// Says what waits on the person.
struct WhatNeedsMe: AppIntent {
  static let title: LocalizedStringResource = "What Needs Me"
  static let description = IntentDescription("Says which sessions and alerts wait on you.")

  @MainActor
  func perform() async throws -> some IntentResult & ReturnsValue<Int> & ProvidesDialog {
    let model = AppModel.shared
    await model.start()
    guard model.api != nil else { throw Unconnected() }
    await model.refresh()
    let names = model.needs.map(\.title) + (model.alerts ?? []).map { Words.sentence($0.title) }
    let said = names.isEmpty ? "Nothing needs you." : names.prefix(5).joined(separator: ". ") + "."
    return .result(value: names.count, dialog: "\(said)")
  }
}

struct Unconnected: Error, CustomLocalizedStringResourceConvertible {
  var localizedStringResource: LocalizedStringResource { "Open Humagen and connect it to your server first." }
}

struct HumagenShortcuts: AppShortcutsProvider {
  static var appShortcuts: [AppShortcut] {
    AppShortcut(
      intent: AskHumagen(), phrases: ["Ask \(.applicationName)", "Ask my agents in \(.applicationName)"],
      shortTitle: "Ask", systemImageName: "bubble.left")
    AppShortcut(
      intent: WhatNeedsMe(), phrases: ["What needs me in \(.applicationName)"],
      shortTitle: "What Needs Me", systemImageName: "bell")
  }
}
