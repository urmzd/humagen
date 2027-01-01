import HumagenKit
import SwiftUI

/// The console's colors (packages/renderweb/src/theme.css): black and white,
/// and a color only for what a state means.
enum Theme {
  static let bg = Color(light: 0xFFFFFF, dark: 0x121212)
  static let surface = Color(light: 0xFCFCFC, dark: 0x1D1D1D)
  static let fg = Color(light: 0x010101, dark: 0xFFFFFF)
  static let muted = Color(light: 0x3A3A3A, dark: 0xC4C4C4)
  static let subtle = Color(light: 0xF0F0F0, dark: 0x262626)
  static let border = Color(light: 0xD4D4D4, dark: 0x383838)
  static let primary = Color(light: 0x0F0F0F, dark: 0xDEDEDE)
  static let onPrimary = Color(light: 0xFFFFFF, dark: 0x010101)
  static let ok = Color(light: 0x05773B, dark: 0x5DC47E)
  static let warn = Color(light: 0x7D5E00, dark: 0xE3B842)
  static let bad = Color(light: 0xB32322, dark: 0xF9786C)

  /// The widest a line of an answer runs, and the edge everything starts at.
  static let column: CGFloat = 720
  static let edge: CGFloat = 16
}

extension Color {
  init(light: UInt32, dark: UInt32) {
    self.init(light: Color(hex: light), dark: Color(hex: dark))
  }

  init(light: Color, dark: Color) {
    #if os(macOS)
      self.init(
        nsColor: NSColor(name: nil) {
          NSColor($0.bestMatch(from: [.aqua, .darkAqua]) == .darkAqua ? dark : light)
        })
    #else
      self.init(uiColor: UIColor { UIColor($0.userInterfaceStyle == .dark ? dark : light) })
    #endif
  }

  private init(hex: UInt32) {
    self.init(
      red: Double(hex >> 16 & 0xFF) / 255, green: Double(hex >> 8 & 0xFF) / 255, blue: Double(hex & 0xFF) / 255)
  }

  init(_ agent: AgentColor) { self.init(red: agent.red, green: agent.green, blue: agent.blue) }
}

/// A button with an edge, or filled for the one main action in view. Both are
/// at least as tall as a finger needs on a phone.
struct EdgeButton: ButtonStyle {
  var filled = false
  var wide = false
  @Environment(\.isEnabled) private var enabled

  func makeBody(configuration: Configuration) -> some View {
    configuration.label
      .font(.body.weight(.medium))
      .lineLimit(1)
      .padding(.horizontal, 16)
      .frame(maxWidth: wide ? .infinity : nil, minHeight: Self.height)
      .foregroundStyle(filled ? Theme.onPrimary : Theme.fg)
      .background(filled ? Theme.primary : Theme.bg, in: .rect(cornerRadius: 10))
      .overlay { if !filled { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.border) } }
      .opacity(!enabled ? 0.4 : configuration.isPressed ? 0.7 : 1)
      .contentShape(.rect)
  }

  #if os(macOS)
    static let height: CGFloat = 32
    /// A line of body text.
    static let line: CGFloat = 16
  #else
    static let height: CGFloat = 44
    static let line: CGFloat = 22
  #endif
}
