import Foundation

// What the apps read of the API's answers, named as api/openapi.yaml names
// them. Each type holds only the fields a screen uses, and a word the server
// adds later reads as `other` and never fails a whole answer.

public struct Me: Decodable, Sendable, Equatable {
  public struct Principal: Decodable, Sendable, Equatable {
    public let subject: String
    public let tenant: String
    public let name: String?
  }
  public struct Readiness: Decodable, Sendable, Equatable {
    public let ok: Bool
  }
  public let principal: Principal
  public let handle: String?
  public let ready: Readiness?
  /// Everything they may do, such as `alerts:read`. Absent is nothing at all.
  public let permissions: [String]?

  public func may(_ permission: String) -> Bool { permissions?.contains(permission) ?? false }

  /// What to call the person.
  public var name: String { principal.name ?? handle ?? "You" }
}

public enum SessionStatus: String, Decodable, Sendable {
  case working, waiting, done, failed, stopped, other
  public init(from decoder: any Decoder) throws {
    self = Self(rawValue: try decoder.singleValueContainer().decode(String.self)) ?? .other
  }
}

public struct SessionSummary: Decodable, Sendable, Identifiable, Equatable {
  public struct Conversation: Decodable, Sendable, Equatable {
    public let last: String?
    public let waitingFor: String?
    public let waitingKind: String?
    public let waitingOnYou: Bool?
  }
  public let id: String
  public let agent: String
  public let title: String
  public let status: SessionStatus
  public let updatedAt: Date
  public let conversation: Conversation

  public var waitsOnYou: Bool { conversation.waitingOnYou ?? false }
}

struct SessionPage: Decodable {
  let sessions: [SessionSummary]
  let next: String
}

public struct Session: Decodable, Sendable, Equatable {
  public let id: String
  public let agent: String
  public let title: String
  public let status: SessionStatus
  public let messages: [Message]
  /// The cursor for the turns before the ones here. Empty at the start.
  public let next: String?
}

public struct Message: Decodable, Sendable, Identifiable, Equatable {
  public struct Author: Decodable, Sendable, Equatable {
    public let kind: String
    public let name: String
    public let display: String?
  }
  public struct Part: Decodable, Sendable, Equatable {
    public let type: String
    public let text: String?
  }
  public struct Ask: Decodable, Sendable, Equatable {
    public let question: String
    /// The reader may answer it.
    public let yours: Bool
  }
  /// The person's message, as they posted it.
  public struct Posted: Decodable, Sendable, Equatable {
    public let attachments: [Attachment]?
  }
  public struct Attachment: Decodable, Sendable, Equatable {
    public let name: String?
  }
  public let id: String
  public let author: Author
  public internal(set) var status: SessionStatus
  public let parts: [Part]
  public let at: Date
  public let run: Run?
  public let ask: Ask?
  public let message: Posted?

  public var isAgent: Bool { author.kind == "agent" }
  public var text: String { parts.compactMap { $0.type == "text" ? $0.text : nil }.joined(separator: "\n\n") }
}

public struct Run: Decodable, Sendable, Equatable {
  public let id: String
  public let agent: String
  public let status: String
  public let error: String?
  public let question: Question?
  public let questions: [Question]?

  /// Everything the run waits on a person for.
  public var open: [Question] {
    guard status == "parked" else { return [] }
    if let questions, !questions.isEmpty { return questions }
    return question.map { [$0] } ?? []
  }
}

public struct Question: Decodable, Sendable, Identifiable, Equatable {
  public struct Tool: Decodable, Sendable, Equatable {
    public let name: String
    public let arguments: JSONValue?
  }
  public let id: String
  /// `approval`, `choice`, `reply`, `delegation` or `hold`.
  public let kind: String
  public let prompt: String
  public let options: [String]?
  public let tool: Tool?

  public var asksApproval: Bool { kind == "approval" || kind == "hold" || kind == "delegation" }
}

public enum Answer: Sendable, Equatable {
  case approve, decline
  case choose(String)
  case reply(String)

  var body: [String: String] {
    switch self {
    case .approve: ["action": "approve"]
    case .decline: ["action": "deny"]
    case .choose(let choice): ["action": "choose", "choice": choice]
    case .reply(let text): ["action": "reply", "text": text]
    }
  }
}

public struct Alert: Decodable, Sendable, Identifiable, Equatable {
  public let id: String
  public let title: String
  public let body: String?
  public let priority: String?
  public let session: String?
  public let kind: String
  public let at: Date

  /// It is a question of an agent's, which its session answers.
  public var asks: Bool { kind == "approval" || kind == "clarification" }
}

struct AlertPage: Decodable { let alerts: [Alert] }

/// Updates the person's own settings say to tell them now.
public struct Delivery: Decodable, Sendable, Identifiable, Equatable {
  public struct Item: Decodable, Sendable, Equatable {
    public let kind: String
    public let subject: String
    public let thread: String?
  }
  public let id: String
  public let items: [Item]
}

struct DeliveryPage: Decodable { let notifications: [Delivery] }

public struct Agents: Decodable, Sendable, Equatable {
  public struct Revision: Decodable, Sendable, Equatable {
    public struct Spec: Decodable, Sendable, Equatable {
      public let name: String
      public let description: String?
    }
    public let spec: Spec
  }
  public struct Look: Decodable, Sendable, Equatable {
    public let displayName: String?
    /// The character it is drawn as. Empty is the one its name suggests.
    public let character: String?
  }
  public let agents: [Revision]
  /// Each agent's color, as a hue from 0 to 360.
  public let hues: [String: Double]
  public let looks: [String: Look]?
}

/// A file sent with a message.
public struct Upload: Encodable, Sendable, Equatable {
  public let name: String
  public let data: Data
  public init(name: String, data: Data) {
    self.name = name
    self.data = data
  }
  /// What one message may carry in all.
  public static let limit = 25 << 20
  public static let most = 5

  /// A text file's first lines, as many as its card shows. Nothing for any
  /// other kind.
  public var firstLines: String? {
    // A cut may fall inside a letter, so up to three bytes more are let go.
    let start = data.prefix(600)
    guard !start.isEmpty, !start.contains(0),
      let text = (0...3).lazy.compactMap({ String(data: start.dropLast($0), encoding: .utf8) }).first
    else { return nil }
    return text.split(separator: "\n", omittingEmptySubsequences: false).prefix(8).joined(separator: "\n")
  }
}

/// JSON of any shape: a tool's arguments.
public enum JSONValue: Decodable, Sendable, Equatable {
  case null, bool(Bool), number(Double), string(String), array([JSONValue]), object([String: JSONValue])

  public init(from decoder: any Decoder) throws {
    let box = try decoder.singleValueContainer()
    if box.decodeNil() {
      self = .null
    } else if let v = try? box.decode(Bool.self) {
      self = .bool(v)
    } else if let v = try? box.decode(Double.self) {
      self = .number(v)
    } else if let v = try? box.decode(String.self) {
      self = .string(v)
    } else if let v = try? box.decode([JSONValue].self) {
      self = .array(v)
    } else {
      // A dictionary keeps its keys as they came, which are the tool's own.
      self = .object(try box.decode([String: JSONValue].self))
    }
  }

  /// The value in words. A whole number has no decimal point.
  public var text: String {
    switch self {
    case .null: "none"
    case .bool(let v): v ? "yes" : "no"
    case .number(let v): v.formatted(.number.grouping(.never))
    case .string(let v): v
    case .array(let v): v.map(\.text).joined(separator: "\n")
    case .object(let v): v.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value.text)" }.joined(separator: "\n")
    }
  }

  /// An object's fields, short values first, so a path is read before a file's content.
  public var fields: [(name: String, value: String)] {
    guard case .object(let v) = self else { return [] }
    return v.map { (name: $0.key, value: $0.value.text) }
      .sorted { ($0.value.count, $0.name) < ($1.value.count, $1.name) }
  }
}
