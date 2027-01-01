import HumagenKit
import PhotosUI
import QuickLook
import QuickLookThumbnailing
import SwiftUI
import UniformTypeIdentifiers

/// The box a person writes in, docked at the foot of the screen.
struct Composer: View {
  @Binding var text: String
  let prompt: String
  /// Stops the work under way. Absent when there is none.
  var stop: (() -> Void)?
  /// Sends, and answers why it was not sent.
  let send: (String, [Upload]) async -> String?

  @Environment(AppModel.self) private var model
  @State private var files: [Upload] = []
  @State private var photos: [PhotosPickerItem] = []
  @State private var picking = false
  @State private var choosing = false
  @State private var sending = false
  @State private var problem: String?
  @FocusState private var focused: Bool

  private var empty: Bool { text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

  var body: some View {
    VStack(alignment: .leading, spacing: 8) {
      if let problem { Label(problem, systemImage: "exclamationmark.triangle").font(.subheadline).foregroundStyle(Theme.bad) }
      VStack(alignment: .leading, spacing: 4) {
        if !files.isEmpty {
          ScrollView(.horizontal) {
            HStack(spacing: 8) {
              ForEach(Array(files.enumerated()), id: \.offset) { index, file in
                FileThumb(file: file) { files.remove(at: index) }
              }
            }
            .padding(.top, 8)
          }
          .scrollIndicators(.hidden)
        }
        HStack(alignment: .bottom, spacing: 4) {
          add
          TextField(prompt, text: $text, axis: .vertical)
            .textFieldStyle(.plain)
            .lineLimit(1...8)
            .focused($focused)
            .padding(.vertical, (EdgeButton.height - EdgeButton.line) / 2)
            .onSubmit { Task { await go() } }
          action
        }
      }
      .padding(.horizontal, 6).padding(.vertical, 4)
      .background(Theme.surface, in: .rect(cornerRadius: 22))
      .overlay { RoundedRectangle(cornerRadius: 22).strokeBorder(Theme.border) }
    }
    .frame(maxWidth: Theme.column)
    .padding(.horizontal, Theme.edge).padding(.vertical, 8)
    .frame(maxWidth: .infinity)
    .background(Theme.bg)
    .photosPicker(isPresented: $choosing, selection: $photos, maxSelectionCount: Upload.most, matching: .images)
    .fileImporter(isPresented: $picking, allowedContentTypes: [.item], allowsMultipleSelection: true) { take($0) }
    .onChange(of: photos) { Task { await takePhotos() } }
    .dropDestination(for: URL.self) { urls, _ in
      take(.success(urls))
      return true
    }
  }

  private var add: some View {
    Menu {
      Button("Photos", systemImage: "photo") { choosing = true }
      Button("Files", systemImage: "folder") { picking = true }
      if let agents = model.agents?.agents, !agents.isEmpty {
        Section("Ask an agent") {
          ForEach(agents, id: \.spec.name) { agent in
            Button(model.name(agent.spec.name)) {
              text = "@\(agent.spec.name) " + text
              focused = true
            }
          }
        }
      }
    } label: {
      Image(systemName: "plus").font(.title3).frame(width: EdgeButton.height, height: EdgeButton.height).contentShape(.rect)
    }
    .menuIndicator(.hidden)
    .buttonStyle(.plain)
    .accessibilityLabel("Add")
  }

  @ViewBuilder private var action: some View {
    if let stop, empty, files.isEmpty {
      round("stop.fill", "Stop", stop)
    } else {
      round("arrow.up", "Send") { Task { await go() } }.disabled(sending || (empty && files.isEmpty))
    }
  }

  private func round(_ symbol: String, _ label: String, _ act: @escaping () -> Void) -> some View {
    Button(action: act) {
      Image(systemName: symbol).font(.body.weight(.semibold))
        .foregroundStyle(Theme.onPrimary)
        .frame(width: 32, height: 32)
        .background(Theme.primary, in: .circle)
        .frame(width: EdgeButton.height, height: EdgeButton.height)
        .contentShape(.rect)
    }
    .buttonStyle(Dimmed())
    .accessibilityLabel(label)
  }

  private func go() async {
    guard !sending, !empty || !files.isEmpty else { return }
    sending = true
    defer { sending = false }
    let (said, sent) = (text.trimmingCharacters(in: .whitespacesAndNewlines), files)
    (text, files, photos, problem) = ("", [], [], nil)
    if let why = await send(said, sent) {
      // What was not sent is given back to be sent again.
      (text, files, problem) = (said, sent, why)
    }
  }

  private func take(_ picked: Result<[URL], any Error>) {
    guard let urls = try? picked.get() else { return }
    for url in urls {
      let scoped = url.startAccessingSecurityScopedResource()
      defer { if scoped { url.stopAccessingSecurityScopedResource() } }
      guard let data = try? Data(contentsOf: url) else {
        problem = "\(url.lastPathComponent) could not be read."
        continue
      }
      add(Upload(name: url.lastPathComponent, data: data))
    }
  }

  private func takePhotos() async {
    for item in photos {
      guard let data = try? await item.loadTransferable(type: Data.self) else { continue }
      let type = item.supportedContentTypes.first?.preferredFilenameExtension ?? "jpg"
      add(Upload(name: "Photo \(files.count + 1).\(type)", data: data))
    }
    photos = []
  }

  private func add(_ file: Upload) {
    let size = files.reduce(file.data.count) { $0 + $1.data.count }
    if files.count >= Upload.most {
      problem = "A message takes \(Upload.most) files."
    } else if size > Upload.limit {
      problem = "A message takes 25 MB of files."
    } else {
      files.append(file)
      problem = nil
    }
  }
}

private struct Dimmed: ButtonStyle {
  @Environment(\.isEnabled) private var enabled
  func makeBody(configuration: Configuration) -> some View {
    configuration.label.opacity(!enabled ? 0.3 : configuration.isPressed ? 0.7 : 1)
  }
}

/// A file in the conversation: its picture once it is read, and pressed, the
/// file itself.
struct SentFile: View {
  let name: String
  let index: Int
  let message: String
  let session: String
  @Environment(AppModel.self) private var model
  @State private var file: Upload?
  @State private var shown: URL?

  var body: some View {
    Button { shown = file.flatMap { try? $0.written() } } label: { FileThumb(file: file ?? Upload(name: name, data: Data())) }
      .buttonStyle(.plain)
      .disabled(file == nil)
      .quickLookPreview($shown)
      .task {
        if let data = try? await model.api?.file(index, of: message, in: session) { file = Upload(name: name, data: data) }
      }
  }
}

extension Upload {
  /// The file on disk, for the system to draw or show.
  fileprivate func written() throws -> URL {
    let folder = URL.temporaryDirectory.appending(path: UUID().uuidString)
    try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
    let url = folder.appending(path: URL(filePath: name).lastPathComponent)
    try data.write(to: url)
    return url
  }
}

/// A file as what it looks like, over its name.
struct FileThumb: View {
  let file: Upload
  /// Takes it off the message. Absent once it is sent.
  var remove: (() -> Void)?
  @State private var picture: CGImage?

  var body: some View {
    VStack(alignment: .leading, spacing: 4) {
      Group {
        if let picture {
          Image(decorative: picture, scale: 2).resizable().scaledToFill()
        } else {
          Image(systemName: "doc").font(.title2).foregroundStyle(Theme.muted)
        }
      }
      .frame(width: 112, height: 76)
      .background(Theme.subtle)
      .clipShape(.rect(cornerRadius: 10))
      .overlay(alignment: .topTrailing) {
        if let remove {
          Button(action: remove) {
            Image(systemName: "xmark.circle.fill").font(.title3)
              .symbolRenderingMode(.palette).foregroundStyle(Theme.onPrimary, Theme.primary)
              .frame(width: 32, height: 32)
          }
          .buttonStyle(.plain)
          .accessibilityLabel("Remove \(file.name)")
        }
      }
      Text(file.name).font(.caption).lineLimit(1).truncationMode(.middle)
    }
    .frame(width: 112)
    .task(id: file.data.count) { picture = await Self.draw(file) }
  }

  /// The system's own picture of a file: a photo, a page, or its first lines.
  private static func draw(_ file: Upload) async -> CGImage? {
    guard !file.data.isEmpty, let url = try? file.written() else { return nil }
    defer { try? FileManager.default.removeItem(at: url.deletingLastPathComponent()) }
    do {
      let request = QLThumbnailGenerator.Request(
        fileAt: url, size: CGSize(width: 112, height: 112), scale: 2, representationTypes: .thumbnail)
      return try await QLThumbnailGenerator.shared.generateBestRepresentation(for: request).cgImage
    } catch { return nil }
  }
}
