import HumagenKit
import SwiftUI
import UserNotifications

/// The person's own settings on this device.
struct AccountView: View {
  @Environment(AppModel.self) private var model
  @Environment(\.dismiss) private var dismiss
  @State private var allowed: UNAuthorizationStatus?
  @State private var leaving = false

  var body: some View {
    Form {
      LabeledContent("Name", value: model.me?.name ?? "")
      LabeledContent("Server", value: model.server?.name ?? "Not connected")
      LabeledContent("Notifications") {
        switch allowed {
        case .authorized, .provisional: Text("On")
        case .denied: Text("Off in system settings")
        default:
          Button("Turn On") {
            Task {
              _ = await model.allowNotifications()
              await read()
            }
          }
          .buttonStyle(EdgeButton())
        }
      }
      if model.phase == .ready {
        Button("Sign Out", role: .destructive) { leaving = true }
          #if os(macOS)
            .buttonStyle(EdgeButton())
          #endif
          .confirmationDialog("Sign out of \(model.server?.name ?? "Humagen")?", isPresented: $leaving, titleVisibility: .visible) {
            Button("Sign Out", role: .destructive) {
              Task {
                await model.signOut()
                dismiss()
              }
            }
          }
      }
    }
    .formStyle(.grouped)
    .navigationTitle("You")
    #if os(iOS)
      .navigationBarTitleDisplayMode(.inline)
      .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } } }
    #endif
    .task { await read() }
  }

  private func read() async { allowed = await UNUserNotificationCenter.current().notificationSettings().authorizationStatus }
}
