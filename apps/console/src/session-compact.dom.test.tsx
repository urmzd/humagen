import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type {
  AgentSession,
  RunCompaction,
  SessionCompaction,
} from "../../../packages/client/src/generated/types.ts";
import type { Run } from "./adapter.ts";
import { stubEventSource, stubFetch } from "./dom.ts";
import { tree } from "./projects.fixtures.ts";
import { ThreadRoom } from "./Room.tsx";
import { ContextSection } from "./SessionSections.tsx";
import { SessionUsageButton } from "./SessionUsage.tsx";
import { sessionPage } from "./sessionAdapter.ts";

const words = defaultCopy.sessionCompact;
const id = "s_1";
const at = "2026-12-20T09:00:00Z";

let net: ReturnType<typeof stubFetch> | undefined;
let restoreEvents: (() => void) | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
  restoreEvents?.();
  restoreEvents = undefined;
});

const usage = (compaction?: SessionCompaction) => ({
  runs: 1,
  working: 0,
  usage: { model_calls: 1 },
  agents: [],
  context: { run: "r1", agent: "lead", model: "opus", tokens: 60_000, window: 200_000 },
  compaction,
});
const run = (over: Partial<Run> = {}): Run =>
  ({
    id: "r1",
    agent: "lead",
    status: "completed",
    text: "plan it",
    thread: id,
    created_at: at,
    updated_at: at,
    ...over,
  }) as Run;

function serve(now: SessionCompaction | undefined, press: () => unknown = () => undefined) {
  net = stubFetch({
    [`GET /api/v1/sessions/${id}/usage`]: () => usage(now),
    "GET /api/v1/usage": () => ({ scopes: [] }),
    [`POST /api/v1/sessions/${id}/compact`]: press,
  });
}
const asked = () => net?.seen.filter((s) => s.method === "POST").length;
const button = () => screen.findByRole("button", { name: words.button });

test("Compact in Details asks once, then says when it happens and who asked", async () => {
  serve({ status: "ready" }, () => ({ status: "next", by: "Ana", at }));
  render(<ContextSection thread={id} runs={[run()]} responses={[]} />);
  const press = await button();
  assert.equal(press.getAttribute("aria-disabled"), "false");
  assert.ok(screen.getByText(words.ready));
  press.focus();
  fireEvent.click(press);
  fireEvent.click(press);
  const line = await screen.findByText(words.next);
  assert.equal(line.getAttribute("role"), "status");
  assert.equal(line.title, words.askedBy("Ana"));
  assert.equal(asked(), 1, "a second press while it is asked sends nothing");
  assert.equal(document.activeElement, press, "the button keeps focus");
  assert.equal(press.getAttribute("aria-disabled"), "true");
  assert.equal(press.getAttribute("aria-describedby"), line.id);
});

test("Compact is in the usage popover too, and a session at work says its agent does it next", async () => {
  serve({ status: "ready" }, () => ({ status: "working", by: "Ana", at }));
  render(<SessionUsageButton thread={id} agents={[]} version={1} />);
  fireEvent.click(await screen.findByRole("button", { name: /Open usage$/ }));
  const pop = screen.getByRole("dialog", { name: defaultCopy.dock.usage.title });
  fireEvent.click(await within(pop).findByRole("button", { name: words.button }));
  assert.ok(await within(pop).findByText(words.working));
  assert.equal(asked(), 1);
});

test("a session with nothing to compact says so, and its button does nothing", async () => {
  serve({ status: "short" });
  render(<ContextSection thread={id} runs={[run()]} responses={[]} />);
  const press = await button();
  assert.equal(press.getAttribute("aria-disabled"), "true");
  assert.ok(screen.getByText(words.short));
  fireEvent.click(press);
  assert.equal(asked(), 0);
});

test("whoever may not ask sees no Compact", async () => {
  serve(undefined);
  render(<ContextSection thread={id} runs={[run()]} responses={[]} />);
  await screen.findByTestId("panel-context-usage");
  assert.equal(screen.queryByText(words.button), null);
});

test("a request that fails can be pressed again, and one refused says there is nothing to compact", async () => {
  let status = 500;
  serve({ status: "ready" }, () => new Response(JSON.stringify({ error: "no" }), { status }));
  render(<ContextSection thread={id} runs={[run()]} responses={[]} />);
  fireEvent.click(await button());
  assert.equal((await screen.findByRole("alert")).textContent, words.failed);
  status = 409;
  fireEvent.click(await button());
  assert.ok(await screen.findByText(words.short));
  assert.equal(screen.queryByRole("alert"), null);
});

test("Details reads again once the session was compacted", async () => {
  let now: SessionCompaction = { status: "next", by: "Ana", at };
  net = stubFetch({ [`GET /api/v1/sessions/${id}/usage`]: () => usage(now) });
  const view = render(<ContextSection thread={id} runs={[run()]} responses={[]} />);
  assert.ok(await screen.findByText(words.next));
  now = { status: "short" };
  view.rerender(
    <ContextSection thread={id} runs={[run({ compactions: [{ at }] })]} responses={[]} />,
  );
  assert.ok(await screen.findByText(words.short));
});

/** A session whose one answer was compacted like this while it worked. */
function room(compactions?: RunCompaction[]) {
  const text = "When does Globex renew?";
  const session = {
    id,
    agent: "lead",
    parent: "",
    project: "",
    title: "Globex renewal",
    status: "done",
    updated_at: at,
    thread: {
      id,
      project: "",
      channel: "general",
      visibility: "private",
      participants: [
        { kind: "person", name: "ana", owner: true, at },
        { kind: "agent", name: "lead", at },
      ],
      version: 1,
      created_by: "ana",
      created_at: at,
      updated_at: at,
    },
    messages: [
      {
        id: "m-1",
        session: id,
        author: { kind: "person", name: "Ana" },
        status: "done",
        parts: [{ type: "text", text }],
        at,
        message: {
          id: "m-1",
          thread: id,
          by: "ana",
          name: "Ana",
          text,
          mentions: [],
          via: "console",
          at,
        },
      },
      {
        id: "r1",
        session: id,
        author: { kind: "agent", name: "lead" },
        status: "done",
        parts: [{ type: "text", text: "On May 3." }],
        at,
        run: { ...run({ text, compactions }), answer: "On May 3.", message: "m-1", prev: "m-1" },
      },
    ],
    children: [],
    links: [],
    people: [],
    cursor: "c",
  } as unknown as AgentSession;
  restoreEvents = stubEventSource();
  net = stubFetch({
    [`GET /api/v1/sessions/${id}`]: () => session,
    "GET /api/v1/runs/r1/events": () => ({ events: [] }),
  });
  render(
    <ThreadRoom
      id={id}
      me="ana"
      initial={sessionPage(session)}
      agents={[]}
      projects={tree}
      root={null}
      workspaceName="Acme"
      canRun={false}
      onOpenChannel={() => {}}
      onOpenThread={() => {}}
      onChanged={() => {}}
      tick={0}
    />,
  );
}

test("the session marks where it was compacted, between the message and the answer, and keeps every message", async () => {
  room([{ at, trigger: "requested", by: "Ana", tokens_before: 90_000, tokens_after: 12_000 }]);
  const answer = await screen.findByText("On May 3.");
  const mark = screen.getByRole("note");
  assert.equal(mark.textContent, "Compacted by Ana, freed 78K tokens");
  assert.equal(mark.title, words.markHint);
  const asked = screen.getAllByText("When does Globex renew?").at(-1);
  assert.ok(asked);
  assert.ok(asked.compareDocumentPosition(mark) & Node.DOCUMENT_POSITION_FOLLOWING);
  assert.ok(mark.compareDocumentPosition(answer) & Node.DOCUMENT_POSITION_FOLLOWING);
});

test("an answer compacted more than once has one mark, and one nobody asked for names nobody", async () => {
  room([
    { at, trigger: "input_pressure", tokens_before: 90_000, tokens_after: 12_000 },
    {
      at: "2026-12-20T09:05:00Z",
      trigger: "input_pressure",
      tokens_before: 90_000,
      tokens_after: 10_000,
    },
  ]);
  await screen.findByText("On May 3.");
  assert.equal(
    screen.getByRole("note").textContent,
    "Compacted the conversation 2 times, freed 158K tokens",
  );
});

test("an answer Ana compacted once, and its budget once more, is not put down to Ana", async () => {
  room([
    { at, trigger: "requested", by: "Ana", tokens_before: 90_000, tokens_after: 12_000 },
    { at: "2026-12-20T09:05:00Z", trigger: "input_pressure" },
  ]);
  await screen.findByText("On May 3.");
  assert.equal(
    screen.getByRole("note").textContent,
    "Compacted the conversation 2 times, freed 78K tokens",
  );
});

test("a session never compacted has no mark", async () => {
  room();
  await screen.findByText("On May 3.");
  // Read again since it opened, and still drawn.
  await waitFor(() =>
    assert.ok(net?.seen.some((r) => r.path.startsWith(`/api/v1/sessions/${id}`))),
  );
  assert.ok(screen.getByText("On May 3."));
  assert.equal(screen.queryByRole("note"), null);
});
