import Foundation

/// Where a link opens the app: `humagen://session/<id>`, `humagen://new?text=…`
/// or `humagen://alerts`.
public enum Place: Hashable, Sendable {
  case session(String)
  case new(String)
  case alerts

  public init?(_ link: URL) {
    guard link.scheme == SignIn.scheme else { return nil }
    switch link.host() {
    case "session":
      let id = link.lastPathComponent
      guard id.wholeMatch(of: /[A-Za-z0-9_-]{1,200}/) != nil else { return nil }
      self = .session(id)
    case "new":
      let items = URLComponents(url: link, resolvingAgainstBaseURL: false)?.queryItems
      self = .new(items?.first { $0.name == "text" }?.value ?? "")
    case "alerts": self = .alerts
    default: return nil
    }
  }

  public var link: URL {
    switch self {
    case .session(let id): URL(string: "humagen://session/\(id)")!
    case .new(let text): URL(string: "humagen://new")!.appending(queryItems: [URLQueryItem(name: "text", value: text)])
    case .alerts: URL(string: "humagen://alerts")!
    }
  }
}
