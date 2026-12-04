import {
  AgentList,
  ApprovalCard,
  AttachmentView,
  ClarificationCard,
  FailureAlert,
  Home,
  InboxView,
  MailboxView,
  MessageView,
  NoticeView,
  RequestView,
  SessionNotices,
  SystemAlertView,
  TurnView,
} from "@humagen/components";
import type { Turn, TurnEvent } from "@humagen/core";
import { ActionId } from "@humagen/core";
import * as fx from "@humagen/core/fixtures";
import {
  alertCard,
  amountModal,
  approvalCard,
  approvalCarousel,
  askForm,
  type Block,
  connectionAlertMessage,
  feedbackModal,
  type NativeBlocks,
  nativeBlocks,
  type Placement,
  questionContainer,
  replyModal,
} from "@humagen/renderslack";
import type { ReactElement } from "react";

/**
 * Every fixture in @humagen/core/fixtures, as something postable. Names match
 * the fixture exports: `pnpm sandbox post waitingTurn`.
 */
export interface Postable {
  name: string;
  element: ReactElement;
  placement?: Placement;
}

const isTurn = (v: unknown): v is Turn =>
  typeof v === "object" && v !== null && "tasks" in v && "agent" in v;

export function registry(): Postable[] {
  const out: Postable[] = [];
  for (const [name, value] of Object.entries(fx)) {
    if (isTurn(value)) {
      out.push({ name, element: <TurnView turn={value} /> });
    } else if (typeof value === "object" && value !== null && "type" in value) {
      const v = value as { type: string };
      if (v.type === "approval") {
        out.push({ name, element: <ApprovalCard turnId="sandbox" approval={value as never} /> });
      } else if (v.type === "clarification") {
        out.push({
          name,
          element: <ClarificationCard turnId="sandbox" clarification={value as never} />,
        });
      } else if (v.type === "command" || v.type === "code") {
        out.push({ name, element: <AttachmentView attachment={value as never} /> });
      }
    }
  }
  for (const [key, notice] of Object.entries(fx.notices)) {
    out.push({ name: `notices.${key}`, element: <NoticeView notice={notice} /> });
  }
  for (const [key, notice] of Object.entries(fx.runtimeNotices)) {
    out.push({ name: `runtimeNotices.${key}`, element: <NoticeView notice={notice} /> });
  }
  for (const [key, artifact] of Object.entries(fx.artifacts)) {
    out.push({ name: `artifacts.${key}`, element: <AttachmentView attachment={artifact} /> });
  }
  for (const [key, session] of Object.entries(fx.sessions)) {
    out.push({ name: `sessions.${key}`, element: <SessionNotices session={session} /> });
  }
  for (const [key, alert] of Object.entries(fx.systemAlerts)) {
    out.push({ name: `systemAlerts.${key}`, element: <SystemAlertView alert={alert} /> });
  }
  // The Home tab, as views.publish sends it: one per fixture variant.
  for (const [key, model] of Object.entries(fx.homes)) {
    out.push({ name: `homes.${key}@home`, element: <Home home={model} />, placement: "home" });
  }
  out.push({ name: "inbox@home", element: <InboxView items={fx.inboxItems} />, placement: "home" });
  out.push({
    name: "mailbox@home",
    element: <MailboxView messages={fx.mailMessages} />,
    placement: "home",
  });
  // One message per way of resolving, as it would arrive in a DM.
  for (const message of fx.mailMessages) {
    out.push({ name: `mail.${message.id}`, element: <MessageView message={message} /> });
  }
  for (const [key, failure] of Object.entries(fx.failures)) {
    out.push({
      name: `failures.${key}`,
      element: <FailureAlert turnId="sandbox" failure={failure} />,
    });
  }
  // A host with nowhere to send a report or keep a rating leaves those controls out.
  out.push({
    name: "failedTurn.noReport",
    element: <TurnView turn={fx.failedTurn} capabilities={{ report: false }} />,
  });
  out.push({
    name: "doneTurn.noFeedback",
    element: <TurnView turn={fx.doneTurn} capabilities={{ feedback: false }} />,
  });
  // The message a thread hangs from: a name, then a Slack mention.
  out.push({ name: "request", element: <RequestView {...fx.request} /> });
  out.push({
    name: "request.mention",
    element: <RequestView by="<@U0SANDBOX>" text="what is <@U0SANDBOX> doing & why?" />,
  });
  out.push({ name: "agentList", element: <AgentList agents={fx.agentList} /> });
  out.push({ name: "agentList.empty", element: <AgentList agents={[]} /> });
  out.push({
    name: "failures.rate_limited@modal",
    element: <FailureAlert turnId="sandbox" failure={fx.failures.rate_limited} />,
    placement: "modal",
  });
  return out;
}

/** Views built outside the component tree (modals a host opens itself), validated like any fixture. */
export function views(): { name: string; view: object }[] {
  return [
    { name: "feedback.up@modal", view: feedbackModal({ turnId: "turn-1", rating: "up" }) },
    { name: "feedback.down@modal", view: feedbackModal({ turnId: "turn-1", rating: "down" }) },
    { name: "ask@modal", view: askForm() },
    {
      name: "reply.mention@modal",
      view: replyModal(
        { inbox: "in-7", part: "p1" },
        { context: "Dana mentioned you in Globex › #renewals" },
      ),
    },
    { name: "reply.question@modal", view: replyModal({ run: "r-1", question: "q-1" }) },
    {
      name: "amount.usd@modal",
      view: amountModal({
        action: { id: ActionId.raiseBudget, payload: { turnId: "m-limit", target: "spend" } },
        unit: "usd",
        above: 250,
      }),
    },
    {
      name: "amount.runs@modal",
      view: amountModal({
        action: { id: ActionId.raiseBudget, payload: { turnId: "m-runs", target: "runs" } },
        unit: "runs",
        above: 200,
        initial: 300,
      }),
    },
  ];
}

/**
 * Slack's own blocks for what waits on a person (renderslack `native.tsx`),
 * each with the section layout posted in its place: both must validate.
 */
export function natives(): { name: string; blocks: Block[]; placement?: Placement }[] {
  const plain = { ...fx.pendingApproval, editable: false };
  const second = { ...fx.secondApproval, rememberable: false };
  const at = { turnId: "sandbox" };
  const alert = fx.mailMessages.find((m) => m.id === "m-alert");
  const knowledge = {
    id: "al-1",
    kind: "knowledge",
    severity: "warning",
    priority: "normal",
    state: "open",
    agent: "humagen-builder",
    title: "2 documents you own in HR policies are stale",
    body: "Update or replace them, or hand them to someone who owns them now: Leave policy 2023 (old, unowned), Travel policy (superseded).",
    action: "/knowledge/hr-policies",
  };
  const resolve = { id: ActionId.acknowledge, payload: { turnId: "m-alert", target: "p1" } };
  const cases: [string, NativeBlocks, Placement?][] = [
    ["approvalCard", approvalCard(plain, at)],
    ["approvalCard.more", approvalCard(fx.pendingApproval, at)],
    ["approvalCard.approved", approvalCard(fx.approvedApproval, at)],
    ["approvalCard.denied", approvalCard(fx.deniedApproval, at)],
    [
      "approvalCard.judged",
      approvalCard(
        {
          ...plain,
          preview: [],
          judgement: { decision: "ask", reason: "Production needs a person" },
        },
        at,
      ),
    ],
    ["approvalCard.auto", approvalCard(fx.pendingApproval, { ...at, offerAgent: true })],
    // Arguments that are an object and an array: the instructions as their own
    // block when they do not fit a card, and short checks on the card.
    [
      "approvalCard.objectArgs",
      approvalCard(
        {
          type: "approval",
          id: "q-prompt",
          summary: "Apply these shared instructions after every agent's sampled evals pass?",
          tool: "set_workspace_prompt",
          args: {
            config: {
              platform: "You are Humagen, a workspace of agents that work with people.",
              workspace:
                "Answer in the language the person writes in.\n\nLead with the answer, then the evidence.",
              slack_word_budget: 300,
            },
          },
          decision: { kind: "pending" },
        },
        at,
      ),
    ],
    [
      "approvalCard.arrayArgs",
      approvalCard(
        {
          type: "approval",
          id: "q-checks",
          summary: "Add the case?",
          tool: "add_recorded_eval_case",
          args: { checks: [{ kind: "contains", value: "Source:" }] },
          decision: { kind: "pending" },
        },
        at,
      ),
    ],
    ["approvalCarousel", approvalCarousel([plain, second], { ...at, offerAgent: true })],
    // A call with a long value is out of the list, on its own card under it.
    [
      "approvalCarousel.withLong",
      approvalCarousel(
        [
          plain,
          second,
          {
            type: "approval",
            id: "q-long",
            summary: "Apply these shared instructions after every agent's sampled evals pass?",
            tool: "set_workspace_prompt",
            args: {
              config: {
                workspace: `${"Lead with the answer, then the evidence. ".repeat(80)}End.`,
              },
            },
            decision: { kind: "pending" },
          },
        ],
        { ...at, url: "https://platform.example.com/sessions/s1" },
      ),
    ],
    ...(alert
      ? [["systemAlert", nativeBlocks(<MessageView message={alert} />)] as [string, NativeBlocks]]
      : []),
    [
      "alertCard.knowledge",
      alertCard(knowledge, { consoleUrl: "https://platform.example.com", resolve }),
    ],
    [
      "alertCard.knowledge@home",
      alertCard(knowledge, { placement: "home", resolve, session: "https://example.com/s/1" }),
      "home",
    ],
    [
      "alertCard.short@modal",
      alertCard({ ...knowledge, body: "Update or replace them." }, { placement: "modal", resolve }),
      "modal",
    ],
    ["questionContainer", questionContainer({ ...fx.unsureClarification }, { turnId: "sandbox" })],
    [
      "questionContainer@home",
      questionContainer(fx.pendingClarification, { turnId: "sandbox", placement: "home" }),
      "home",
    ],
    [
      "questionContainer.answered",
      questionContainer(fx.answeredClarification, { turnId: "sandbox" }),
    ],
  ];
  const connection = connectionAlertMessage(
    "Reconnect Gmail",
    true,
    "https://platform.example.com/settings/connections",
  );
  return [
    ...cases.flatMap(([name, out, placement]) => [
      { name: `native.${name}`, blocks: out.blocks, placement },
      { name: `native.${name}.fallback`, blocks: out.fallback, placement },
    ]),
    { name: "connectionAlert", blocks: connection.blocks },
  ];
}

/**
 * Replay a finished Turn as the event stream that would have produced it:
 * each task starts then settles, citations arrive, then tokens. Used to drive
 * real chat.appendStream calls from static fixtures.
 */
export function eventsFor(turn: Turn): TurnEvent[] {
  const events: TurnEvent[] = [
    {
      type: "turn.started",
      turnId: turn.id,
      agent: turn.agent,
      sessionUrl: turn.sessionUrl,
      source: turn.source,
      disclaimer: turn.disclaimer,
    },
  ];
  for (const task of turn.tasks) {
    if (turn.planTitle) events.push({ type: "plan.updated", title: presentTense(task.title) });
    events.push({
      type: "task.upserted",
      task: {
        id: task.id,
        title: presentTense(task.title),
        status: "in_progress",
        details: task.details,
      },
    });
    events.push({ type: "task.upserted", task });
  }
  for (const citation of turn.citations) events.push({ type: "citation.added", citation });
  for (const word of turn.text.match(/\S+\s*|\s+/g) ?? []) {
    events.push({ type: "text.delta", text: word });
  }
  for (const attachment of turn.attachments ?? []) {
    events.push({ type: "attachment.upserted", attachment });
  }
  for (const notice of turn.notices) events.push({ type: "notice", notice });
  for (const interrupt of turn.interrupts) events.push({ type: "interrupt.raised", interrupt });
  if (turn.status === "failed" && turn.failure) {
    events.push({ type: "turn.failed", failure: turn.failure });
  } else if (turn.status === "done") {
    events.push({ type: "turn.completed" });
  }
  return events;
}

/** "Searched runbooks" → "Searching runbooks", for the in-progress state. */
function presentTense(title: string): string {
  // A failed task's in-progress title is the attempt: "Couldn't check X" was "Checking X".
  const words = title.replace(/^Couldn't (\w)/, (_m, c: string) => c.toUpperCase()).split(" ");
  const [verb = "", ...rest] = words;
  const irregular: Record<string, string> = { Read: "Reading", Ran: "Running", Check: "Checking" };
  const ing = irregular[verb] ?? (verb.endsWith("ed") ? `${verb.slice(0, -2)}ing` : verb);
  return [ing, ...rest].join(" ");
}

/**
 * What you can say to the sandbox bot, most specific first. One table drives
 * the matcher, the help reply and the suggested prompts, so they can't drift.
 */
export const SCENARIOS: { match: RegExp; say: string; shows: string; turn: Turn }[] = [
  // Human in the loop
  { match: /skill/, say: "add a skill", shows: "approve a new skill", turn: fx.skillApprovalTurn },
  {
    match: /(prompt|instruction)/,
    say: "update your prompt",
    shows: "approve an edit to the agent's instructions",
    turn: fx.promptApprovalTurn,
  },
  {
    match: /(which|clarif|environment)/,
    say: "which environment",
    shows: "answer a question the agent is stuck on",
    turn: fx.clarificationTurn,
  },
  {
    match: /(batch|both)/,
    say: "do both",
    shows: "two approvals in one turn",
    turn: fx.batchTurn,
  },
  {
    match: /(roll ?back|approve|deploy)/,
    say: "roll back the last deploy",
    shows: "approve a destructive action",
    turn: fx.waitingTurn,
  },
  // Files
  {
    match: /(email|pii|customer)/,
    say: "export with customer emails",
    shows: "approve a file before it exists",
    turn: fx.artifactApprovalTurn,
  },
  {
    match: /(revise|version|update the export)/,
    say: "revise the export",
    shows: "a file that replaces an earlier one",
    turn: fx.artifactRevisedTurn,
  },
  {
    match: /(export failed|partial)/,
    say: "partial export",
    shows: "one file ready, one failed",
    turn: fx.artifactFailedTurn,
  },
  {
    match: /(export|file|artifact)/,
    say: "export the refunds",
    shows: "finished files",
    turn: fx.artifactTurn,
  },
  // References
  {
    match: /(source|reference|cite)/,
    say: "show your sources",
    shows: "every kind of reference",
    turn: fx.referencesTurn,
  },
  {
    match: /(long|every|report|quarter)/,
    say: "long report",
    shows: "an answer that continues across messages",
    turn: fx.longTurn,
  },
  // Alerts and failures
  {
    match: /(reconnect|auth|sign)/,
    say: "reconnect",
    shows: "a failure you can fix yourself",
    turn: fx.reconnectTurn,
  },
  {
    match: /(rate|limit|busy)/,
    say: "rate limit",
    shows: "a failure that clears on its own",
    turn: fx.rateLimitedTurn,
  },
  {
    match: /(notice|fallback|slow)/,
    say: "runtime notices",
    shows: "what the runtime did on its own",
    turn: fx.noticesTurn,
  },
  { match: /(fail|error|broken)/, say: "fail", shows: "a failed run", turn: fx.failedTurn },
  {
    match: /(code|test|migration|terminal)/,
    say: "run the tests",
    shows: "a coding turn",
    turn: fx.codingTurn,
  },
];

/** Pick a scenario from what the user typed in Slack. */
export function scenarioFor(text: string): Turn {
  const t = text.toLowerCase();
  return SCENARIOS.find((s) => s.match.test(t))?.turn ?? fx.doneTurn;
}
