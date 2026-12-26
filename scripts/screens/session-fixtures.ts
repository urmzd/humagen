import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import type {
  AgentSession,
  AgentSpec,
  ClientInput,
  CreateSessionAlertBody,
  ProjectAgentsView,
  SessionInput,
} from "../../packages/client/src/generated/types.ts";
import { readLegacyReview } from "../../packages/core/src/review.ts";

export type Call = <T>(method: string, path: string, body?: unknown) => Promise<T>;
export const REVIEW_ASK = "Review the canonical session fixture.";
export const REVIEW_TITLE = "Launch readiness review";
export const FINDING_TITLE = "Confirm the owner before publication";
export const ALERT_TITLE = "Confirm the launch briefing owner";
export const INLINE_CODE_ASK = "Show the inline-code wrapping example.";
export const INLINE_CODE_ANSWER =
  "**Green.** The repo's tests also pass (`go test ./...` → `ok example.com/calc`, cached).\n\nRetained file: `workspace/reports/november-2026/budget-reconciliation-notes-approved-for-review.csv`.";
/** A session shared in Launch, and the side thread opened from it, with their answers. */
export const SHARED_ASK = "Plan the launch budget with the team.";
/** What the budget is planned from: one file of each kind a message can carry. */
export const SHARED_FILES = [
  "Launch-plan-v4.docx",
  "Launch-dependencies.csv",
  "Launch-briefing-leadership.pptx",
  "Launch-plan-v4.pdf",
];
const exported = (name: string) =>
  readFileSync(new URL(`../../docs/assets/workspace-prototype/exports/${name}`, import.meta.url));
export const SHARED_ANSWER =
  "Budget plan: hold the November 12 date, keep the briefing within the current budget, and review it on Monday.";
export const SIDE_ASK = "Between us, is the budget too tight?";
export const SIDE_ANSWER =
  "It is tight but workable. The November 12 date holds if the briefing stays within budget; the risk is the retail kit.";
/** A reader that lists one folder a step and reaches its step limit of 2 (max_steps). */
export const STEP_LIMIT_ASK = "Read every file in the launch folder and say what is in it.";
export const STEP_LIMIT_ANSWER =
  "I stopped at my step limit after listing the launch folder twice, so this is incomplete. The folder holds the launch plan; I did not get to read the notes or the budget.";
/** The same reader, whose answer at its limit is empty: the run fails at its step limit. */
export const STEP_LIMIT_FAIL_ASK = "Read every file in the archive folder and say what is in it.";
export const DECISION_CHOICE_ASK = "Check whether to keep the launch date.";
export const DECISION_CHOICE_PROMPT = "Should we keep November 12 as the launch date?";
export const DECISION_REPLY_ASK = "Confirm who owns the launch briefing.";
export const DECISION_REPLY_PROMPT = "Who should own the launch briefing?";
export const DECISION_RECORDED = "I recorded your answer for the launch plan.";
export const REVIEW_CONTEXT = JSON.parse(
  readFileSync(new URL("./fixture-host/review-context.json", import.meta.url), "utf8"),
) as {
  owner: string;
  repo: string;
  number: number;
  context: { subject: { head: { sha: string }; html_url: string }; files: { filename: string }[] };
};
export const REVIEW_STEP = "screens-review-context";
export const REVIEW_ANSWER = JSON.stringify({
  format: "humagen.review.v2",
  title: REVIEW_TITLE,
  verdict: "request_changes",
  scope: { commit: REVIEW_CONTEXT.context.subject.head.sha },
  summary:
    "The launch date is unchanged. One owner decision is required before sharing the briefing.",
  comments: ["This fixture uses a local model and does not publish to GitHub."],
  findings: [
    {
      id: "briefing-owner",
      severity: "warning",
      title: FINDING_TITLE,
      suggestion: "Name the briefing owner and keep publication subject to human approval.",
      location: { path: "plan.md", line: 4, side: "RIGHT" },
      change: "- Developer owns the briefing",
      evidence: [
        {
          observation: "The draft does not identify the briefing owner.",
          source: "plan.md",
          step: REVIEW_STEP,
        },
      ],
      prompt: "What evidence should we confirm before naming the briefing owner?",
    },
  ],
  related: [],
});

export interface SessionFixtures {
  work: AgentSession;
  review: AgentSession;
  approval: AgentSession;
  child: AgentSession;
  inlineCode: AgentSession;
  stepLimit: AgentSession;
  stepLimitFailed: AgentSession;
  /** A session shared in Launch, and the side thread that goes on from its answer. */
  shared: AgentSession;
  side?: { id: string; through: string };
  /** A private conversation in Launch, whose Share dialog offers #pricing, restricted to the reader. */
  draft: string;
  /** DES-093: a session answered by its agent, one that only answers mentions. */
  whoAgent: AgentSession;
  whoNamed: AgentSession;
}

// These screens exercise the specialist's own tool journal, approvals and
// step limit. Scope only the seed requests to that cast, then restore the
// normal coordinator and agent picker before the browser opens.
async function withSpecialists<T>(call: Call, names: string[], seed: () => Promise<T>) {
  const path = "/api/projects/~/agents";
  const { version, enable, allow, default: fallback } = await call<ProjectAgentsView>("GET", path);
  const settings = { enable, default: fallback };
  await call("PUT", path, {
    ...settings,
    version,
    allow: fallback ? [...names, fallback] : names,
  });
  try {
    return await seed();
  } finally {
    const current = await call<ProjectAgentsView>("GET", path);
    await call("PUT", path, { ...settings, version: current.version, allow });
  }
}

/** Seed the console review with a choice and a written reply from the real ask_person tool. */
export async function seedDecisionFixtures(call: Call) {
  const agent = "screens-briefing";
  await call("POST", "/api/agents", {
    name: agent,
    description: "Local fixture for reviewing agent questions.",
    provider: "screens-native",
    model: "screens-native",
    system_prompt: "Follow the deterministic local fixture response.",
    tools: ["ask_person"],
  } satisfies AgentSpec);
  return withSpecialists(call, [agent], async () => {
    const choice = await startFixtureSession(
      call,
      { agent, text: DECISION_CHOICE_ASK, project: "Launch" },
      "waiting",
    );
    const reply = await startFixtureSession(
      call,
      { agent, text: DECISION_REPLY_ASK, project: "Launch" },
      "waiting",
    );
    for (const session of [choice, reply])
      assert.ok(
        session.messages.some((message) => message.ask),
        "The question must be parked",
      );
    return { choice: choice.id, reply: reply.id };
  });
}

async function startFixtureSession(
  call: Call,
  input: SessionInput,
  status: AgentSession["status"],
) {
  const first = await call<AgentSession>("POST", "/api/sessions", input);
  assert.match(first.id, /^s_/);
  for (let i = 0; i < 300; i++) {
    const session = await call<AgentSession>("GET", `/api/sessions/${first.id}`);
    if (session.status === status) return session;
    assert.ok(
      !["failed", "stopped"].includes(session.status),
      `Fixture ${input.agent}: ${session.status}`,
    );
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`Fixture ${first.id} did not reach ${status}`);
}

/** Run the two legacy tool journals as their writer, without a coordinator replaying its calls. */
export async function seedWriterSessions(call: Call) {
  const agent = "native-writer";
  return withSpecialists(call, [agent], async () => {
    const briefing = await startFixtureSession(
      call,
      { agent, project: "Launch", text: "Create the native launch briefing." },
      "done",
    );
    // Keep the scratchpad exercise independent of Launch's indexed supplier documents.
    const timeline = await startFixtureSession(
      call,
      {
        agent,
        text: "Write the multi-step plan in the scratchpad. Keep the November 12 launch date. Read the draft back, check who owns the briefing and add the missing owner before Monday's review.",
      },
      "done",
    );
    return { nativeThread: briefing.thread.id, timelineThread: timeline.id };
  });
}

/** Real session, run, approval, alert and file APIs, backed by the existing local model. */
export async function seedSessionFixtures(call: Call): Promise<SessionFixtures> {
  const specialists = [
    { name: "screens-writer", tools: ["file_write", "file_read", "file_list"] },
    { name: "screens-reviewer", tools: ["github_read_context"] },
    // Reads past its limit, so its answer is the one it gives with its tools withheld.
    { name: "screens-reader", tools: ["file_list"], max_steps: 2 },
    {
      name: "screens-approval",
      tools: ["file_write", "file_read", "file_list"],
      approvals: ["file_write"],
      self_approval: true,
    },
  ];
  for (const spec of specialists) {
    await call("POST", "/api/agents", {
      description: "Local fixture for console visual review.",
      provider: "screens-native",
      model: "screens-native",
      system_prompt: "Follow the deterministic local fixture response.",
      ...spec,
    } satisfies AgentSpec);
  }
  return withSpecialists(
    call,
    specialists.map((s) => s.name),
    () => seedSpecialistSessions(call),
  );
}

async function seedSpecialistSessions(call: Call): Promise<SessionFixtures> {
  // The screenshot host supplies only the in-memory GitHub API. The normal
  // client and action grants still authorize this recorded evidence read.
  await call("POST", "/api/clients", {
    id: "screens-github",
    name: "Local review evidence",
    surface: "github",
    enabled: true,
    identity: { owners: [REVIEW_CONTEXT.owner] },
    agents: ["screens-reviewer"],
    github: { read_repositories: [`${REVIEW_CONTEXT.owner}/${REVIEW_CONTEXT.repo}`] },
    credentials: {
      token: { ref: "env:HUMAGEN_SCREENS_GITHUB_TOKEN" },
      signing_secret: { ref: "env:HUMAGEN_SCREENS_GITHUB_SECRET" },
    },
  } satisfies ClientInput);
  const capabilities = await call<{ version: number }>(
    "GET",
    "/api/clients/screens-github/capabilities",
  );
  await call("PUT", "/api/clients/screens-github/capabilities", {
    version: capabilities.version,
    events: [],
    actions: ["github_read_context"],
    deliver_outcomes: false,
  });
  const start = (input: SessionInput, status: AgentSession["status"] = "done") =>
    startFixtureSession(call, input, status);
  const work = await start({
    agent: "screens-writer",
    text: "Write a multi-step plan for launch.",
    project: "Launch",
    uploads: [
      {
        name: "capture.png",
        data: readFileSync(new URL("../../showcase/ui-approval.png", import.meta.url)).toString(
          "base64",
        ),
      },
      {
        name: "launch-notes.txt",
        data: Buffer.from("Developer owns the briefing.\n").toString("base64"),
      },
    ],
  });
  const review = await start({ agent: "screens-reviewer", text: REVIEW_ASK, project: "Launch" });
  assertProjectedReview(review);
  const child = await start({
    agent: "screens-reviewer",
    parent: work.id,
    label: "review",
    text: REVIEW_ASK,
  });
  assertProjectedReview(child);
  const approval = await start(
    {
      agent: "screens-approval",
      text: "Write a multi-step plan after approval.",
      project: "Launch",
    },
    "waiting",
  );
  assert.ok(
    approval.messages.some((message) => message.ask),
    "The approval fixture must be durably parked",
  );
  const anchor = work.messages.find((message) => message.run)?.id;
  assert.ok(anchor, "The alert must anchor a real session message");
  await call("POST", `/api/sessions/${work.id}/alerts`, {
    title: ALERT_TITLE,
    body: "Review the draft and confirm its owner before publication.",
    priority: "normal",
    message: anchor,
  } satisfies CreateSessionAlertBody);
  const inlineCode = await start({ agent: "screens-writer", text: INLINE_CODE_ASK });
  const stepLimit = await start({ agent: "screens-reader", text: STEP_LIMIT_ASK });
  const stepLimitFailed = await start(
    { agent: "screens-reader", text: STEP_LIMIT_FAIL_ASK },
    "failed",
  );
  const shared = await start({
    agent: "screens-writer",
    text: SHARED_ASK,
    project: "Launch",
    uploads: SHARED_FILES.map((name) => ({ name, data: exported(name).toString("base64") })),
  });
  const preview = await call<{ token: string }>(
    "GET",
    `/api/threads/${shared.id}/placement?${new URLSearchParams({ project: "Launch", channel: "general" })}`,
  );
  await call("POST", `/api/threads/${shared.id}/share`, { placement_token: preview.token });
  // A side thread where the server opens one: a checkout from before side
  // threads captures the shared session alone, as the "before" picture.
  let side: SessionFixtures["side"];
  try {
    const answer = shared.messages.findLast((m) => m.run)?.run?.id;
    assert.ok(answer, "The shared session must hold the answer the side thread goes on from");
    const opened = await call<AgentSession>("POST", `/api/v1/sessions/${shared.id}/side`, {
      through: answer,
      text: SIDE_ASK,
    });
    for (let i = 0; i < 300 && !side; i++) {
      const read = await call<AgentSession>("GET", `/api/sessions/${opened.id}`);
      if (read.status === "done") side = { id: read.id, through: answer };
      else await new Promise((resolve) => setTimeout(resolve, 100));
    }
    assert.ok(side, "The side thread fixture must be answered");
  } catch (error) {
    if (!(error instanceof Error) || !/side: (400|404|405) /.test(error.message)) throw error;
  }
  // #pricing is restricted to the reader where the server restricts channels;
  // a checkout from before them creates it open, as the "before" picture.
  const me = await call<{ principal: { subject: string } }>("GET", "/api/me");
  try {
    await call("POST", "/api/projects/Launch/channels", {
      name: "pricing",
      purpose: "Price sheets",
      members: [me.principal.subject],
    });
  } catch (error) {
    if (!(error instanceof Error) || !/channels: 400 /.test(error.message)) throw error;
    await call("POST", "/api/projects/Launch/channels", {
      name: "pricing",
      purpose: "Price sheets",
    });
  }
  const draft = await call<{ thread: { id: string } }>("POST", "/api/threads", {
    project: "Launch",
    visibility: "private",
    text: "Draft the price sheet for the partners.",
  });
  const whoAgent = await start({ agent: "screens-writer", text: INLINE_CODE_ASK });
  const whoNamed = await start({ agent: "screens-writer", text: INLINE_CODE_ASK });
  await call("PUT", `/api/threads/${whoNamed.id}/who-answers`, { mode: "named" });
  // A message that names no agent there: nothing answers it, and it says so.
  await call("POST", `/api/sessions/${whoNamed.id}/messages`, { text: "Just between us for now." });
  return {
    draft: draft.thread.id,
    work,
    review,
    child,
    approval,
    inlineCode,
    stepLimit,
    stepLimitFailed,
    whoAgent,
    whoNamed,
    shared,
    ...(side ? { side } : {}),
  };
}

/** A completed run alone is insufficient: the host must retain the v2 card and receipt. */
export function assertProjectedReview(session: AgentSession): void {
  const answer = session.messages.findLast((message) => message.run?.agent === "screens-reviewer")
    ?.run?.answer;
  const parsed = readLegacyReview(answer ?? "");
  assert.equal(parsed.kind, "review", "The host rejected the review fixture's provenance");
  if (parsed.kind !== "review") return;
  assert.equal(parsed.report.format, "humagen.review.v2");
  assert.equal(parsed.report.scope?.commit, REVIEW_CONTEXT.context.subject.head.sha);
  assert.equal(parsed.report.title, REVIEW_TITLE);
  assert.equal(parsed.report.findings[0]?.evidence[0]?.step, REVIEW_STEP);
}
