import Foundation

/// What the apps say of what the API names. The words are the console's
/// (packages/components/src/copy.ts).
public enum Words {
  /// A handle as a person reads it: `release-notes` is `Release Notes`.
  public static func name(_ handle: String) -> String {
    handle.split(whereSeparator: { "-_ ".contains($0) })
      .map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: " ")
  }

  /// What an alert says. The server names agents and tools by their handles.
  public static func title(_ alert: Alert) -> String {
    if let asked = alert.title.wholeMatch(of: /(\S+) wants to run (\S+)/) {
      return wants(name(String(asked.1)), String(asked.2))
    }
    return alert.title.prefix(1).uppercased() + alert.title.dropFirst()
  }

  /// The line under it.
  public static func detail(_ alert: Alert) -> String {
    alert.kind == "run_failed" ? failure(alert.body) : alert.body ?? ""
  }

  /// What a tool is doing, while it does it.
  public static func doing(_ tool: String) -> String {
    switch tool {
    case "file_read", "file_list": "Reading files"
    case "file_write": "Writing a file"
    case "shell": "Running a command"
    case "web_search": "Searching the web"
    case "web_fetch": "Reading a web page"
    case "corpus_search": "Searching knowledge bases"
    default: "Using \(name(tool))"
    }
  }

  /// What a person is asked to allow.
  public static func ask(_ question: Question, agent: String) -> String {
    guard question.kind == "approval", let tool = question.tool else { return question.prompt }
    return wants(name(agent), tool.name)
  }

  private static func wants(_ who: String, _ tool: String) -> String {
    switch tool {
    case "file_write": "\(who) wants to write a file"
    case "shell": "\(who) wants to run a command"
    case "web_fetch": "\(who) wants to read a web page"
    default: "\(who) wants to use \(name(tool))"
    }
  }

  /// Why a run failed, in the last words of its error: what wraps them says
  /// which part of the server passed it on.
  public static func failure(_ error: String?) -> String {
    let lines = (error ?? "").split(separator: "\n")
    guard let line = lines.last(where: { !$0.allSatisfy(\.isWhitespace) }) else {
      return "It did not finish."
    }
    let inner = line.components(separatedBy: ": ").last?.trimmingCharacters(in: .whitespaces) ?? ""
    guard !inner.isEmpty else { return "It did not finish." }
    let said = String(inner.prefix(1).uppercased() + inner.dropFirst().prefix(200))
    return said.last.map { ".!?".contains($0) } == true ? said : said + "."
  }

  /// How long ago, as short as it goes.
  public static func ago(_ then: Date, now: Date = .now) -> String {
    let minutes = Int(now.timeIntervalSince(then) / 60)
    return switch minutes {
    case ..<1: "now"
    case ..<60: "\(minutes)m"
    case ..<1440: "\(minutes / 60)h"
    default: "\(minutes / 1440)d"
    }
  }

  /// What a session waits on the person for.
  public static func need(_ session: SessionSummary) -> String {
    session.conversation.waitingKind == "approval" ? "Needs approval" : "Needs an answer"
  }

  public static func status(_ status: SessionStatus) -> String {
    switch status {
    case .working: "Working"
    case .waiting: "Waiting"
    case .done: "Done"
    case .failed: "Failed"
    case .stopped: "Stopped"
    case .other: ""
    }
  }

  /// A hue for an agent the server has given none, as the console picks one.
  public static func hue(_ agent: String) -> Double {
    var hash = 186
    for unit in agent.utf16 { hash = (hash * 31 + Int(unit)) % 1_000_003 }
    return Double(hash % 12 * 30)
  }

  /// The character an agent's name suggests (packages/web/src/Mascot.tsx).
  public static func character(_ agent: String) -> String {
    let name = agent.lowercased()
    let has = { (words: [String]) in words.contains { name.contains($0) } }
    if name == "lead" || has(["orchestr"]) { return "spy" }
    if has(["research", "investig", "detect"]) { return "detective" }
    if has(["writ", "editor", "copy"]) { return "writer" }
    if has(["engineer", "dev", "build", "ops"]) { return "engineer" }
    if has(["analy", "data", "scien"]) { return "scientist" }
    if has(["qa", "review", "audit", "test"]) { return "inspector" }
    return "plain"
  }
}
