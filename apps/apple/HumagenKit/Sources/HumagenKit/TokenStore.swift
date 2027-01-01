import Foundation
import Security

/// The person's token for each server, in the keychain and nowhere else.
public struct TokenStore: Sendable {
  let service: String
  public init(service: String = "com.withhumagen.app") { self.service = service }

  private func item(_ server: Server) -> [CFString: Any] {
    [kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: server.url.absoluteString]
  }

  public func token(for server: Server) -> String? {
    var query = item(server)
    query[kSecReturnData] = true
    var found: CFTypeRef?
    guard SecItemCopyMatching(query as CFDictionary, &found) == errSecSuccess, let data = found as? Data
    else { return nil }
    return String(decoding: data, as: UTF8.self)
  }

  /// Keeps a token, or says it could not: it is never written anywhere else.
  public func keep(_ token: String, for server: Server) -> Bool {
    forget(server)
    var query = item(server)
    query[kSecValueData] = Data(token.utf8)
    // Updates are read while the phone is locked, and a backup carries nothing.
    query[kSecAttrAccessible] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
    return SecItemAdd(query as CFDictionary, nil) == errSecSuccess
  }

  public func forget(_ server: Server) { SecItemDelete(item(server) as CFDictionary) }
}
