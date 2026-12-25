# Session view: where things go, and what is new

2026-12-24. Read against `origin/main` at v0.336.0, with #1012. **Built** is
in the change that adds this page. **Proposed** is not built.

## Principles taken, not the layout

| Seen in Claude | Principle | In Humagen |
|---|---|---|
| A New view that is one question and a box | Ask one thing first | Holds already: `HomePage.tsx`, three controls under the box |
| A side panel that can be hidden | Facts beside the work, not in it | Holds already: Details |
| One line per stretch of work | Fold what went well, keep what did not | Holds already since #1006 (`foldWork`, DES-183) |
| New-reply pill, New line, scroll to end | Never move the reader; say what they missed | **Built**, for several agents |
| Stop in the fixed composer | One place to stop, always there | Holds already; **built**: it says who, and Send stays |

## What goes where

| Place | Holds | Change |
|---|---|---|
| New | Question, box, project, environment, repositories. The rest in + | None |
| Session header | Where it is, its title, Details, one menu | Holds already since #1012 |
| Conversation | Messages, work as one line, questions, failures with Retry | **Built**: news, line, scroll |
| Beside it (Details) | Who is at work, what waits, background tasks, context, connectors, memory | **Built**: Needs you on tasks |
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

## Limits of this work

- The demo's server is in the page. No real server, model or Slack was used.
- Seen in Chrome only. Safari and a real phone were not checked.
