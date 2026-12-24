# Session view: where things go, and what is new

2026-12-24. Read against `origin/main` at v0.336.0, with #1012 and #1016. **Built** is
in the change that adds this page. **Proposed** is not built.

## Principles taken, not the layout

| Seen in Claude | Principle | In Humagen |
|---|---|---|
| A New view that is one question and a box | Ask one thing first | Holds already: `HomePage.tsx`, three controls under the box |
| A side panel that can be hidden | Facts beside the work, not in it | Holds already: Details |
| One line per stretch of work | Fold what went well, keep what did not | Holds already since #1006 (`foldWork`, DES-183) |
| New-reply pill, New line, scroll to end | Never move the reader; say what they missed | **Built**, for several agents |
| Stop in the fixed composer | One place to stop, always there | Holds already; **built**: it says who, and Send stays |
| Instructions and Memory beside the session | Show what is kept, where, and let people adjust it | **Built**, with today's API |

## What goes where

| Place | Holds | Change |
|---|---|---|
| New | Question, box, project, environment, repositories. The rest in + | None |
| Session header | Where it is, its title, Details, one menu | Holds already since #1012 |
| Conversation | Messages, work as one line, questions, failures with Retry | **Built**: news, line, scroll |
| Beside it (Details) | Who is at work, what waits, background tasks, context, connectors, instructions and memory | **Built**: the last, as rows of Environment after the Memory row #1012 made, and Needs you on tasks |
| Deeper | Files, changes, computers, artifacts, one run's memory, the Library | **Proposed 2** |

## Several agents are not one

| | Claude, one agent | Humagen, several |
|---|---|---|
| New reply | Always at the end | Can end above the reader: the pill says up or down |
| Who | Obvious | Named, with marks; a question names the agent that asks |
| Still working | Hides nothing | Hid new replies on `main`; now both show |
| Stop | One thing | All in the session, whoever started it. One agent: its ring. One task: its row |

Stop's scope is as it was. Its label now lists the agents and background tasks.

## Tasks and agents

| | Task | Agent | Run |
|---|---|---|---|
| Is | Work asked for, with an end | Who does it | One go at it |
| Lives | Until done, stopped, failed or out of time | Always | Minutes |
| Record | `pkg/background`: text, owner, state, limit, result | `pkg/agents` | The run ledger |
| Stop means | The work ends | Nothing: an agent is not stopped, its run is | That go ends |

Keep the task as the unit. One agent can hold several, and a goal or a watch is
many runs. Making each background agent a unit would lose both.

The gap: `agent` with `background: true` starts a run with no task record
(`internal/platform/agent_tool.go`), so it is not in Background tasks. Read in the
code, not exercised.

## Status and failures

One order everywhere: **needs you** (amber), **failed** (red), **working**, then the rest
in muted text. Built for the pill and for background tasks; Details had it for agents.

## Next, in order

1. **Send `waiting` on a background task from the server.** The console now reads each
   working task's run to know, every 5 seconds while Details is open. One field
   replaces that. Then count it on Details.
2. **One set of tabs beside the conversation.** Two panes with two strips share one
   place today: `workbench.ts` (Details, Computers, Terminal, Changes) and `pane.ts`
   (Sandboxes, Files, Scratchpads, Memories, Artifacts). The header is Details and one
   menu since #1012; the panes are still two. Every address keeps working.
3. **Give handed-over agent work a task record**, so it is listed, bounded and stopped
   as other background work is.
4. **Session instructions.** Not supported today: no field, route or prompt layer.
   Worth having, since people now write them as notes, which no agent has to follow.
   They would sit after the project's, be written by people who may post, be seen by
   everyone who reads the session, and change no approval, limit or access. The demo
   draws it as a proposal that saves nothing.
5. **Record which notes an answer was given**, so "available" can become a fact.

## Instructions and memory: supported or not

| Action | Today | Permission, as the server has it |
|---|---|---|
| See instructions by scope | Yes, through the turn preview | `projects:read` |
| Edit project, agent or personal instructions | Yes, on their own pages. The pop-up links there | Theirs |
| See notes by scope | Yes | `runs:read`, `projects:read`, `agents:read` |
| Edit a project's, agent's or own note | Yes | `projects:write`, `agents:write`, `runs:write` |
| Edit a session's note | No route. Approve and delete only; the API can also add | `runs:write` |
| Say a note was sent | No. Shown as "kept here" | |
| Session instructions | No | |

## Limits of this work

- Which notes an answer received is not recorded. A note's use count is a total over
  all sessions. The turn preview is composed with no session, so it holds none of a
  session's notes.
- Since #1016 a turn's context, `memory_search` and installed files follow one rule:
  an expired note is left out, and a person's own notes reach only answers they alone
  read. The pop-up says so. It does not say when the read policy holds notes back.
- A session with no notes has no Memory row (#1012), so its pop-up opens from
  Instructions.
- The demo's server is in the page. No real server, model or Slack was used.
- Seen in Chrome only. Safari and a real phone were not checked.

## Overlap

| Work | Shares |
|---|---|
| Inbox alerts, #1011 (merged) | `copy.ts` (other blocks), `design-requirements.md` (DES-186). Both write `pkg/spec/copy_keys_generated.go`: run `pnpm welcome-copy` again on `main` |
| Memory rules, #1016 (merged) | Wording follows it. Nothing on the server changes here |
| Session header and Details, #1012 (merged) | Memory stays its one row. This adds the window that change left out |
| Integrated local demo | Runs a combined copy. Its reports on keys, guards and wording are settled here |
| Apps, #1010 (merged) | `copy.ts`, and DES-185 |
