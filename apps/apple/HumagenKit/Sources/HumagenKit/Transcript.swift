import Foundation

/// A conversation as it is read: the session the server last sent, with what
/// its runs have said since.
public struct Transcript: Sendable, Equatable {
  /// What a run that is not over has said on the stream.
  public struct Live: Sendable, Equatable {
    public var text = ""
    /// The tool it is using now.
    public var tool: String?
    var seq: UInt64 = 0
    /// Whose run it is, once an event of this session has said.
    var agent: String?
    var began = Date.distantPast
    /// How its own last event says it ended.
    var ended: SessionStatus?
  }

  public private(set) var session: Session?
  public private(set) var earlier: [Message] = []
  public private(set) var next: String?
  private var live: [String: Live] = [:]

  public init() {}

  public var messages: [Message] {
    settled.map { message in
      guard message.status == .working, let ended = live(message)?.ended else { return message }
      var over = message
      over.status = ended
      return over
    } + begun
  }

  /// Where the conversation stands. The server reads a session and its turns
  /// one after the other, so for a moment it can call a session done whose last
  /// turn still works. What a turn says of itself comes first.
  public var status: SessionStatus? {
    messages.contains { $0.status == .working } ? .working : session?.status
  }

  /// Something is working that a person may stop.
  public var working: Bool { status == .working }

  private var settled: [Message] { earlier + (session?.messages ?? []) }

  /// Runs the server has told of by what they do and not yet in a snapshot:
  /// it sends none when a run starts.
  private var begun: [Message] {
    let here = Set(settled.compactMap { $0.run?.id })
    return live.filter { !here.contains($0.key) && $0.value.agent != nil }
      .sorted { ($0.value.began, $0.key) < ($1.value.began, $1.key) }
      .map { id, run in
        let agent = run.agent ?? ""
        return Message(
          id: id, author: .init(kind: "agent", name: agent, display: nil), status: run.ended ?? .working,
          parts: [], at: run.began,
          run: Run(id: id, agent: agent, status: "running", error: nil, question: nil, questions: nil),
          ask: nil, message: nil)
      }
  }

  public func live(_ message: Message) -> Live? { message.run.flatMap { live[$0.id] } }

  /// The words of a message, as they stand.
  public func text(_ message: Message) -> String {
    let settled = message.text
    return settled.isEmpty ? live(message)?.text ?? "" : settled
  }

  public mutating func apply(_ update: SessionUpdate) {
    switch update {
    case .session(let session): settle(session)
    case .reset(let session):
      live = [:]
      settle(session)
    case .run(let event): take(event)
    case .reconnecting: break
    }
  }

  /// Puts an earlier page before what is here.
  public mutating func prepend(_ page: Session) {
    let here = Set(messages.map(\.id))
    earlier = page.messages.filter { !here.contains($0.id) } + earlier
    next = page.next
  }

  private mutating func settle(_ new: Session) {
    if session == nil { next = new.next }
    // A longer conversation pushes its first turns out of the newest page.
    // They are kept, so nothing a person was reading goes away.
    if let old = session {
      let here = Set(new.messages.map(\.id)).union(earlier.map(\.id))
      earlier += old.messages.filter { !here.contains($0.id) }
    }
    session = new
    for message in new.messages where message.status.over {
      if let run = message.run { live[run.id] = nil }
    }
  }

  private mutating func take(_ event: RunEvent) {
    // The ledger says when a run is over. A stream opened late tells an ended
    // run's events again, and they say nothing new.
    if settled.contains(where: { $0.run?.id == event.run && $0.status.over }) { return }
    var run = live[event.run] ?? Live()
    guard event.seq > run.seq else { return }
    run.seq = event.seq
    if run.agent == nil, event.session == session?.id {
      run.agent = event.agent
      run.began = event.time
    }
    run.ended =
      switch event.type {
      case "run.completed.v1": .done
      case "run.stopped.v1": .stopped
      case "run.failed.v1" where event.bool("terminal"): .failed
      default: nil
      }
    switch event.type {
    case "run.accepted.v1":
      run.text = ""
      run.tool = nil
    case "run.delta.text.v1":
      run.text += event.string("text") ?? ""
      run.tool = nil
    case "run.delta.tool.call.v1": run.tool = event.string("name")
    case "run.delta.tool.done.v1", "run.parked.v1": run.tool = nil
    case "run.completed.v1":
      run.text = event.string("text") ?? run.text
      run.tool = nil
    case "run.failed.v1":
      run.tool = nil
      // The next try starts its answer over.
      if !event.bool("terminal") { run.text = "" }
    default: break
    }
    live[event.run] = run
  }
}

extension SessionStatus {
  var over: Bool { self == .done || self == .failed || self == .stopped }
}
