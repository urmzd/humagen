import Foundation

@testable import HumagenKit

/// What a server answered, as scripts/native/record.mjs recorded it.
enum Fixture {
  static func data(_ name: String) throws -> Data {
    var root = URL(filePath: #filePath)
    while root.path != "/", !FileManager.default.fileExists(atPath: root.appending(path: "go.mod").path) {
      root.deleteLastPathComponent()
    }
    return try Data(contentsOf: root.appending(path: "testdata/native").appending(path: name))
  }

  static func read<T: Decodable>(_ name: String, as type: T.Type = T.self) throws -> T {
    try JSONDecoder.api.decode(T.self, from: data(name))
  }

  static func updates() throws -> [SessionUpdate] {
    var parser = EventParser()
    return try data("stream.txt").compactMap { parser.take($0) }.compactMap { try API.update($0) }
  }
}
