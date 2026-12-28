# Console visual evidence

`make screens` builds a fresh local server and console, preserves development
sign-in and the deterministic local model, and captures the canonical session
interface. No live OAuth connection or model provider is used.

The `Console screens (light)` and `Console screens (dark)` CI jobs each capture
focused states at 390, 480, 768, 1024 and 1280 pixels wide: the ten navigation
entries, Home's strip of recent artifacts (answered in the browser, since nothing
publishes one offline), the Audit page over generated records (changes and break-glass
reads, answered in the browser, since nothing seeds a read), coordinator recommendations
on Home, scoped skill discovery on Home, approval for one reply, the composer with attachments, retained uploads in a reloaded
session, composer and session menus, feedback, all four Details sections, Details at rest with how full its context is (`session-details`), a session's Memory and Instructions, each in the window its row in Details opens (`session-details-memory`, with a change waiting; `session-details-memory-history`, a kept one with what happened to it open; `session-details-instructions`), a project's instructions being written in the same window (`project-instructions`), suggested memories on the Memory page and an agent's own (`memory-suggested`, `agent-memory-suggested`), checking that the words keep their width and Approve ends the row, the header's one menu of views (`session-more-views`), the session's pane walked from Details through the Workspace's files and each tab of its strip, checking from 1024px that neither the pane nor the conversation moves (`session-pane-tabs`), an
actual parked approval, a review v2 answer, a session's handoff asking about its previous
coordinator (`session-handoff`) and one whose send failed (`session-handoff-failed`), and an answer given at the agent's
step limit (`session-step-limit`) a run that failed there (`session-step-limit-failed`), and Usage with that
run as its own series (`usage-step-limit`). `sidebar-sources` dresses the
sidebar, in the browser only, with sessions from Slack, GitHub, a schedule and the
console, two pinned, one selected and one hovered, beside the keyboard-focused
conversation; `sidebar-selection` selects a range in Recents, and `sessions-selection` selects the loaded Sessions table rows. `sidebar-resized` drags the sidebar's edge wider; `session-log-focus` is that
focus alone. A child session, alert and
scratchpad files are created through the real session APIs. `session-shared` is a
session shared in Launch, with its menu open. `my-computer` shows what the reader's
computer started with and `my-computer-waiting` one with no room yet, both dressed in the
browser, since the fixture has no sandbox to run one in. `side-thread-draft` is a new side
thread on that session's answer, `side-thread-beside` one opened there with the answer's
own button, and `side-thread` the same one as a page. The fixture opens it through
`POST /api/v1/sessions/{id}/side`. A server without side threads leaves those three out. `share-restricted-channel`
opens Share on a private conversation with `#pricing` chosen, a channel restricted to
the reader; a server without restricted channels creates it open. Details assertions
check modal behavior below 1024 and composer reflow beside the desktop pane.
The inline-code session replays the confirmed clipped message and a long path;
every rendered code fragment must stay inside its paragraph's text column.

`notifications-muted` lists two muted suggestion kinds with Turn On, and
`project-action-items` shows Launch's Action items with one the agent proposed;
both are dressed in the browser only, since the fixture dismisses no suggestions
and the local model proposes no next actions. `alerts-triage` checks an open alert's facts and
Mark Suggestion Wrong in its card, and `home-next-actions` checks the step's ⋯ (RFC 0019 slice 6).

`people`, `people-waiting`, `people-role-picker`, `people-role-given` and
`people-role-refused` show an admin giving roles, dressed in the browser, since
development sign-in has one person and no roles to give (DES-194). `people-invites`,
`people-invite`, `people-invite-blocked` and `people-invite-link` show them inviting
someone, and `join`, `join-code`, `join-waiting` and `join-expired` the page the invite's
link opens for a person with no role, dressed in the same way (DES-195).

`artifacts-storage` shows storage totals with personal and named project rows.
`sessions-agent-alignment` shows known and legacy agent names in the Sessions table.

The canonical artifact state is `artifacts` at `/files?tab=deliverables`.
`connections` is Settings, Apps: a row for every app the workspace answers through, whose
switch must share its name's line at every width. `app-setup` is the drawer that adds
one, before anything is typed. `app` is one app's page, a single column
with no tabs, and `app-capabilities` one of the pages its rows open. `connections-mcps` is
Plugins. Session
rows must remain native links so modified clicks and opening another tab work.
`settings-accounts`, `settings-accounts-needs-grant` and
`settings-accounts-linked-needs-grant` dress Connected accounts in the browser
only, since nothing links an account offline: GitHub ready to link, then the
GitHub row's warning to a person whose subject may not start runs, before and
after linking.

The session suite builds `fixture-host`, which runs the normal Humagen serve and
development-auth path with the existing in-memory GitHub API. One client grants
only `github_read_context` for the fixture repository. The reviewer reads that
context through the actual runtime before returning v2 with its pinned commit;
seeding refuses a host-rejected review or a missing recorded evidence step.
The fake is confined to this executable and never changes production provenance.

Artifacts are named `console-screens-light` and `console-screens-dark`. Each
contains its theme directory with:

- `index.html`: labeled side-by-side images, including full-height captures.
- `report.json`: screen, path, viewport, image and structural layout problems.
- `metadata.json`: tested source SHA, PR head SHA, expected states and sizes,
  captured count, completion and pass flags.
- `<WIDTH>x<HEIGHT>/<state>.png`, plus optional `.full.png`.
- A `.failure.png` and `.failure.json` when a scripted interaction fails.

Relative `SCREENS_OUT` paths resolve from the repository root, matching the CI
upload location even when `pnpm --filter` runs the script from this package.

Reports update after every state. A partial artifact is diagnostic evidence;
acceptance requires `complete: true`, `passed: true`, the expected count for all
five widths in both themes, and visual inspection of the final tested commit.
The checks measure overflow, text overlap, drawer overlap, targets, gutters, field text size, where each eye that shows and hides stands, and whether
the marks that start a transcript's lines share one centre line, each decision's on the first line of its words.
They do not replace visual review or live-provider validation.

The runner accepts `SCREENS_VIEWPORTS`, `SCREENS_COLOR_SCHEME`, `SCREENS_OUT` and
`SCREENS_ONLY`. Set `SCREENS_SAFE_AREA=59,34` to simulate phone status and home indicator insets. Filtered captures record their smaller expected set, so they
must not be described as full acceptance. `SCREENS_SUITE=legacy` retains the
historical screen and showcase fixtures; it is not final session-UI evidence.

Offline script validation, without launching a browser:

```sh
pnpm --filter @humagen/screens typecheck
pnpm --filter @humagen/screens test
go test ./scripts/screens/fixture-host
```
