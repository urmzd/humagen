import Foundation

/// An agent's color: its hue at the lightness the console gives an accent in
/// each theme (packages/renderweb/src/theme.css).
public struct AgentColor: Equatable, Sendable {
  public let red, green, blue: Double

  public init(hue: Double, dark: Bool) {
    self.init(lightness: dark ? 0.72 : 0.5, chroma: dark ? 0.16 : 0.17, hue: hue)
  }

  /// From OKLCH to sRGB.
  init(lightness: Double, chroma: Double, hue: Double) {
    let a = chroma * cos(hue * .pi / 180)
    let b = chroma * sin(hue * .pi / 180)
    let l = pow(lightness + 0.3963377774 * a + 0.2158037573 * b, 3)
    let m = pow(lightness - 0.1055613458 * a - 0.0638541728 * b, 3)
    let s = pow(lightness - 0.0894841775 * a - 1.2914855480 * b, 3)
    let encode = { (x: Double) in min(1, max(0, x <= 0.0031308 ? 12.92 * x : 1.055 * pow(x, 1 / 2.4) - 0.055)) }
    red = encode(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s)
    green = encode(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s)
    blue = encode(-0.0041960863 * l - 0.7034186147 * m + 1.7076147010 * s)
  }
}
