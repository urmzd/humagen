import AuthenticationServices
import HumagenKit
import SwiftUI

/// Connecting asks one thing a screen: which server, then to sign in there.
struct ConnectView: View {
  @Environment(AppModel.self) private var model
  @Environment(\.webAuthenticationSession) private var browser
  @State private var typed = UserDefaults.standard.string(forKey: "server") ?? ""
  @State private var signing: Server?
  @State private var busy = false
  @State private var problem: String?
  @FocusState private var focused: Bool

  var body: some View {
    VStack(alignment: .leading, spacing: 0) {
      // Back keeps its place on both screens, so the heading never moves.
      Button { back() } label: { Image(systemName: "arrow.left").font(.title3) }
        .buttonStyle(.plain)
        .frame(width: 44, height: 44, alignment: .leading)
        .contentShape(.rect)
        .accessibilityLabel("Back")
        .opacity(signing == nil ? 0 : 1)
        .disabled(signing == nil)
      HumagenMark(size: 40).padding(.top, 24)
      Text(signing.map { "Sign in to \($0.name)" } ?? "Where is your Humagen?")
        .font(.title.weight(.semibold)).padding(.top, 24)
      Text(signing == nil ? "The address you open it at in a browser." : "Your browser opens, and brings you back here.")
        .foregroundStyle(Theme.muted).padding(.top, 8)
      if signing == nil { address.padding(.top, 24) }
      if let line = problem ?? model.ended {
        Label(line, systemImage: "exclamationmark.triangle").foregroundStyle(Theme.bad).padding(.top, 16)
      }
      Button(signing == nil ? "Continue" : "Sign In") { Task { await go() } }
        .buttonStyle(EdgeButton(filled: true, wide: true))
        .keyboardShortcut(.defaultAction)
        .disabled(busy || typed.trimmingCharacters(in: .whitespaces).isEmpty)
        .padding(.top, 24)
      Spacer(minLength: 0)
    }
    .frame(maxWidth: 400)
    .padding(.horizontal, 24)
    .padding(.top, 16)
    .frame(maxWidth: .infinity, maxHeight: .infinity)
    .background(Theme.bg)
    .onAppear { focused = true }
  }

  private var address: some View {
    TextField("Server address", text: $typed, prompt: Text("humagen.example.com"))
      .textFieldStyle(.plain)
      .focused($focused)
      .autocorrectionDisabled()
      #if os(iOS)
        .textInputAutocapitalization(.never)
        .keyboardType(.URL)
        .submitLabel(.continue)
      #endif
      .onSubmit { Task { await go() } }
      .padding(.horizontal, 12)
      .frame(minHeight: 44)
      .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.border) }
  }

  private func back() {
    signing = nil
    problem = nil
  }

  private func go() async {
    guard !busy else { return }
    busy = true
    problem = nil
    defer { busy = false }
    if let signing { await signIn(signing) } else { await find() }
  }

  private func find() async {
    do {
      let server = try Server(typed)
      switch try await API(server: server, token: nil).signInKind() {
      case .none: try model.connect(server, token: nil)
      case .browser: signing = server
      case .tooOld: problem = "Update your Humagen server first. This version cannot sign the app in."
      }
    } catch Server.Invalid.insecure {
      problem = "Only this device's own server can be reached without https."
    } catch is Server.Invalid {
      problem = "That is not an address."
    } catch let error as APIError {
      problem = error.line
    } catch {
      problem = "The server could not be added."
    }
  }

  private func signIn(_ server: Server) async {
    let asked = SignIn(server: server)
    do {
      let link = try await browser.authenticate(
        using: asked.page, callback: .customScheme(SignIn.scheme), additionalHeaderFields: [:])
      let code = try asked.code(from: link)
      let token = try await API(server: server, token: nil).trade(code: code, for: asked)
      try model.connect(server, token: token)
    } catch let error as ASWebAuthenticationSessionError where error.code == .canceledLogin {
      // The person closed the page.
    } catch SignIn.Failure.refused {
      problem = "You were not signed in."
    } catch SignIn.Failure.outsider {
      problem = "That account is not in this workspace."
    } catch is AppModel.ConnectProblem {
      problem = "Your sign-in could not be kept in the keychain."
    } catch let error as APIError {
      problem = error.line
    } catch {
      problem = "Sign-in did not finish. Try again."
    }
  }
}
