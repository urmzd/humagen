import Foundation

extension JSONDecoder {
  /// Reads the API's answers. Its times carry as many digits of a second as
  /// Go had, and an offset or `Z`.
  static var api: JSONDecoder {
    let decoder = JSONDecoder()
    decoder.keyDecodingStrategy = .convertFromSnakeCase
    decoder.dateDecodingStrategy = .custom { decoder in
      let box = try decoder.singleValueContainer()
      let text = try box.decode(String.self)
      guard let date = Date(api: text) else {
        throw DecodingError.dataCorruptedError(in: box, debugDescription: "not a time: \(text)")
      }
      return date
    }
    return decoder
  }
}

extension Date {
  init?(api text: String) {
    var whole = text
    var fraction = 0.0
    if let dot = text.firstIndex(of: "."),
      let end = text[text.index(after: dot)...].firstIndex(where: { !$0.isNumber })
    {
      fraction = Double("0" + text[dot..<end]) ?? 0
      whole.removeSubrange(dot..<end)
    }
    guard let date = try? Date(whole, strategy: .iso8601) else { return nil }
    self = date.addingTimeInterval(fraction)
  }
}
