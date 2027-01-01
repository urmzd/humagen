import HumagenKit
import SwiftUI

/// Where work starts: the box at the thumb, and over it what waits on the person.
struct HomeView: View {
  @Environment(AppModel.self) private var model

  var body: some View {
    @Bindable var model = model
    ScrollView {
      VStack(alignment: .leading, spacing: 32) {
        VStack(alignment: .leading, spacing: 16) {
          HumagenMark(size: 36)
          Text("What should we work on?").font(.title.weight(.semibold))
        }
        if let problem = model.problem { ProblemLine(text: problem) { await model.refresh() } }
        if model.needs.isEmpty == false { rows("Needs you", model.needs) }
        #if os(iOS)
          let recent = (model.sessions ?? []).filter { !$0.waitsOnYou }.prefix(5)
          if !recent.isEmpty { rows("Recent", Array(recent)) }
          if model.sessions == nil, model.problem == nil { SkeletonRows() }
        #endif
      }
      .frame(maxWidth: Theme.column, alignment: .leading)
      .padding(Theme.edge)
      .frame(maxWidth: .infinity)
    }
    .background(Theme.bg)
    .refreshable { await model.refresh() }
    .safeAreaInset(edge: .bottom, spacing: 0) {
      Composer(text: $model.draft, prompt: "Ask anything") { text, files in
        guard let api = model.api else { return nil }
        do throws(APIError) {
          let session = try await api.start(text, uploads: files)
          model.place = .session(session.id)
          Task { await model.refresh() }
          return nil
        } catch { return model.fail(error) }
      }
    }
  }

  private func rows(_ title: String, _ sessions: [SessionSummary]) -> some View {
    VStack(alignment: .leading, spacing: 4) {
      Text(title).font(.subheadline.weight(.semibold)).foregroundStyle(Theme.muted)
      ForEach(sessions) { session in
        Button { model.place = .session(session.id) } label: { SessionRow(session: session) }
          .buttonStyle(.plain)
        if session.id != sessions.last?.id { Divider() }
      }
    }
  }
}

/// A session in a list: who answers in it, what it is, and where it stands.
struct SessionRow: View {
  let session: SessionSummary

  var body: some View {
    HStack(alignment: .center, spacing: 12) {
      AgentMark(agent: session.agent, size: 32, live: session.status == .working)
      VStack(alignment: .leading, spacing: 2) {
        Text(session.title).font(.body.weight(.medium)).lineLimit(1)
        HStack(spacing: 12) {
          StateMark(status: session.status, need: session.waitsOnYou ? Words.need(session) : nil)
          Text(Words.ago(session.updatedAt))
            .font(.subheadline).foregroundStyle(Theme.muted)
        }
      }
      Spacer(minLength: 0)
    }
    .padding(.vertical, 10)
    .contentShape(.rect)
    .accessibilityElement(children: .combine)
  }
}

/// What could not be read, and the way to read it again.
struct ProblemLine: View {
  let text: String
  let retry: () async -> Void

  var body: some View {
    HStack(spacing: 12) {
      Label(text, systemImage: "exclamationmark.triangle").foregroundStyle(Theme.bad)
      Spacer(minLength: 0)
      Button("Retry") { Task { await retry() } }.buttonStyle(EdgeButton())
    }
  }
}

struct SessionsView: View {
  @Environment(AppModel.self) private var model
  @State private var search = ""

  private var found: [SessionSummary] {
    let all = model.sessions ?? []
    return search.isEmpty ? all : all.filter { $0.title.localizedCaseInsensitiveContains(search) }
  }

  var body: some View {
    Group {
      if model.sessions?.isEmpty == true {
        EmptyState(title: "No sessions yet", action: ("New Session", { model.go(.new("")) }))
      } else {
        List {
          if let problem = model.problem { ProblemLine(text: problem) { await model.refresh() } }
          if model.sessions == nil, model.problem == nil { SkeletonRows().listRowBackground(Theme.bg).listRowSeparator(.hidden) }
          ForEach(found) { session in
            Button { model.place = .session(session.id) } label: { SessionRow(session: session) }
              .buttonStyle(.plain)
              .listRowBackground(Theme.bg)
              .listRowInsets(EdgeInsets(top: 0, leading: Theme.edge, bottom: 0, trailing: Theme.edge))
          }
          if model.next != nil {
            Button("See More") { Task { await model.loadMore() } }.underline().listRowBackground(Theme.bg)
          }
        }
        .listStyle(.plain)
        .overlay { if !search.isEmpty, found.isEmpty { ContentUnavailableView.search(text: search) } }
        .searchable(text: $search, prompt: "Search Sessions")
      }
    }
    .background(Theme.bg)
    .refreshable { await model.refresh() }
  }
}

struct AlertsView: View {
  @Environment(AppModel.self) private var model

  var body: some View {
    Group {
      if model.alerts?.isEmpty == true {
        EmptyState(title: "No alerts are open")
      } else {
        List {
          if let problem = model.problem { ProblemLine(text: problem) { await model.refresh() } }
          if model.alerts == nil, model.problem == nil { SkeletonRows().listRowBackground(Theme.bg).listRowSeparator(.hidden) }
          ForEach(model.alerts ?? []) { alert in
            HStack(alignment: .center, spacing: 12) {
              Button { if let id = alert.session { model.place = .session(id) } } label: {
                VStack(alignment: .leading, spacing: 2) {
                  Text(Words.title(alert)).font(.body.weight(.medium)).lineLimit(2)
                  if !Words.detail(alert).isEmpty {
                    Text(Words.detail(alert)).font(.subheadline).foregroundStyle(Theme.muted).lineLimit(2)
                  }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .contentShape(.rect)
              }
              .buttonStyle(.plain)
              // A question is done when it is answered, in its session.
              if !alert.asks { Button("Mark Done") { Task { await model.settle(alert) } }.buttonStyle(EdgeButton()) }
            }
            .padding(.vertical, 10)
            .listRowBackground(Theme.bg)
            .listRowInsets(EdgeInsets(top: 0, leading: Theme.edge, bottom: 0, trailing: Theme.edge))
          }
        }
        .listStyle(.plain)
      }
    }
    .background(Theme.bg)
    .refreshable { await model.refresh() }
  }
}
