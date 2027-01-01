# Workspace agents and suggestions

Status: slices 1 to 6 are built (#810). What each slice built and left out is in the [architecture overview](../architecture/overview.md). The gaps this RFC answers are in the [gap register](../plans/2026-12-gap-register.md).

> **Superseded in part (2026-12-27):** `use_skill` and the `skill-runner` agent are
> gone. An agent loads a skill into its own turn with `load_skill`, no second agent
> runs it, and a skill's tool list limits no run
> ([spec](../reference/spec.md), [upgrade notes](../guides/upgrading.md#agents-load-skills-themselves)).
> Where this document names either, read it as history.

## Goal

A new workspace answers in its first minute. When it cannot, it says why before anyone sends a message.

A small crew does the workspace's chores. Humagen, the entry agent, stays the one coordinator. No project agent is added.

A model-free job notices what could be better. It tells the person who can act, as a suggestion. That person opens the page that does the job, or dismisses the suggestion. Nothing applies itself.

Every default is chosen on purpose. A workspace that nobody configures works, and it spends nothing extra.

## Context

### What exists

Checked in code on `origin/main` on 2026-12-09:

| Part | Where | What it does today |
| --- | --- | --- |
| Entry agent (`humagen`) | `internal/platform/builtin.go`, `entry.go` | Answers every message that tags no agent. Calls specialists through `pkg/call`. Builds and changes agents with approval. |
| Approval agent (`approver`) | `pkg/approve`, `internal/platform/approval_agent.go` | Decides held tool calls in sessions set to Auto. |
| Store packages | `internal/platform/agent_store.go` | Core (writer, analyst), Review (four reviewers and the skill runner), Code (coder). Each is installed by choice. |
| Session naming | `internal/platform/session_titles.go` | The provider's small model names every session. The call records no usage. |
| Housekeeping hooks | `internal/platform/hooks.go` | Title, memory and triage jobs. Each is empty until an admin names an agent. |
| Knowledge maintenance | `internal/platform/knowledge_maintenance.go` | Raises alerts by key with no model call. Resolves them when the cause is gone. |
| Alerts | `pkg/alerts`, `internal/httpapi/observe.go` | `Raise` keeps one open alert for each key. The badge count skips Low. The list filters by kind. |
| Eval candidates | `internal/platform/online_evals.go`, `eval_candidates.go` | A rating down with a reason becomes a candidate on Agent > Evals. Nobody is told. |
| Change cards | `internal/platform/builder_changes.go`, `pkg/evals/gate.go` | The entry agent previews a change, the gate scores it, and a manager or admin approves it. |
| Home next steps | `apps/console/src/HomePage.tsx` | Shows up to three recommendations from the person's own runs (#780). |

### What is missing

The [register](../plans/2026-12-gap-register.md) lists 67 verified gaps. These shape this RFC:

- A new workspace cannot say whether it can answer. It offers no writer, analyst or web search (`first-readiness-unknown`, `first-core-missing`).
- Nobody is told when an agent's answers are rated down, and nothing drafts a fix (`crew-feedback-misrouted`, `crew-no-fix-proposals`).
- Proposals wait in six places with six verbs, and a decline is not kept (`crew-proposals-scattered`, `crew-declines-not-remembered`).
- Nothing watches the workspace's own agents, and housekeeping spends with no ceiling (`crew-nobody-watches-workspace`, `crew-housekeeping-uncapped`).
- Pickers offer the approval agent as a worker (`crew-system-agents-offered-as-workers`).
- Project updates and weekly briefs have no front door (`project-weekly-update`, `crew-no-brief-by-default`).
- A new person gets no notifications, and their times run on UTC (`first-notify-nothing`, `first-timezone-utc`).

### What the research says

We take principles, not looks:

- A suggestion never applies itself (Dust Sidekick, Intercom, Zendesk).
- A pending suggestion expires after four weeks, and a dismissed one does not return (Intercom).
- Each suggestion gives one reason, and one press dismisses it (Microsoft HAX, guidelines 8 to 11).
- Learn slowly from dismissals, and say so (HAX, guidelines 13 and 14).
- Interrupt only for decisions. Everything else waits at the edge of attention (calm technology).
- Defaults carry the weight, because few people change settings (Spool, NN/g).
- Each agent has an owner, and unused or ownerless agents are flagged (Microsoft Agent 365).
- An agent drafts, and a person publishes (Linear project updates, Atlassian Rovo).

## How this design was chosen

Three designs were compared. The criteria were the owner's decisions, `AGENTS.md`, the register, the research, and what one branch can show on real models.

| Design | Lens | Verdict |
| --- | --- | --- |
| Workspace crew from existing parts | Reuse | The base. A suggestion is an alert, so it needs no new store, page or route. It is correct that sessions are already named. |
| One coordinator, one queue | Experience | Grafted: readiness on Home, the Set up list, notification defaults, starters and the Weekly Brief. Left out: a suggestion store with an apply route, and a naming agent. |
| Ask first | Governance | Grafted: only recipients change a suggestion, naming is metered, housekeeping runs get no tools, Install Core asks to confirm. Left out: Never, Ask and Allow levels for each kind. |

### Conflicts and how they are resolved

| Conflict | Resolution | Why |
| --- | --- | --- |
| Where a suggestion lives | An alert of kind `suggestion` in the Alerts list, under the existing source filter. No new tab. | DES-071 keeps one attention center. The owner asked to remove duplicate pages. |
| How a suggestion is accepted | Its button opens the page that does the job. That page's own control and permission act. | There is no second write path, so each route keeps its one permission. |
| One press that applies a change, with Undo | Left out. | An applier for each kind would repeat each route's permission check in a second place. |
| Never, Ask and Allow for each kind | Left out. Every kind only suggests. An admin turns a kind off in the spec. | The owner kept two approval modes and rejected a third. A dial would read as one. |
| An agent that names sessions | Not built. Naming already runs on small models. Slice 4 meters and caps it. | `session_titles.go` names every session. A naming agent would duplicate it. |
| The Housekeeper's jobs | Memory, conversation notes, history summaries and triage. It is assigned to nothing. | Each job spends on every turn or alert, so it stays an admin's choice. |
| Setup items | Rows in a Set up list, worked out from state. They are not suggestions. | A setup row is done or not done. It needs no lifecycle, and it shows in one place. |
| Learning from dismissals | A dismissed key returns only on newer evidence, else after 90 days. Slice 6 mutes a kind after three dismissals. | Start with a simple rule, and measure before muting. |
| Who may dismiss | Only a person the suggestion is for. | Today anyone with `alerts:write` who sees an alert with no session can resolve it. |
| How a weekly update is delivered | Through the project's existing post review. Owners publish. | No new delivery kind is needed, and #241 holds. |

### Claims checked while choosing

- The small model already names sessions (`session_titles.go`). The register records this correction.
- The badge count skips Low alerts and alerts with no session (`countAlerts`).
- The Alerts list builds its source filter from the kinds it holds. It keeps an alert with no session when the alert's action names a page.
- `who` narrows only the Mine view. Anyone with `alerts:write` who sees an alert with no session can resolve it. So slice 1 adds a recipient check.
- The entry agent's `read_agent_evals` tool already reads open candidates and hides those from private runs.
- The builder tools cannot change the entry agent, the analyst or the approval agent (`helperProtected`). So Draft a Fix is hidden for those three.

## Decisions

### 1. Three tiers of agents

No tier adds a model picker or a project agent. A project's agent work is the entry agent on a schedule filed in that project.

There is no suggestion agent. A model-free job raises suggestions, and model work starts only on a person's press.

| Agent | Tier | Job | Trigger | Autonomy | Tools | Default |
| --- | --- | --- | --- | --- | --- | --- |
| Humagen, the entry agent (`humagen`) | Workspace | The one coordinator. Answers, calls specialists, builds and changes agents, drafts fixes, writes briefs and weekly updates. | A message that tags no agent. A Draft a Fix press. A schedule a person made. | Acts within the asking person's permissions. An agent change waits for a manager or admin and the eval gate. | No new grant. New context only: a Not installed line in its hints. | In every workspace. Answers once a provider answers. |
| Approval agent (`approver`) | Workspace | Decides held tool calls in Auto sessions. | A held call or question in an Auto session. | Allows, denies with a reason, or asks a person. Never grants more steps or spend. | None. Structured output. | In every workspace. From slice 4 it is a platform role that takes no work. |
| Housekeeper (`housekeeper`, new in slice 4) | Workspace | Memory notes, conversation notes, history summaries and alert triage, when assigned. | After a turn, or when an alert opens, only for a job assigned to it. | Suggests only. Notes wait for review. A triage is a label. | None. Small models, low effort. | Installed beside the approval agent. Assigned to nothing. |
| Workspace maintenance (a job, not an agent) | Workspace | Notices what could be better, and tells the person who can act. | A rating, a failed check, a candidate decision, a settings write. A leader pass every 15 minutes. | Suggests only. It writes nothing but alerts. | No model. Bounded reads of evals, runs, agents and settings. | On. It costs no model call. |
| Weekly Update (the entry agent on a project schedule) | Project | Drafts a project's weekly update from its changes and its open work. | A schedule an owner made with one action. | Its post waits for owner review (`agent_posts: review`). | `project_changes`, with an Open Work section from slice 5. | Off. Offered in the Scheduled sheet, and suggested for an active project. |
| Writer and analyst (Core) | Specialist | Write and publish files. Answer on runs, spend and alerts. | A call from the entry agent, or a tag. | Act and report within the person's policies. | File, publish and web tools. The analyst also has its run tools. | Not installed. Offered in Set up, and named by the Not installed hint. |
| Reviewers (Review) and coder (Code) | Specialist | Review pull requests. Edit and test code in the sandbox. | A mention, automatic review, a tag or a call. | As today. | As today. | Not installed. Review is offered only where automatic review is on. |

The skill runner (`skill-runner`) also becomes a platform role in slice 4. A platform role is never offered as a worker, and the server refuses it as one.

### 2. A suggestion is an alert

#### The object

Workspace maintenance raises a suggestion with `Engine.Raise(tenant, key, alert)`. There is no new store, type or route.

| Field | Value |
| --- | --- |
| `kind` | `suggestion` |
| `rule` | The key: `suggestion/<kind>/<target>`, such as `suggestion/agent.flagged/humagen-writer`. |
| `priority` | Low. A Low alert never counts in the badge. |
| `severity` | Warning. |
| `title` | Plain words with the agent's shown name, such as "Humagen Writer: 2 flagged answers". |
| `body` | Counts by reason only, such as "Incomplete 1, Wrong 1". Never text from a run. |
| `action` | A console path, such as `/agents/humagen-writer/evals`. |
| `agent`, `project` | What the suggestion is about. `Seer.Alert` reads them. |
| `who` | The people it is for. It is never empty. |
| `session` | None. Its button opens a page, not a session. |

#### Kinds

| Kind | Raised when | For | Button | Opens | Done when | Slice |
| --- | --- | --- | --- | --- | --- | --- |
| `agent.flagged` | The agent has open rated-down candidates, or failed online checks on its current revision in 7 days. | The agent's manager, else admins. | Review Feedback | Agent > Evals | No candidate is open and no check failed on the current revision. | 1 |
| `agent.unused` | A workspace-made agent is 30 days old and has no run in 30 days. | Its manager, else admins. | Review Agent | The agent's page | It runs, or it is retired. | 4 |
| `agent.no_manager` | The agent ran 5 times in 30 days, has no manager, and 2 or more people may change agents. | Admins | Assign Manager | Agent controls | A manager is set. | 4 |
| `project.weekly_update` | The project has 5 sessions from 2 people in 14 days, and no schedule. | Its owners | Add Weekly Update | The Scheduled sheet | A schedule exists in the project. | 5 |

The manager is the person Agent controls names, when they may approve changes and see the agent. Otherwise the suggestion is for `role:admin`.

Broken machinery is not a suggestion. From slice 4, maintenance raises a Normal alert of kind `workspace` for it. That alert sits in the recipient's alert session, counts in the badge, and resolves itself. It has five causes:

- A schedule failed 3 times in a row.
- A housekeeping job keeps failing.
- The day's housekeeping cap holds its jobs, or the day's tally cannot be read. It is raised as the first job is held, once each time the cap holds the day (once in each process while the tally cannot be written), and resolves as the day ends or once the day is no longer at the cap (the cap was raised, or the tally reads again; a start given back under the same cap does not count). A spend or token limit that holds housekeeping raises no workspace alert: it is the place's own limit, and its budget alerts already tell it.
- Automatic review paused.
- Automatic review is on while Review is missing.

#### Lifecycle

| State | Entered when | Leaves when |
| --- | --- | --- |
| Open | The pass finds a cause, and no recent dismissal blocks the key. | It is dismissed, snoozed, done or expired. |
| Snoozed | A person it is for snoozes it for a week. | The week ends, and it opens again. |
| Dismissed | A person it is for dismisses it. The dismissal is kept for its key. | Undo opens it again. Newer evidence raises a new one. |
| Done | The pass finds the cause gone, and resolves it as Humagen. | A new cause raises a new one. |
| Expired | It stayed open for 28 days. The pass resolves it, and keeps its key quiet as for a dismissal. | Newer evidence raises a new one. |

#### Where it shows

- In the Alerts list only, under the source "Suggestion". Low rows sort last.
- Never in the sidebar badge, on Home, under an answer, or in Slack.
- It sends no notification. It has no session, so no inbox message is made for it.

#### Accept, dismiss and undo

1. The button opens the page that does the job. The person acts there with that page's own control and permission.
2. The write that removes the cause starts the pass for that target. The row resolves within seconds.
3. The row's check mark reads Dismiss for a suggestion. It sends `PATCH /api/alerts/{id}` with `state: resolved`, and the dismissal is kept.
4. Undo in the existing notice sends `state: open`. The row opens again, and the dismissal is forgotten.
5. The row's ⋯ adds Snooze a Week.

#### Dedupe and caps

- One open alert for each key. `Raise` takes the key in the same write, so two processes raise it once.
- At most 3 open suggestions for each recipient, ranked by evidence count and then by age. A fourth waits until one closes.
- At most 20 open suggestions in a workspace. Workspace alerts from slice 4 have no cap.
- There is no daily cap. A key that returns on newer evidence is not new noise, and the two caps above bound the list.

#### Learning from dismissal

- Slice 1 keeps each dismissal for its key in `pkg/alerts`. A record holds the key, who dismissed it, and when.
- A dismissed `agent.flagged` key returns only for a candidate or failed check newer than the dismissal.
- Every other kind returns only after 90 days. Records are dropped after 90 days, and a tenant keeps at most 500.
- Slice 6 adds muting. Three dismissals of one kind by one person in 90 days mute that kind for them. The Undo notice says so once, and Notifications lists muted kinds with Turn On.

#### Permissions and privacy

| Act | Who | Check |
| --- | --- | --- |
| Raise | Platform code only | No route raises kind `suggestion`. `CreateSession` always sets kind `session`. |
| Read | A person it is for | `alerts:read`, a place in `who`, and `Seer.Alert`. Nobody else sees it, in Mine or in Everyone. |
| Dismiss, snooze or open again | A person it is for | `alerts:write` and a place in `who`. Anyone else gets 404. |
| Act on it | Whoever the page allows | The page's own route, such as `runs:write` to start Draft a Fix. |

- A count includes only runs its recipient may read. A count for a role includes only runs outside private threads.
- A title or body never quotes a message.
- Titles use the agent's display name, else its handle in title case.

### 3. Setup is a list, not suggestions

Since 2026-12-21 this list is a page of its own, Get Started, at `/get-started`, with a tip in the sidebar (DES-174). Since 2026-12-25 it asks one thing a screen (DES-200). The rest of this section is as first decided.

Slice 2 adds Set up as the first section of Workspace settings, at `/settings/setup`. It is built from the project page's `Setup` and `SetupRow`.

| Row | State | Action |
| --- | --- | --- |
| Model provider | "Anthropic answers", "Key unreadable" or "Not set" | Set Up, or Change |
| Writer and analyst | "Not installed" | Install Core, after a confirm that lists their tools |
| Spend limit | Pill "Not set" | Set a Spend Limit: Limits opens with $50 a month and Ask at limit filled in, saved only on Save |
| Notifications | "Off" or the person's setting | Open Notifications |
| Slack or GitHub | "Not connected" | Connect, which opens Apps |
| People | "2 waiting" | Open People |

- A row is worked out from current state. It is done or not done, and it needs no record.
- A row's ⋯ holds Skip. A skip is kept in the person's own tips (`pkg/marks`).
- While a row is open, Workspace settings opens on Set up for a person with `agents:write`.
- The provider redirect in `App.tsx` lands on Set up. It reads `ready` from `GET /api/me`, not whether a provider is declared.

### 4. Defaults

| Setting | Today | New value | Why | How to change | Slice |
| --- | --- | --- | --- | --- | --- |
| Suggestions (`workspace.suggestions`) | None exist. | On for every kind: Low, pulled, capped. | They cost no model call, and they reach only the person who can act. | `enabled: false`, or name kinds in `off`. | 1 |
| Suggestion recipient | None. | The agent's manager, when they may approve changes. Else admins. | The person who can change the agent hears about it. | Agent controls, Manager. | 1 |
| Draft a Fix | Nothing drafts a change. | Only a person's press starts it. | A draft spends model calls and proposes a change to an agent. | Not a setting. | 1 |
| Not installed hint | The entry agent answers with text only. | It names the Store package that would do the job. | The person learns what to install when they need it. | Install the package, or ignore the line. | 1 |
| Readiness on Home | The composer shows when no provider answers. | One title and one action take the composer's slot. | A person learns why before they send. | It clears when a provider answers. | 2 |
| Model key on `humagenctl start` | `-yes` declares no provider. | Start reads `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` and `GOOGLE_API_KEY`, and declares the first one found. | A pasted key in the memory store is lost at restart. | Declare models in `humagen.yaml`, or unset the variable. | 2 |
| Core package | Not installed, and offered nowhere. | Still not installed. Set up offers Install Core with a confirm. | An optional package is a choice. | Agents > Store. | 2 |
| Spend limit | None. | None until a person saves one. Set up offers it prefilled. | A provider key should not run with no ceiling. | Workspace settings > Limits. | 2 |
| Composer starters | They name Store agents, so a new workspace shows none. | Build an Agent, Connect My Tools, and What Can Agents Do Here. Core and Review starters follow their install. | Every workspace has the entry agent. | `branding.starters` | 2 |
| First-run seed | `-yes` seeds a demo project, and the questions seed nothing. | Every path seeds the same alert rule and no demo project. | Two new workspaces should match. | `-seed=false` | 2 |
| Notifications for a new person | Every priority is Off. | Urgent Immediately, Normal Digest, Low Off. Approvals and questions Immediately. | An agent that waits on a person must reach them. | Your settings > Notifications. | 3 |
| Time zone | UTC until the person saves Notifications. | The browser's zone, saved once at first sign-in. | 09:00 should mean the person's 09:00. | Your settings > Notifications. | 3 |
| Agent pickers | The first agent by name, often `approver`. | The workspace default, else the entry agent. Platform roles are never offered. | A platform role has no tools for work. | Pick another agent in the form. | 4 |
| Memory and triage | Off, and the rules label alerts. No built-in agent fits. | Still off. The Housekeeper is preselected when an admin turns one on. | Each spends on every turn or alert. | Agent assignments, or `workspace.memory_agent` and `workspace.triage_agent`. | 4 |
| Session naming | On, on small models, with no meter and no cap. | On, metered as "Session naming", and held to the housekeeping cap. | No model spend should happen outside the ledger. | `workspace.housekeeping` | 4 |
| Tools in housekeeping runs | Title and memory runs get their agent's tools. | Every housekeeping run gets no tools. | A chore only answers. | Not a setting. | 4 |
| Housekeeping cap (`workspace.housekeeping`) | Memory, summaries and approval decisions skip every limit. | The workspace limits apply, plus 2,000 runs and $5 a day. Each job's fallback runs at the cap, and admins get one workspace alert that day. | Background spend needs a ceiling. | `workspace.housekeeping` in the spec file. A Workspace settings > Limits control is still to do. | 4 |
| Weekly Brief and Weekly Update | None. | Offered with one action, and never made silently. | A weekly run spends every week. | Automations, or the Scheduled sheet. | 5 |
| Schedule quick picks | "Every minute" is first, in UTC. | "Weekdays at 9:00" is first, in the person's zone. "Every minute" is last. Runs a day show under When. | The common choice comes first, and the cost is visible. | Any preset, or a cron expression. | 5 |

At the housekeeping cap, these fallbacks run. A session keeps its first-message title. No memory note is written. History keeps only the extract. An approval question goes to the person, so Auto approvals wait. The first job held each UTC day raises one workspace alert to admins that says what stopped and how to raise the cap. Raising the cap mid-day resolves it at the next maintenance pass, and a later hold that day raises it again.

### 5. Screens

| Screen | Change | Slice |
| --- | --- | --- |
| Alerts | A suggestion row: Low, source "Suggestion", a button named by its kind, and a check mark that reads Dismiss. Its ⋯ adds Snooze a Week. It shows no triage panel. | 1 |
| Agent > Evals | Draft a Fix sits at the right of the From feedback heading, for people with `agents:write`. It is hidden for agents the builder tools cannot change. | 1 |
| A session's answer | No change. The Not installed hint is words in the entry agent's answer, never a button. | 1 |
| Home | When agents cannot answer, the composer's slot shows "Agents cannot answer yet" with one action. Nothing else is added. | 2 |
| Workspace settings > Set up | New, as described in decision 3. | 2 |
| Model providers | The env choice lists the names that start found. | 2 |
| Health | A Sandbox row, and memory stores marked "Lost on restart". | 2 |
| Your settings > Notifications | The new defaults, a Browser notifications switch, and the saved zone. | 3 |
| Alerts > Updates | A tab that shows results, deliverables and mentions. Its count stays on the tab. | 3 |
| People | A Waiting view of signed-in people with no role. | 3 |
| Agents | A DataTable with job Tags, the manager, a Health Pill that always shows, "Flagged" counts and one "Last 24h" cell. | 4 |
| Agent assignments | Session naming reads Automatic. Each job shows its runs and spend for 7 days. | 4 |
| Session Details, Who coordinates | Shows the agent that answers the session, with a Tag for where it comes from. | 4 |
| GitHub repository settings | A warn Pill "Review not installed" with Install Review, where automatic review is on. | 4 |
| Automations | The empty state offers Start a Weekly Brief. The form shows the zone and runs a day, and lists no platform role. | 5 |
| Project Scheduled sheet | Weekly Update is its first action. | 5 |
| Home next steps, Notifications | Next steps gain Dismiss in their ⋯. Notifications lists muted kinds with Turn On. | 6 |

### 6. Backend contract

Slice 1 adds no route. It changes these:

| Change | Route, field or file | Permission | Notes |
| --- | --- | --- | --- |
| Alert kind | `AlertKind` gains `suggestion` | None | Regenerate the client with `make client`. |
| Workspace setting | `Settings.suggestions` on `GET` and `PUT /api/settings` | `agents:read`, `agents:write` | A write that leaves it out keeps the stored value. |
| Protected agents | `GET /api/agents` gains `protected` | `agents:read` | The agents the builder tools may not change. |
| Change a suggestion | `PATCH /api/alerts/{id}` | `alerts:write` | Only a person it is for. Others get 404. Resolved keeps a dismissal, and open forgets it. |
| Acknowledge | `POST /api/alerts/{id}/ack` | `alerts:write` | The same recipient rule. |
| List | `GET /api/alerts` | `alerts:read` | A suggestion is listed only for the people it is for. |
| Count | `GET /api/alerts/count` | `alerts:read` | No change. Low alerts are never counted. |
| Spec | `workspace.suggestions: {enabled: true, off: []}` | The file | Documented in `docs/reference/spec.md` with a tested example. An unknown kind in `off` is an error. |
| Maintenance | `internal/platform/workspace_maintenance.go`, and the leader singleton "workspace maintenance" | None | It reads at most 200 agents, 50 candidates for each, and 200 check results for each. |
| Dismissals | `pkg/alerts`, records under `dismissed/<hash>` | None | At most 500 for each tenant, dropped after 90 days. |
| Tools | None new | None | The entry agent's hints gain Not installed lines. Its spec and hash do not change. |

Later slices change these:

| Change | Permission | Slice |
| --- | --- | --- |
| `GET /api/me` gains `ready: {ok, cause}`, where the cause is `no_provider`, `key_unreadable` or `sandbox_down`. | Any signed-in person | 2 |
| `POST /api/me/tell-admin` raises one workspace alert to admins, at most once a day for each person. | `runs:read` | 2 |
| `humagenctl start` adds the three model key variables to its secret references. | None | 2 |
| `GET /api/people?view=waiting` lists signed-in people with no role, and the group that would grant each role. | `people:read` | 3 |
| `AlertKind` gains `workspace`. | None | 4 |
| `workspace.housekeeping: {daily_runs: 2000, daily_spend_micros: 5000000}` | The file. A Limits control for `billing:write` is still to do. | 4 |
| Schedules, handoffs, client defaults and GitHub rules refuse a platform role with 400. | Each route's own | 4 |
| A schedule gains `timezone`. | `schedules:write` | 5 |
| `project_changes` gains an Open Work section, at most 50 rows. | A run tool | 5 |
| `PUT /api/preferences` gains `muted_suggestions`, at most 16 kinds. | The person's own | 6 |
| `record_outcome` gains `next_actions`, at most 8, each one line. | A run tool | 6 |

## The first slice

One branch, from a fresh `origin/main`. It proves the suggestion path on real models, from a rating to an approved fix.

### What it builds

1. The contract: `AlertKind` gains `suggestion`, `Settings` gains `suggestions`, and the agents list gains `protected`. Then `make client`.
2. The spec field `workspace.suggestions`, applied to the workspace's settings at start, with a tested example.
3. Dismissal records in `pkg/alerts`: record, read and forget one for a key. They are bounded and expire.
4. Workspace maintenance with one kind, `agent.flagged`. Events start it after a rating, a failed check and a candidate decision. A leader pass runs every 15 minutes.
5. The caps, the 28-day expiry, the recipient rule and its change when a manager changes. Triage skips suggestions.
6. Alert routes: a suggestion is listed, changed and acknowledged only by the people it is for.
7. Entry hints: a Store agent that is not installed and strongly matches the message adds its Not installed line.
8. Console: the suggestion row, Draft a Fix on Agent > Evals, and `builderSession` posting the brief. All words live in `copy.ts`.
9. Docs: the status table, a DES-153 row, the session alerts guide and `spec.md`.

The Draft a Fix brief is the person's own message. It asks the entry agent for these steps:

1. Read the feedback with `read_agent_evals`, and name the pattern in one or two sentences.
2. If the agent has no suite, write cases with explicit checks with `write_eval_suite`.
3. Preview one change with `preview_agent_change`, and show the change card.
4. Apply it only after approval.

The brief carries the steps, so the entry agent's prompt does not change in slice 1.

### What it leaves out

Set up, readiness, the Housekeeper, the other suggestion kinds, muting, and the notification defaults wait for later slices.

### Tests

| Package | Tests |
| --- | --- |
| `pkg/alerts` | `TestADismissalIsKeptPerKey`, `TestDismissalsAreBoundedAndExpire`, `TestForgettingADismissal`, `TestDismissalsAreTheirTenantsAlone` |
| `internal/platform` | `TestARatingWithAReasonRaisesASuggestionForTheManager`, `TestASuggestionCountsOnlyWhatItsReaderMayRead`, `TestASuggestionResolvesWhenItsCandidatesAreDecided`, `TestADismissedSuggestionReturnsOnlyOnNewerEvidence`, `TestSuggestionsAreCapped`, `TestASuggestionExpiresAfter28Days`, `TestTheSpecTurnsAKindOff`, `TestTriageSkipsSuggestions`, `TestAFailedPassNeverFailsTheRating`, `TestTheEntryAgentNamesAMissingPackage` |
| `internal/httpapi` | `TestOnlyItsRecipientsSeeASuggestion`, `TestOnlyItsRecipientsChangeASuggestion`, `TestUndoForgetsTheDismissal`, `TestTheCountNeverIncludesASuggestion`, `TestAnotherTenantsSuggestionIsNotFound` |
| Console DOM | The row says Review Feedback and Dismiss. Draft a Fix shows for `agents:write` and hides for protected agents. The brief goes to the existing manage session. |

### Demo on real models

1. Export `ANTHROPIC_API_KEY`. Run `make start` in a terminal, and take the Anthropic preset.
2. On Home, send "Write a one-page launch plan as a document". The entry agent says the writer is not installed, and names the Core package.
3. Open Agents > Store, and install Core. Ask again. The entry agent calls the writer, which publishes the plan.
4. Rate the answer Not helpful, with the reason Incomplete: "Include the owner and the next review date."
5. Open Alerts. One Low row reads "Humagen Writer: 1 flagged answer", with source Suggestion and the button Review Feedback. A failed online check adds to the count. The sidebar badge does not change.
6. Press Review Feedback, then Draft a Fix. The writer's manage session opens with the brief.
7. The model reads the feedback and writes a check for an owner and a review date. It shows the change card with scores before and after.
8. Approve the change. Revisions shows the new revision. Add the candidate to the suite. The Alerts row resolves within seconds.
9. Rate a second answer down, and dismiss the new row. Undo opens it again, and Dismiss closes it again.
10. Rate a third answer down. The row returns, because its evidence is newer than the dismissal. A pass with no newer evidence keeps it closed, as the tests show.
11. Stop, and run `make start` again with the OpenAI preset and `OPENAI_API_KEY`. Repeat steps 2 to 8.

Capture Alerts and Agent > Evals before and after, at 1280x800 and 390x844, in light and dark. Write the results as text in the draft pull request, and keep the screenshots in the local library. Merge only after an adversarial review that a second agent validates, and green CI.

## Phasing

| Slice | Name | It builds | Gaps |
| --- | --- | --- | --- |
| 1 | Suggestions on alerts | The suggestion path, `agent.flagged`, Draft a Fix, dismissal records, the recipient rule, the Not installed hint. | `crew-feedback-misrouted`, `crew-no-fix-proposals`, `crew-proposals-scattered`, `crew-declines-not-remembered`, `first-core-missing` |
| 2 | Day one tells the truth | `ready` on `GET /api/me`, the Home readiness title and Tell an Admin. Set up, model keys on start, starters, Health rows and one first-run seed. | `first-readiness-unknown`, `first-core-missing`, `first-admin-setup-list`, `first-no-spend-limit`, `first-env-key-ignored`, `first-starters-empty`, `first-health-says-fine`, `first-seed-drift` |
| 3 | Reach the person | Notification defaults, deliveries on every page, the browser notification tip, the zone at first sign-in, Alerts > Updates, People waiting. | `first-notify-nothing`, `supervise-ping-when-away`, `first-timezone-utc`, `nav-inbox-no-destination`, `first-no-role-dead-end` |
| 4 | Crew hygiene | Platform roles, the Housekeeper, no tools in housekeeping, and metered naming with caps. Workspace alerts, two hygiene kinds, Agents on DataTable and Who coordinates. | `crew-system-agents-offered-as-workers`, `first-housekeeping-off`, `crew-housekeeping-uncapped`, `crew-nobody-watches-workspace`, `crew-roster-hides-jobs`, `nav-agents-empty-columns`, `crew-agents-list-breaks-rules`, `crew-coordinator-shows-wrong-agent` |
| 5 | The project week | Weekly Update, Open Work, `project.weekly_update`, the Weekly Brief, schedule zones, quick picks. | `project-weekly-update`, `crew-no-brief-by-default`, `project-schedule-defaults`, `project-coordinator-open-work` |
| 6 | Learning | Kind muting and Dismiss on Home next steps. Proposed next actions in Action items. Use This Priority and Not Right on triage. | `crew-declines-not-remembered`, `crew-triage-cannot-be-applied`, `project-no-work-list` |

Slice 5 needs schedule zones and Alerts > Updates. Until both land, a brief runs on UTC and its result is a session in Recents.

## Risks

1. **Noise.** Low rows still lengthen an admin's Alerts list. Caps, expiry, dismissal records and Low sorting limit it. Measure dismissals for each kind before adding a kind.
2. **Shared rows.** A role recipient shares one row, so one admin's Dismiss hides it for all admins. The Done view names who dismissed it.
3. **Fix quality.** One or two ratings can overfit a prompt. The brief asks for explicit checks first, the gate blocks a measured regression, and a manager approves.
4. **Hot paths.** Maintenance runs after ratings and decisions. It runs in the background, reads one agent, and never fails the write that started it.
5. **Alert capacity.** A tenant keeps 1,000 alerts, and the oldest resolved ones are dropped first. Dismissal records live apart, so a dropped row does not lose its dismissal.
6. **A change in behavior.** The Everyone view no longer shows a suggestion to people it is not for. Only its recipients may change it.
7. **Custom policies.** A policy file with no `admin` role leaves `role:admin` with nobody in it. The pass then skips that suggestion and logs it once.
8. **False hints.** The word match can name Core for an unrelated message. Only a strong match adds the line, and the line is words, never a button.
9. **Cap values.** The slice 4 caps are estimates. At the cap, Auto approval questions go back to people, which heavy Auto users will notice.
10. **Older consoles.** The `AlertKind` change needs `make client`. An older console shows an unknown kind by its capitalized name.
11. **A new usage line.** Metering naming in slice 4 adds a "Session naming" line that people have not seen.

## How this honors the owner's decisions

| Decision | How this RFC keeps it |
| --- | --- |
| Home shows only the greeting and the composer (2026-11-21). | Nothing is added to Home. Readiness takes the composer's own slot. Starters stay in the + menu. Next steps gain only Dismiss. |
| Alerts is the one attention center (DES-071). | Suggestions are alerts in the Alerts list. There is no Suggestions page, tab or sidebar entry. |
| One control per job, a stable layout, and no duplicate pages (2026-11-20 and 21). | Each suggestion shows in one place. Dismiss is the row's existing check mark. Set up reuses `SetupRow`. |
| Auto and Ask are the only approval modes (2026-11-21). | There is no dial for each kind. A cap falls back to asking a person. |
| People pick agents, not models (2026-11-07). | No model picker is added. The Housekeeper's models are part of its definition. |
| Agents are independent of projects (#251), and projects have no tabs (#272, DES-082). | No project agent is added. Weekly Update is a schedule in the existing Scheduled sheet. |
| Every run is a session and posts only to a chosen place (#241). | Weekly runs are sessions. Their posts wait for owner review. |
| Automations hold scheduled work, and background work stays in its session (DES-088). | Maintenance is platform work, not a session's background item. Briefs are automations. |
| The Workbench shows one coordinator (DES-093). | The entry agent stays the one coordinator. Who coordinates shows the agent that answers. |
| No control or "Worked for" line under an answer, and no Reply (DES-031, DES-086, DES-087). | The Not installed hint is words. Draft a Fix lives on Agent > Evals. |
| No Side Chat (DES-089). | A fix is drafted in the agent's manage session, which is a normal session. |
| No arrows beside menu words (DES-096). | No new dropdown is added. Snooze a Week is a plain menu row. |
| Agents are shown by a proper name (DES-086). | Suggestion titles use the agent's shown name. |
| Nothing that waits on a person moves. | Suggestion rows are still. No new motion is added. |
| Keep the palette, with shadcn/ui as the one vocabulary. | Only existing Pill tones and components are used. |
| Automatic review is off by default (DES-092). | Install Review shows only where someone turned automatic review on. |
| Optional packages are installed by choice. | Core is offered and named, and never installed silently. |
| Production is live and denies by default. | Nothing is granted, installed, spent or posted without a person's press. |
| Production uses Anthropic and OpenAI through workload identity. | Reading model keys from the environment applies only to `humagenctl start` on loopback. |

## Open questions

The owner settled these on 2026-12-10, each as built.

1. Suggestions stay in the Alerts list as a source, with no tab of their own. Confirmed.
2. Every kind only suggests, with no Never, Ask and Allow dial. Confirmed.
3. New people start on Urgent Immediately, Normal Digest and Low Off, with approvals Immediately. This changes the documented Off default, as the upgrade note says. Confirmed.
4. A role recipient shares one row, so one admin's Dismiss hides it for all admins. Accepted: a row for each person waits until admins ask for it.
5. Metering naming adds a "Session naming" usage line and a cap. Confirmed.
6. Tell an Admin takes `runs:read`, so a viewer can use it once a day. Confirmed.
7. Alerts > Updates (slice 3) and Set up as the provider redirect's target (slice 2). Both confirmed.

Settled with them:

- Setup does not ask for an admin group. Since #756, primary sign-in refuses group role mappings, so a grant names the person ID that People > Waiting shows.
- New, Search and the places stay above the sidebar's sessions (DES-074, DES-160).
- People > Waiting is readable with `people:read`, so viewers see it. It shows names and person IDs, never an address, as the directory does.
- A project owner may add a member by email address, as by handle or name. Only an owner is told whom it names, and the entry is kept by the person's subject.
