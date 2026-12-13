# One session language for every client

Status: proposed. Nothing described here is built by this RFC.

## Goal

Every client reads one session model through one request. The request says how much it wants. Slack and GitHub then reply like a person: one message when the turn ends.

- **One language.** The server folds a session's events into the turn model in `packages/core` once. The console, the Slack app, the GitHub writer, the webhook connector, the TUI and AG-UI all read that model.
- **The request decides what is retrieved.** A client asks for a session view with `tail`, `since`, `detail` and `live`. The same endpoint serves the console's full trace and Slack's one reply.
- **Reply when the turn ends.** In a Slack thread or on GitHub, Humagen shows status while it works. It posts an ask that blocks the run at once. It posts one reply when the turn settles. The thread no longer carries the token stream or step logs.
- **The console keeps everything.** The session holds every run. Every reply links to it.
- **A feature and its permissions ship together.** The Slack and GitHub manifests ask for a scope or event in the same change that uses it.

The owner's words: "console shows everything but when rendering in slack/github - its a bit better - we want to improve it and think through it", and "lets improve the system so all clients talk through the same language and the request sent (tail, etc..) determines whats retrieved; since the runs are inside the sessions themselves; humagen posts which improves the streaming / message output format after a turn is done; its more human like - you dont need the individual stream".

```mermaid
flowchart TD
  E[Run events] --> F[One fold on the server]
  F --> S[(Session: turns, each with its runs)]
  S --> V["GET /api/sessions/{id}/view<br/>tail, since, detail, live"]
  V -->|"detail=full, live=deltas"| C[Console]
  V -->|"detail=steps, live=deltas"| T[TUI]
  V -->|"detail=full, live=deltas, AG-UI events"| A[AG-UI clients]
  V -->|"tail=1, detail=reply, live=status"| SL[Slack thread]
  V -->|"run, detail=steps"| WO[Slack Work Object side panel]
  V -->|"tail=1, detail=reply, live=status"| GH[GitHub comment and check]
```

## Context

### What exists

Checked in code on `origin/main` (v0.290.0) on 2026-12-12. `saige:` is the Humagen SDK repository.

| Part | Where | What it does today |
| --- | --- | --- |
| Turn model | `packages/core/src/types.ts:531-599`, reducer `packages/core/src/events.ts:104-197` | One turn: answer, outcome, reasoning, tasks, plan, approvals, questions, citations, files, notices, failure, usage, feedback, agent, handoff |
| Console and Slack app fold | `packages/adapter`, fed by `GET /api/events?run=` as server-sent events (`apps/slack/src/humagen.ts:522`) | Each client folds raw events into turns itself |
| GitHub comment and check fold | `saige:orchestration/connectors/internal/sink/layout.go:100-188`, through `internal/presentation/github` (`answer.go:21`) | One comment per run, rebuilt and edited once a second as the run streams (`saige:.../sink/sink.go:69`). The check summary is the same text |
| Webhook Slack fold | `saige:orchestration/connectors/slack/slack.go:84-86` with the same `Layout` | One plain message, edited with `chat.update`, clamped to 4,000 characters |
| AG-UI | `internal/httpapi/agui.go:100` | Run status as `CUSTOM` events, then the final answer text only (`docs/api/events.md:62-69`) |
| Session read | `GET /api/sessions/{id}/stream` in `api/openapi.yaml` | Snapshots and run events, resumed by event id. No `tail`, `detail` or depth parameter |
| Slack app delivery | `packages/renderslack`, `apps/slack/src/present.tsx` | Streams `markdown_text` and `task_update` chunks. Closes the stream at 9 minutes (`present.tsx:78`). Splits long turns into "(1/N)" follow-ups (`present.tsx:913-919`) |
| Renderer contract | `packages/primitives/src/contract.ts:480` | `SurfaceKind` is `"web"` or `"slack"`. Components branch on the surface name, for example `packages/components/src/components.tsx:316`, `:1214`, `:1431` |

### What goes wrong

**Four folds, four languages.** The same run reads differently on each surface:

| Run part | Console | Slack app | GitHub comment | Webhook Slack |
| --- | --- | --- | --- | --- |
| Tool calls | Steps with input and output | Task cards, 256-character details | Not shown | Bullets, 160 characters |
| Reasoning | Folded | Not shown | Not shown | Shown until the answer starts |
| Approvals and questions | Controls | Cards and buttons | Text only | Text only |
| Citations | Title, origin, snippet | Title and link | Title and link, at most 20 | Title and link, at most 20 |
| Files | Preview and download | Card with console links | Not shown | Not shown |

**The stream does not suit a shared thread.** People in a channel see partial text, edits, task cards and "Continues in the next message". The stream also runs into platform limits:

- Slack ends a stream after 10 minutes. `markdown_text` stops at 12,000 characters, and a message holds at most 50 task ids.
- GitHub gets one comment edit every second for the whole run.

**Producer gaps.** The adapter never sets `planTitle`, `usage` or `handoff`. As a result, the Slack `plan` block and the Plan canvas cannot appear for live runs (`apps/slack/src/plancanvas.ts:70-71`).

**Unused native features.**

- **Slack:** Work Objects, `data_table`, `data_visualization`, the `image` block, and Activity-feed metadata (`notification` with category `task_complete`, and `slack_approval`).
- **GitHub:** alerts (`> [!NOTE]`), task lists, check run `text`, annotations and requested actions, and issue artifacts (GA on 2026-12-10).

## Decisions

### 1. One language: the session view

The server folds events into the turn model once, in Go, and stores the result with the session. The turn types already reach clients through the OpenAPI schema and `packages/client/src/generated`. Clients stop folding raw run events.

- During the change, a fixture suite runs the same events through the Go fold and `packages/core/src/events.ts`. The two must agree until the TypeScript fold is retired.
- A session holds turns. A turn holds the runs that answered it: the entry agent's, delegated agents', retries. A client asks about turns. It asks about one run only when it wants that run's trace.

### 2. The request decides what is retrieved

`GET /api/sessions/{id}/view`

| Parameter | Values | Default | Meaning |
| --- | --- | --- | --- |
| `tail` | a count, or `all` | `1` | The last N turns |
| `since` | a cursor | none | Only turns that changed after the cursor. The response returns the next cursor |
| `detail` | `reply`, `steps`, `full` | `reply` | How much of each turn |
| `live` | `none`, `status`, `deltas` | `none` | `none`: one response once the turn settles or waits on a person. `status`: server-sent status changes only. `deltas`: every change, as the console has today |
| `run` | a run id | none | One run's trace, for a side panel or a "how I got here" link |

| `detail` | Holds |
| --- | --- |
| `reply` | Outcome, answer, asks waiting on a person, ready files, citations (title and link), one line of work done ("Ran 3 commands, read 2 files"), failure in words, the session link |
| `steps` | `reply`, plus each step's title, status and duration, the plan, delegations, and the tail of failed commands |
| `full` | `steps`, plus reasoning, step inputs and outputs, usage and cost, tries, notice details |

The server applies the reader's access to every view. It already rechecks access while a run is observed.

| Client | Asks for |
| --- | --- |
| Console | `tail=all`, `detail=full`, `live=deltas` |
| TUI | `tail=20`, `detail=steps`, `live=deltas` |
| Slack thread | `tail=1`, `detail=reply`, `live=status` |
| Slack Work Object side panel | `run=<id>`, `detail=steps` |
| GitHub comment and check run | `tail=1`, `detail=reply`, `live=status`. Check run `text` uses `detail=steps` |
| AG-UI | `detail=full`, `live=deltas`, written as AG-UI events: steps as `TOOL_CALL_*`, the plan as `STATE_SNAPSHOT` and `STATE_DELTA`, asks as `CUSTOM` |
| Inbox and email | `detail=reply`, `live=none` |

### 3. Slack and GitHub reply when the turn ends

| Phase | Slack | GitHub |
| --- | --- | --- |
| Accepted | `eyes` reaction (exists). `agents.sessions.setStatus` `processing` with the Stop button | `eyes` reaction (exists). Check run `queued` when checks are on |
| Working | Status only. The session title names the current step | No comment edits. Check run `in_progress` with a short title |
| Waiting on a person | Post the ask at once: the approval card or question (exist). Add `slack_approval` metadata so it reaches the person's Activity feed | Post the ask in a `> [!IMPORTANT]` alert that names who must answer and links the console. GitHub has no buttons |
| Settled | One reply: the answer in a `markdown` block, one line of work done, a Work Object for the turn, feedback buttons, and `notification` metadata (`task_complete`) | One comment: the answer, a `> [!WARNING]` or `> [!CAUTION]` alert for a step limit or failure, `<details>` "How I got here" with `detail=steps`, citations, the session link. The check run completes with a short summary, `text` with the steps, and annotations for located findings |

**The Work Object.** The turn becomes a `slack#/entities/task`: title, status, the agent as assignee, duration, and the session link. It is posted with `metadata.entities` on the reply. Opening it sends `entity_details_requested`. The app answers with `entity.presentDetails` from `run=<id>&detail=steps`, so the trace is one click away and never fills the thread. Its fields hold only what everyone in the channel may read.

**Why this reads as human.** A colleague answers once, outcome first, after they have finished. Partial tokens and step logs are noise to the other people in a thread. The session already holds the full trace, and the console shows it.

**Limits it removes.** The 10-minute stream limit, the 12,000-character chunk budget, "(1/N)" follow-ups, and the edit every second on GitHub no longer apply to channel and thread replies. A reply longer than 12,000 characters ends with the session link. The rest stays in the side panel and the console.

### 4. Render by capability, not by surface name

Each renderer declares a capability profile: streaming, entities, plan, interactive controls, embeds, Markdown style, and size limits. Components ask for a capability instead of checking `surface === "slack"`. The intersection contract stays as the minimum that every destination draws. Native primitives, starting with **Entity**, are optional.

| Profile | Draws Entity as |
| --- | --- |
| `web` | A card that opens the run |
| `slack-message` | A Work Object |
| `slack-modal`, `slack-home` | A `card` block |
| `github-markdown` | A link with status. Built from the same components, so GitHub stops using `sink.Layout` for Humagen output |
| `ag-ui` | `STATE_SNAPSHOT` |
| `plain` (email, webhook) | One line with a link |

### 5. A feature and its permissions ship together

| Feature | Manifest entries | Phase |
| --- | --- | --- |
| Webhook manifest generated, account linking kept on push | `-webhook`, `SLACK_REDIRECT_URL` | 1 ([#852](https://github.com/urmzd/humagen/pull/852)) |
| Turn reply as a Work Object, with the side panel | `features.rich_previews` (`is_active`, `entity_types: ["slack#/entities/task"]`), event `entity_details_requested` | 3 |
| Session links unfurl as Work Objects | `links:read`, `links:write`, `features.unfurl_domains` (the public host), event `link_shared` | 3 |
| Activity-feed asks and results | Message `metadata`. Sending needs no new scope | 3 |
| GitHub events that automations already offer | `check_run`, `push`, `pull_request_review_thread` in `internal/app/install.go:245`, matching `pkg/clients/options.go:22` | 4 |
| Slack's own Connect button for account linking | `features.user_connections` (`is_enabled`, `auth_hosts`), events `user_connection`, `user_connection_status_requested` | 5 |

The Work Object Previews toggle is on in the live app with no entity types. Turn it off until phase 3.

## Phasing

1. **Manifests** ([#852](https://github.com/urmzd/humagen/pull/852)): the webhook manifest is generated, and pushing keeps account linking.
2. **The session view**: `GET /api/sessions/{id}/view` with `tail`, `since`, `detail`, `live` and `run`. Go fold, parity fixtures, OpenAPI and the generated client.
3. **Slack on the view**: replies in channels and threads, the Work Object and its side panel, Activity metadata, and the manifest entries.
4. **GitHub on the view**: a comment posted once when the turn settles, alerts, `<details>`, check run `text` and annotations, and the missing App events.
5. **The rest**: AG-UI and the webhook connector on the view, capability profiles, and User Connections.

## Risks

| Risk | Answer |
| --- | --- |
| People in Slack feel nothing is happening | Slack's Working indicator, the step in the session title, and the Stop button stay. `processing` times out after an hour, so a long turn refreshes it |
| The Go fold and the TypeScript fold disagree during the change | Shared fixtures, and the TypeScript fold is retired at the end of phase 2 |
| A Work Object shows something private to the whole channel | Entity fields come from `detail=reply` filtered for the channel. The side panel is where a reader's own access applies |
| Some Slack AI features need a paid plan | Fall back to the `markdown` reply and the session link when Slack refuses an entity |
| A reviewer misses the live trace on GitHub | `<details>` holds the steps, and the check run `text` holds them in full |

## Open questions for the owner

1. **Agent DM:** reply there too, or keep the live stream in a one-to-one conversation? Default: reply.
2. **Wording:** post the agent's answer as written, or have `humagen` rewrite it for the destination (a model call)? Default: as written, shaped by `detail=reply`.
3. **GitHub:** one new comment per turn, or edit the earlier comment once at the end? Default: a new comment per turn, posted once.
4. **Webhook connector:** keep it, or retire it once the Slack app reads the view? Default: keep it until phase 5, then decide.

## Found while auditing

These need no design and can be fixed on their own:

- `docs/reference/github.md:549-550` and `internal/presentation/github/answer.go:15-16` say a one-line status stands in for the answer while running. The code streams the answer (`answer.go:29`).
- `Notice.audience` (`packages/core/src/types.ts:270`) has no consumer. `Callout.details` is dropped on Slack (`packages/renderslack/src/blocks.ts:536`).
- The live Slack app lacks the `commands` scope and the "Ask about this" shortcut that the generated manifest has. Its own description advertises the shortcut. Push the generated manifest to fix it (see #852).
