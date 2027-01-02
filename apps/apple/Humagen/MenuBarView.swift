#if os(macOS)
  import HumagenKit
  import SwiftUI

  /// The menu bar's place to ask from, and what waits on the person.
  struct MenuBarView: View {
    @Environment(AppModel.self) private var model
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismiss) private var dismiss
    @State private var draft = ""

    var body: some View {
      VStack(alignment: .leading, spacing: 0) {
        if model.phase == .ready {
          if !model.needs.isEmpty || model.alerts?.isEmpty == false {
            VStack(alignment: .leading, spacing: 0) {
              Text("Needs you").font(.subheadline.weight(.semibold)).foregroundStyle(Theme.muted)
              ForEach(model.needs.prefix(4)) { session in
                Button { show(.session(session.id)) } label: { SessionRow(session: session) }.buttonStyle(.plain)
              }
              if let count = model.alerts?.count, count > 0 {
                Button { show(.alerts) } label: {
                  Label(count == 1 ? "1 alert is open" : "\(count) alerts are open", systemImage: "bell")
                    .frame(maxWidth: .infinity, minHeight: 32, alignment: .leading).contentShape(.rect)
                }
                .buttonStyle(.plain)
              }
            }
            .padding(Theme.edge)
            Divider()
          }
          Composer(text: $draft, prompt: "Ask anything") { text, files in
            guard let api = model.api else { return nil }
            do throws(APIError) {
              show(.session(try await api.start(text, uploads: files).id))
              return nil
            } catch { return model.fail(error) }
          }
        }
        Divider()
        HStack {
          Button(model.phase == .ready ? "Open Humagen" : "Connect") { show(model.place ?? .new("")) }
          Spacer()
          Button("Quit") { NSApp.terminate(nil) }
        }
        .buttonStyle(.plain)
        .underline()
        .padding(.horizontal, Theme.edge)
        .frame(height: 40)
      }
      .frame(width: 360)
      .background(Theme.bg)
      .tint(Theme.fg)
    }

    private func show(_ place: Place) {
      model.go(place)
      openWindow(id: "main")
      NSApp.activate()
      dismiss()
    }
  }
#endif
