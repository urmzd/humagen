import HumagenKit
import SwiftUI

/// An answer, one view for each of its blocks.
struct MarkdownView: View {
  let text: String

  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      ForEach(Array(Markdown.blocks(text).enumerated()), id: \.offset) { _, block in view(block) }
    }
    .textSelection(.enabled)
  }

  @ViewBuilder private func view(_ block: Markdown.Block) -> some View {
    switch block {
    case .heading(let level, let text):
      Text(Self.inline(text)).font(level < 3 ? .title3.weight(.semibold) : .body.weight(.semibold))
        .accessibilityAddTraits(.isHeader)
    case .paragraph(let text): Text(Self.inline(text)).lineSpacing(3)
    case .item(let mark, let depth, let text):
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        Text(mark).monospacedDigit().foregroundStyle(Theme.muted).frame(minWidth: 20, alignment: .trailing)
        Text(Self.inline(text)).lineSpacing(3)
      }
      .padding(.leading, CGFloat(depth) * 20)
    case .code(let text):
      ScrollView(.horizontal) { Text(text).font(.callout.monospaced()).padding(12) }
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
        .background(Theme.subtle, in: .rect(cornerRadius: 10))
    case .quote(let text):
      Text(Self.inline(text)).foregroundStyle(Theme.muted).padding(.leading, 12)
        .overlay(alignment: .leading) { Rectangle().fill(Theme.border).frame(width: 2) }
    case .table(let rows):
      ScrollView(.horizontal) {
        Grid(alignment: .leading, horizontalSpacing: 20, verticalSpacing: 8) {
          ForEach(Array(rows.enumerated()), id: \.offset) { row, cells in
            GridRow {
              ForEach(Array(cells.enumerated()), id: \.offset) { _, cell in
                Text(Self.inline(cell)).fontWeight(row == 0 ? .semibold : .regular)
              }
            }
            if row < rows.count - 1 { Divider() }
          }
        }
      }
      .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
    case .rule: Divider()
    }
  }

  private static func inline(_ text: String) -> AttributedString {
    let options = AttributedString.MarkdownParsingOptions(interpretedSyntax: .inlineOnlyPreservingWhitespace)
    return (try? AttributedString(markdown: text, options: options)) ?? AttributedString(text)
  }
}
