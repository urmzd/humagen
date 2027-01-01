import Foundation

/// An answer's Markdown as blocks, each drawn by one view. Words inside a
/// block keep their own marks (`**bold**`, links), which the platform reads.
public enum Markdown {
  public enum Block: Equatable, Sendable {
    case heading(level: Int, String)
    case paragraph(String)
    /// `mark` is `•` or the item's number, and `depth` how far it is nested.
    case item(mark: String, depth: Int, String)
    case code(String)
    case quote(String)
    case table([[String]])
    case rule
  }

  public static func blocks(_ text: String) -> [Block] {
    var out: [Block] = []
    var words: [String] = []
    func flush() {
      if !words.isEmpty { out.append(.paragraph(words.joined(separator: "\n"))) }
      words = []
    }
    var lines = text.replacingOccurrences(of: "\r\n", with: "\n").components(separatedBy: "\n")[...]
    while let line = lines.popFirst() {
      let bare = line.trimmingCharacters(in: .whitespaces)
      if bare.hasPrefix("```") || bare.hasPrefix("~~~") {
        flush()
        let fence = String(bare.prefix(3))
        var code: [String] = []
        // A fence still being written runs to the end.
        while let next = lines.popFirst(), !next.trimmingCharacters(in: .whitespaces).hasPrefix(fence) {
          code.append(next)
        }
        out.append(.code(code.joined(separator: "\n")))
      } else if bare.isEmpty {
        flush()
      } else if let heading = bare.wholeMatch(of: /(#{1,6})\s+(.*?)\s*#*/) {
        flush()
        out.append(.heading(level: heading.1.count, String(heading.2)))
      } else if bare.wholeMatch(of: /(-{3,}|\*{3,}|_{3,})/) != nil {
        flush()
        out.append(.rule)
      } else if let item = bare.wholeMatch(of: /([-*+]|\d{1,4}[.)])\s+(.*)/) {
        flush()
        let indent = line.prefix { $0 == " " || $0 == "\t" }.reduce(0) { $0 + ($1 == "\t" ? 4 : 1) }
        let mark = item.1.first?.isNumber == true ? "\(item.1.dropLast())." : "•"
        out.append(.item(mark: mark, depth: min(indent / 2, 4), String(item.2)))
      } else if bare.hasPrefix(">") {
        flush()
        let said = bare.drop { $0 == ">" }.trimmingCharacters(in: .whitespaces)
        if case .quote(let before) = out.last {
          out[out.count - 1] = .quote(before + "\n" + said)
        } else {
          out.append(.quote(said))
        }
      } else if bare.hasPrefix("|"), let under = lines.first, isDivider(under) {
        flush()
        lines.removeFirst()
        var rows = [cells(bare)]
        while let next = lines.first, next.trimmingCharacters(in: .whitespaces).hasPrefix("|") {
          lines.removeFirst()
          rows.append(cells(next))
        }
        out.append(.table(rows))
      } else if case .item(let mark, let depth, let said) = out.last, words.isEmpty, line.first == " " {
        // A list item that goes on over a second line.
        out[out.count - 1] = .item(mark: mark, depth: depth, said + "\n" + bare)
      } else {
        words.append(bare)
      }
    }
    flush()
    return out
  }

  private static func isDivider(_ line: String) -> Bool {
    let bare = line.trimmingCharacters(in: .whitespaces)
    return bare.contains("-") && bare.hasPrefix("|") && bare.allSatisfy { "|-: ".contains($0) }
  }

  private static func cells(_ line: String) -> [String] {
    line.trimmingCharacters(in: CharacterSet(charactersIn: "| ")).components(separatedBy: "|")
      .map { $0.trimmingCharacters(in: .whitespaces) }
  }
}
