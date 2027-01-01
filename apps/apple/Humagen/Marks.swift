import HumagenKit
import SwiftUI

/// Humagen's mark: four squares, in the theme's own black or white.
struct HumagenMark: View {
  var size: CGFloat = 24

  var body: some View {
    Canvas { context, canvas in
      let unit = canvas.width / 24
      for (x, y) in [(1.0, 1.0), (14, 1), (1, 14), (14, 14)] {
        let square = CGRect(x: x * unit, y: y * unit, width: 9 * unit, height: 9 * unit)
        context.fill(Path(roundedRect: square, cornerRadius: 2.5 * unit), with: .foreground)
      }
    }
    .frame(width: size, height: size)
    .foregroundStyle(Theme.fg)
    .accessibilityHidden(true)
  }
}

/// An agent as its character, in its own color. The entry agent is the
/// product itself and wears its mark. It breathes while it works, and is
/// still when it waits on a person.
struct AgentMark: View {
  let agent: String
  var size: CGFloat = 28
  var live = false
  @Environment(AppModel.self) private var model
  @Environment(\.colorScheme) private var scheme
  @Environment(\.accessibilityReduceMotion) private var still

  var body: some View {
    Group {
      if agent == "humagen" {
        HumagenMark(size: size * 0.86)
      } else {
        let character = model.character(agent)
        ZStack {
          Image("\(character)-body").resizable()
            .foregroundStyle(Color(AgentColor(hue: model.hue(agent), dark: scheme == .dark)))
          Image("\(character)-outfit").resizable()
        }
      }
    }
    .frame(width: size, height: size)
    .phaseAnimator(live && !still ? [1, 1.05] : [1]) { view, scale in
      view.scaleEffect(scale, anchor: .bottom)
    } animation: { _ in .easeInOut(duration: 1.1) }
    .accessibilityHidden(true)
  }
}

/// A state of work: one shape and one word.
struct StateMark: View {
  let status: SessionStatus
  /// What it waits on the person for, when it does.
  var need: String?

  var body: some View {
    HStack(spacing: 6) {
      Image(systemName: shape).font(.caption2.weight(.bold)).foregroundStyle(color).accessibilityHidden(true)
      Text(need ?? Words.status(status))
    }
    .font(.subheadline)
    .foregroundStyle(Theme.muted)
    .lineLimit(1)
    .fixedSize()
  }

  private var shape: String {
    switch status {
    case .working: "circle.dotted"
    case .waiting: "pause.fill"
    case .done: "checkmark"
    case .failed: "xmark"
    case .stopped: "stop.fill"
    case .other: "circle"
    }
  }

  private var color: Color {
    switch status {
    case .done: Theme.ok
    case .waiting: Theme.warn
    case .failed: Theme.bad
    default: Theme.muted
    }
  }
}

/// The place of rows that are being read for the first time. It is still.
struct SkeletonRows: View {
  var body: some View {
    VStack(alignment: .leading, spacing: 20) {
      ForEach(0..<3, id: \.self) { row in
        HStack(spacing: 12) {
          Circle().frame(width: 32, height: 32)
          VStack(alignment: .leading, spacing: 8) {
            RoundedRectangle(cornerRadius: 4).frame(width: [220, 160, 190][row], height: 14)
            RoundedRectangle(cornerRadius: 4).frame(width: 96, height: 12)
          }
        }
      }
    }
    .foregroundStyle(Theme.subtle)
    .frame(maxWidth: .infinity, alignment: .leading)
    .accessibilityElement()
    .accessibilityLabel("Loading")
  }
}

/// What is missing, and the one way to fill it.
struct EmptyState: View {
  let title: String
  var action: (label: String, run: () -> Void)?

  var body: some View {
    VStack(spacing: 16) {
      Text(title).font(.headline)
      if let action { Button(action.label, action: action.run).buttonStyle(EdgeButton()) }
    }
    .frame(maxWidth: .infinity, maxHeight: .infinity)
    .padding(Theme.edge)
  }
}
