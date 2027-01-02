import CryptoKit
import Foundation

/// One sign-in, from the page it opens to the code it is answered with. The
/// server signs the person in itself and opens the app at `humagen://signed-in`.
/// Another app may claim that link, so the code is worth nothing without
/// `verifier`, which never goes through the browser.
public struct SignIn: Sendable {
  public static let scheme = "humagen"

  public let server: Server
  public let verifier: String
  let state: String

  public enum Failure: Error, Equatable {
    /// The person, or their provider, said no.
    case refused
    /// The provider knows them and this workspace does not take them.
    case outsider
    case unavailable
    /// The answer is not to this sign-in.
    case mismatch
  }

  public init(server: Server) {
    self.init(server: server, verifier: Self.random(32), state: Self.random(24))
  }

  init(server: Server, verifier: String, state: String) {
    self.server = server
    self.verifier = verifier
    self.state = state
  }

  /// The page that asks the person, and then signs them in.
  public var page: URL {
    let challenge = Self.base64URL(Data(SHA256.hash(data: Data(verifier.utf8))))
    return server.url.appending(path: "auth/cli").appending(queryItems: [
      URLQueryItem(name: "challenge", value: challenge),
      URLQueryItem(name: "state", value: state),
      URLQueryItem(name: "app", value: "1"),
    ])
  }

  /// The code in the link the app was opened at.
  public func code(from link: URL) throws(Failure) -> String {
    let items = URLComponents(url: link, resolvingAgainstBaseURL: false)?.queryItems ?? []
    let value = { (name: String) in items.first { $0.name == name }?.value }
    guard link.scheme == Self.scheme, link.host() == "signed-in", value("state") == state else {
      throw .mismatch
    }
    if let code = value("code"), !code.isEmpty { return code }
    switch value("error") {
    case "refused", "unverified": throw .refused
    case "outsider": throw .outsider
    default: throw .unavailable
    }
  }

  private static func random(_ count: Int) -> String {
    var generator = SystemRandomNumberGenerator()
    return base64URL(Data((0..<count).map { _ in UInt8.random(in: 0...255, using: &generator) }))
  }

  static func base64URL(_ data: Data) -> String {
    data.base64EncodedString()
      .replacingOccurrences(of: "+", with: "-")
      .replacingOccurrences(of: "/", with: "_")
      .replacingOccurrences(of: "=", with: "")
  }
}
