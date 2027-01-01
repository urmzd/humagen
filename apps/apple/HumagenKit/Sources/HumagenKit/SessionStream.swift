import Foundation

/// One event of a run, as the session's stream sends it.
public struct RunEvent: Decodable, Sendable, Equatable {
  public let type: String
  public let run: String
  public let agent: String?
  /// The session the run belongs to: this one, or a child of it.
  public let session: String?
  public let time: Date
  public let seq: UInt64
  public let data: JSONValue?

  func string(_ name: String) -> String? {
    if case .object(let fields) = data, case .string(let text) = fields[name] { text } else { nil }
  }
  func bool(_ name: String) -> Bool {
    if case .object(let fields) = data, case .bool(let value) = fields[name] { value } else { false }
  }
}

public enum SessionUpdate: Sendable, Equatable {
  /// The session as it stands.
  case session(Session)
  /// The same, in place of every event before it.
  case reset(Session)
  case run(RunEvent)
  /// The stream dropped and is being opened again.
  case reconnecting
}

/// Server-sent events from bytes. `URLSession`'s own lines leave out the empty
/// ones, which are what ends an event.
struct EventParser {
  struct Event: Equatable {
    var id: String?
    var name = "message"
    var data = ""
  }
  private var line: [UInt8] = []
  private var event = Event()
  private var any = false

  mutating func take(_ byte: UInt8) -> Event? {
    guard byte == UInt8(ascii: "\n") else {
      line.append(byte)
      return nil
    }
    if line.last == UInt8(ascii: "\r") { line.removeLast() }
    let text = String(decoding: line, as: UTF8.self)
    line.removeAll(keepingCapacity: true)
    if text.isEmpty {
      defer { event = Event(); any = false }
      return any ? event : nil
    }
    let parts = text.split(separator: ":", maxSplits: 1, omittingEmptySubsequences: false)
    var value = parts.count > 1 ? parts[1] : ""
    if value.first == " " { value.removeFirst() }
    switch parts[0] {
    case "id": event.id = String(value)
    case "event": event.name = String(value)
    case "data":
      event.data += (any ? "\n" : "") + value
      any = true
    default: break
    }
    return nil
  }
}

extension APIError {
  /// Asking again gets the same answer.
  fileprivate var ends: Bool {
    switch self {
    case .signedOut: true
    case .refused(let status, _, _): (400..<500).contains(status) && status != 429
    case .unreachable, .unreadable: false
    }
  }
}

extension API {
  /// A session and everything that happens in it, until the caller stops
  /// reading. A dropped stream is opened again where it left off.
  public func stream(session id: String) -> AsyncThrowingStream<SessionUpdate, any Error> {
    AsyncThrowingStream { updates in
      let task = Task {
        var last: String?
        var wait = 1.0
        while !Task.isCancelled {
          do {
            try await read(session: id, after: last) { event in
              last = event.id ?? last
              wait = 1
              if let update = try Self.update(event) { updates.yield(update) }
            }
          } catch let error as APIError where error.ends {
            updates.finish(throwing: error)
            return
          } catch is CancellationError {
            break
          } catch {}
          if Task.isCancelled { break }
          updates.yield(.reconnecting)
          try? await Task.sleep(for: .seconds(wait))
          wait = min(wait * 2, 30)
        }
        updates.finish()
      }
      updates.onTermination = { _ in task.cancel() }
    }
  }

  private func read(session id: String, after last: String?, _ take: (EventParser.Event) throws -> Void) async throws {
    var request = request("GET", server.url.appending(path: "api/v1/sessions/\(id)/stream"))
    request.setValue("text/event-stream", forHTTPHeaderField: "Accept")
    // The server says it is there every few seconds, so silence is a drop.
    request.timeoutInterval = 60
    if let last { request.setValue(last, forHTTPHeaderField: "Last-Event-ID") }
    let (bytes, response) = try await session.bytes(for: request)
    if let http = response as? HTTPURLResponse, http.statusCode != 200 {
      var body = Data()
      for try await byte in bytes.prefix(64 << 10) { body.append(byte) }
      try Self.check(response, body)
    }
    var parser = EventParser()
    for try await byte in bytes {
      if let event = parser.take(byte) { try take(event) }
    }
  }

  static func update(_ event: EventParser.Event) throws -> SessionUpdate? {
    let data = Data(event.data.utf8)
    switch event.name {
    case "session": return .session(try JSONDecoder.api.decode(Session.self, from: data))
    case "session-reset": return .reset(try JSONDecoder.api.decode(Session.self, from: data))
    case "run": return .run(try JSONDecoder.api.decode(RunEvent.self, from: data))
    default: return nil
    }
  }
}
