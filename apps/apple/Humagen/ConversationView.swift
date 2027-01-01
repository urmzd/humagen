import HumagenKit
import SwiftUI

struct ConversationView: View {
  let id: String
  @Environment(AppModel.self) private var app
  @State private var model: ConversationModel?
  @State private var draft = ""

  var body: some View {
    Group {
      if let model { Conversation(model: model, draft: $draft) } else { Theme.bg }
    }
    .task(id: id) {
      let opened = ConversationModel(id: id, app: app)
      model = opened
      app.conversation = opened
      await opened.follow()
    }
    .onDisappear { if app.conversation === model { app.conversation = nil } }
  }
}

private struct Conversation: View {
  let model: ConversationModel
  @Binding var draft: String
  @Environment(AppModel.self) private var app

  var body: some View {
    ScrollView {
      LazyVStack(alignment: .leading, spacing: 24) {
        if model.transcript.next?.isEmpty == false {
          Button("See Earlier") { Task { await model.loadEarlier() } }.underline().buttonStyle(.plain)
        }
        ForEach(model.transcript.messages) { MessageView(message: $0, model: model) }
        if let sending = model.sending { PersonMessage(text: sending).opacity(0.6) }
        if let problem = model.problem {
          Label(problem, systemImage: "exclamationmark.triangle").foregroundStyle(Theme.bad)
        } else if model.reconnecting {
          Text("Reconnecting").foregroundStyle(Theme.muted)
        }
      }
      .frame(maxWidth: Theme.column, alignment: .leading)
      .padding(Theme.edge)
      .frame(maxWidth: .infinity)
    }
    // It opens at its end and stays there as an answer grows, and a short one
    // starts at the top.
    .defaultScrollAnchor(.bottom, for: .initialOffset)
    .defaultScrollAnchor(.bottom, for: .sizeChanges)
    .defaultScrollAnchor(.top, for: .alignment)
    .scrollDismissesKeyboard(.interactively)
    .background(Theme.bg)
    .navigationTitle(model.title)
    #if os(iOS)
      .navigationBarTitleDisplayMode(.inline)
    #endif
    .toolbar {
      ToolbarItem(placement: .primaryAction) {
        if let server = app.server {
          Menu("More", systemImage: "ellipsis") {
            Link("Open in Browser", destination: server.console(session: model.id))
            ShareLink("Share Link", item: server.console(session: model.id))
          }
          .menuIndicator(.hidden)
        }
      }
    }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      Composer(
        text: $draft, prompt: "Reply", stop: model.canStop ? { Task { await model.stop() } } : nil,
        send: { await model.send($0, $1) })
    }
  }
}

private struct MessageView: View {
  let message: Message
  let model: ConversationModel
  @Environment(AppModel.self) private var app

  var body: some View {
    if message.isAgent { agent } else { PersonMessage(text: message.text, sent: message, session: model.id) }
  }

  private var agent: some View {
    let working = message.status == .working
    let text = model.transcript.text(message)
    let live = model.transcript.live(message)
    return VStack(alignment: .leading, spacing: 12) {
      HStack(spacing: 8) {
        AgentMark(agent: message.author.name, live: working)
        Text(message.author.display ?? app.name(message.author.name)).font(.body.weight(.semibold))
        // What it is doing stands beside its name, so its words never move.
        if working { Text(live?.tool.map(Words.doing) ?? "Working").foregroundStyle(Theme.muted) }
        if message.status == .stopped { StateMark(status: .stopped) }
      }
      if !text.isEmpty { MarkdownView(text: text) }
      if let run = message.run {
        ForEach(run.open) { QuestionView(question: $0, run: run, yours: message.ask?.yours == true, model: model) }
        if message.status == .failed { failure(run) }
      }
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .contextMenu {
      if !text.isEmpty {
        Button("Copy", systemImage: "doc.on.doc") { Clipboard.copy(text) }
        ShareLink("Share", item: text)
      }
    }
  }

  private func failure(_ run: Run) -> some View {
    HStack(spacing: 12) {
      HStack(alignment: .firstTextBaseline, spacing: 8) {
        Image(systemName: "xmark").font(.caption.weight(.bold)).foregroundStyle(Theme.bad).accessibilityLabel("Failed")
        Text(Words.failure(run.error))
      }
      Spacer(minLength: 0)
      // Only the newest turn is asked again. An older one was answered since.
      if message.id == model.transcript.messages.last?.id {
        Button("Retry") { Task { await model.retry(run) } }
          .buttonStyle(EdgeButton()).disabled(model.busy.contains(run.id))
      }
    }
  }
}

struct PersonMessage: View {
  let text: String
  /// The message its files are read from, once it is posted.
  var sent: Message?
  var session = ""

  var body: some View {
    VStack(alignment: .trailing, spacing: 8) {
      if let sent, let files = sent.message?.attachments, !files.isEmpty {
        HStack(alignment: .top, spacing: 8) {
          ForEach(files.indices, id: \.self) { index in
            SentFile(name: files[index].name ?? "File", index: index, message: sent.id, session: session)
          }
        }
      }
      if !text.isEmpty {
        Text(text)
          .textSelection(.enabled)
          .padding(.horizontal, 14).padding(.vertical, 10)
          .background(Theme.subtle, in: .rect(cornerRadius: 18))
      }
    }
    .frame(maxWidth: .infinity, alignment: .trailing)
    .padding(.leading, 48)
  }
}

/// What an agent waits on a person for. Nothing here moves.
private struct QuestionView: View {
  let question: Question
  let run: Run
  let yours: Bool
  let model: ConversationModel
  @State private var reply = ""

  var body: some View {
    VStack(alignment: .leading, spacing: 12) {
      Text(Words.ask(question, agent: run.agent)).font(.body.weight(.semibold))
      if question.asksApproval {
        ForEach(question.tool?.arguments?.fields ?? [], id: \.name) { field in
          VStack(alignment: .leading, spacing: 2) {
            Text(Words.name(field.name)).font(.subheadline).foregroundStyle(Theme.muted)
            Text(field.value.trimmingCharacters(in: .newlines))
              .font(field.value.contains("\n") ? .callout.monospaced() : .body)
              .textSelection(.enabled)
          }
        }
      }
      if !yours {
        StateMark(status: .waiting).accessibilityHidden(true)
      } else if question.asksApproval {
        HStack(spacing: 8) {
          button("Decline", .decline)
          button("Approve", .approve, filled: true)
        }
      } else if let options = question.options, !options.isEmpty {
        ForEach(options, id: \.self) { button($0, .choose($0)) }
      } else {
        TextField("Your answer", text: $reply, axis: .vertical)
          .textFieldStyle(.plain).padding(10)
          .overlay { RoundedRectangle(cornerRadius: 10).strokeBorder(Theme.border) }
        button("Answer", .reply(reply), filled: true).disabled(reply.trimmingCharacters(in: .whitespaces).isEmpty)
      }
    }
    .frame(maxWidth: .infinity, alignment: .leading)
    .padding(16)
    .overlay { RoundedRectangle(cornerRadius: 14).strokeBorder(Theme.border) }
  }

  private func button(_ label: String, _ answer: Answer, filled: Bool = false) -> some View {
    Button(label) { Task { await model.answer(answer, question, run: run) } }
      .buttonStyle(EdgeButton(filled: filled, wide: true))
      .disabled(model.busy.contains(question.id))
  }
}

enum Clipboard {
  @MainActor static func copy(_ text: String) {
    #if os(macOS)
      NSPasteboard.general.clearContents()
      NSPasteboard.general.setString(text, forType: .string)
    #else
      UIPasteboard.general.string = text
    #endif
  }
}
