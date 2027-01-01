import Foundation

/// The Humagen server an app talks to.
public struct Server: Hashable, Codable, Sendable {
  public let url: URL

  public enum Invalid: Error, Equatable {
    /// Not an address of a server.
    case address
    /// An `http` address that is not this computer. A token would cross the
    /// network in the clear.
    case insecure
  }

  /// Reads what a person types: `humagen.example.com`, or a whole address.
  public init(_ typed: String) throws(Invalid) {
    var text = typed.trimmingCharacters(in: .whitespacesAndNewlines)
    guard !text.isEmpty else { throw .address }
    if !text.contains("://") {
      let host = text.split(separator: "/").first.map(String.init) ?? text
      text = (Self.isLoopback(Self.hostOnly(host)) ? "http://" : "https://") + text
    }
    guard let parts = URLComponents(string: text), let scheme = parts.scheme?.lowercased(),
      let host = parts.host, !host.isEmpty, parts.user == nil, parts.password == nil,
      scheme == "https" || scheme == "http"
    else { throw .address }
    guard scheme == "https" || Self.isLoopback(host) else { throw .insecure }
    var root = URLComponents()
    root.scheme = scheme
    root.host = host.lowercased()
    root.port = parts.port
    guard let url = root.url else { throw .address }
    self.url = url
  }

  /// The host, as a person reads it.
  public var name: String {
    let host = url.host() ?? url.absoluteString
    return url.port.map { "\(host):\($0)" } ?? host
  }

  /// Where the console shows a session.
  public func console(session: String) -> URL {
    url.appending(path: "sessions").appending(path: session)
  }

  static func isLoopback(_ host: String) -> Bool {
    ["localhost", "127.0.0.1", "[::1]", "::1"].contains(host.lowercased())
  }

  private static func hostOnly(_ text: String) -> String {
    if text.hasPrefix("["), let end = text.firstIndex(of: "]") { return String(text[...end]) }
    return String(text.prefix { $0 != ":" })
  }
}
