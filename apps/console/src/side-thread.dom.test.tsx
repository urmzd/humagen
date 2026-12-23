import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { type ReactNode, useState } from "react";
import type { Thread, ThreadPage } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { BringBackResult, ForkContext } from "./ForkConversation.tsx";
import { type MyWork, MyWorkContext } from "./myWork.tsx";
import { ThreadRoom } from "./Room.tsx";
import { SideThreadDraft, SideThreadView } from "./SideThread.tsx";
import { useSideThread } from "./sideThreadOffer.tsx";

const words = defaultCopy.sideThread;
const at = "2026-12-01T12:00:00Z";
const session: Thread = {
  id: "s_00000000000000000000000000000001",
  project: "Field",
  channel: "general",
  title: "Renewal plan",
  visibility: "shared",
  participants: [
    { kind: "person", name: "ana", owner: true, at },
    { kind: "person", name: "bo", at },
  ],
  default: "lead",
  agents: ["lead"],
  session: { agent: "lead", parent: "console://x" },
  version: 2,
  created_by: "ana",
  created_at: at,
  updated_at: at,
};
const side: Thread = {
  ...session,
  id: "s_00000000000000000000000000000002",
  visibility: "private",
  participants: [{ kind: "person", name: "ana", owner: true, at }],
  session: { agent: "helper", parent: session.id, side: true },
  fork: {
    source_thread: session.id,
    through: "m-1",
    by: "ana",
    at,
    context: [{ kind: "person", by: "ana", text: "Plan", at }],
  },
};
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const listed = {
  id: side.id,
  title: "Between us",
  agent: "lead",
  session: session.id,
  through: "r-1",
  opened_at: at,
  updated_at: at,
};
const work: MyWork = {
  side: false,
  agent: "lead",
  computer: {
    status: "off",
    turnOn: () => {},
    gone: () => {},
    startOver: async () => {},
    seenFresh: () => {},
  },
  threads: [listed],
  reloadThreads: () => {},
  source: (turn) =>
    turn === "r-1"
      ? { by: "answer", name: "lead", text: "Yes, if the kit ships.", session: session.id }
      : turn === "m-1"
        ? { by: "message", name: "bo", text: "Is the venue booked?", session: session.id }
        : undefined,
};
/** The side thread as opening it answers, with its first message. */
const opened = {
  id: side.id,
  agent: "lead",
  parent: session.id,
  project: "Field",
  title: "Between us",
  status: "working",
  updated_at: at,
  children: [],
  links: [],
  people: [],
  cursor: "1",
  conversation: {},
  thread: { ...side, session: { agent: "lead", parent: session.id, side: true } },
  messages: [
    {
      id: "m-2",
      message: {
        id: "m-2",
        thread: side.id,
        by: "ana",
        name: "Ana",
        text: "When does it ship?",
        mentions: [],
        via: "console",
        at,
      },
    },
  ],
};
const inWork = (value: Partial<MyWork>, children: ReactNode) =>
  render(<MyWorkContext.Provider value={{ ...work, ...value }}>{children}</MyWorkContext.Provider>);

/** What a turn offers: in its message's menu, under its agent's name, and on the message itself. */
function Offered({ turn, agent }: { turn: string; agent?: { name: string; own: boolean } }) {
  const { choices, withAgent, mark } = useSideThread(turn, agent);
  return (
    <section aria-label={turn}>
      {choices.map((c) => (
        <button key={c.label} type="button" onClick={c.onSelect}>
          {c.label}
        </button>
      ))}
      <output>{withAgent.map((c) => c.label).join()}</output>
      {mark}
    </section>
  );
}

test("a side thread is opened from the turn it goes on from, where one may be", () => {
  const turns: string[] = [];
  inWork({ open: undefined }, <Offered turn="r-1" />);
  assert.equal(screen.queryByRole("button"), null);
  cleanup();
  inWork(
    { open: (turn) => turns.push(turn) },
    <>
      <Offered turn="m-1" />
      <Offered turn="r-1" />
    </>,
  );
  const at = (turn: string) => within(screen.getByRole("region", { name: turn }));
  assert.equal(at("m-1").getAllByRole("button").length, 1);
  fireEvent.click(at("m-1").getByRole("button", { name: words.open }));
  // One the reader already has from there is opened again, and the message says there is one.
  assert.equal(at("r-1").queryByRole("button", { name: words.open }), null);
  for (const button of at("r-1").getAllByRole("button", { name: words.reopen }))
    fireEvent.click(button);
  assert.deepEqual(turns, ["m-1", "r-1", "r-1"]);
});

test("an agent's name offers a side thread only where the side thread is with that agent", () => {
  const offered = (agent: { name: string; own: boolean }) => {
    inWork({ open: () => {}, agent: "lead" }, <Offered turn="r-9" agent={agent} />);
    const said = screen.getByRole("status").textContent;
    cleanup();
    return said;
  };
  // The session's own agent, and an agent in a session of its own that another called.
  assert.equal(offered({ name: "lead", own: false }), words.open);
  assert.equal(offered({ name: "helper", own: true }), words.open);
  // Another agent that answered in the session is not who a side thread there is with.
  assert.equal(offered({ name: "helper", own: false }), "");
});

test("a side thread starts with its first message, at the turn it was opened on", async () => {
  let posted: unknown;
  let id = "";
  net = stubFetch({
    [`POST /api/v1/sessions/${session.id}/side`]: (body) => {
      posted = body;
      return opened;
    },
  });
  const draft = (
    <SideThreadDraft
      turn="r-1"
      thread={session.id}
      onOpened={(next) => {
        id = next;
      }}
    />
  );
  inWork({}, draft);
  assert.ok(screen.getByText(words.fromAnswer("Lead")));
  assert.ok(screen.getByText("Yes, if the kit ships."));
  const start = () => screen.getByRole("button", { name: words.start }) as HTMLButtonElement;
  assert.equal(start().disabled, true, "nothing is made without a message");
  const box = () => screen.getByLabelText(words.message("Lead"));
  fireEvent.change(box(), { target: { value: "When does it ship?" } });
  // What was typed waits while the reader looks elsewhere.
  cleanup();
  inWork({}, draft);
  assert.equal((box() as HTMLTextAreaElement).value, "When does it ship?");
  fireEvent.keyDown(box(), { key: "Enter", shiftKey: true });
  assert.equal(posted, undefined);
  fireEvent.keyDown(box(), { key: "Enter" });
  await waitFor(() => assert.equal(id, side.id));
  assert.deepEqual(posted, { through: "r-1", text: "When does it ship?" });
  cleanup();
  // It is drawn as it was answered, and not read a second time.
  inWork(
    { room: (page) => <p>{page.turns[0]?.message?.text}</p> },
    <SideThreadView id={side.id} onAnother={() => {}} onMissing={() => {}} />,
  );
  assert.ok(screen.getByText("When does it ship?"));
  assert.equal(net.seen.length, 1);
});

test("from an agent's own work, a side thread is with that agent, in its session", async () => {
  const posts: string[] = [];
  net = stubFetch({
    "GET /api/v1/runs/r-9": () => ({
      id: "r-9",
      agent: "analyst",
      thread: "s_00000000000000000000000000000009",
      status: "completed",
      answer: "Line 14.",
    }),
    "POST /api/v1/sessions/s_00000000000000000000000000000009/side": (body) => {
      posts.push((body as { through: string }).through);
      return { ...opened, id: "s_00000000000000000000000000000003" };
    },
  });
  inWork({}, <SideThreadDraft turn="r-9" thread={session.id} onOpened={() => {}} />);
  assert.ok(await screen.findByText(words.fromWork("Analyst")));
  assert.ok(screen.getByText("Line 14."));
  fireEvent.change(screen.getByLabelText(words.message("Analyst")), {
    target: { value: "Which file?" },
  });
  fireEvent.click(screen.getByRole("button", { name: words.start }));
  await waitFor(() => assert.deepEqual(posts, ["r-9"]));
});

test("an open side thread shares only what its owner writes, and starts another from the same turn", async () => {
  let posted: unknown;
  const again: string[] = [];
  const fork = { ...side.fork!, through: "r-1" };
  net = stubFetch({
    [`GET /api/v1/sessions/${side.id}`]: () => ({
      ...opened,
      thread: { ...opened.thread, fork },
    }),
    [`POST /api/v1/sessions/${side.id}/bring-back`]: (body) => {
      posted = body;
      return { id: "m-9", thread: session.id, text: "x" };
    },
  });
  inWork(
    {
      room: (page, onShare) => (
        <button type="button" onClick={() => onShare("r-2")}>
          {page.thread.id}
        </button>
      ),
    },
    <SideThreadView id={side.id} onAnother={(turn) => again.push(turn)} onMissing={() => {}} />,
  );
  assert.ok(await screen.findByText(words.fromAnswer("Lead")));
  assert.ok(screen.getByText(words.alone));
  assert.equal(
    screen.getByRole("link", { name: words.page }).getAttribute("href"),
    `/messages/${side.id}`,
  );
  fireEvent.click(screen.getByRole("button", { name: words.another }));
  assert.deepEqual(again, ["r-1"]);
  fireEvent.click(screen.getByRole("button", { name: side.id }));
  const box = screen.getByRole("textbox") as HTMLTextAreaElement;
  assert.equal(box.value, "");
  fireEvent.change(box, { target: { value: "The kit ships October 28." } });
  fireEvent.click(screen.getByRole("button", { name: words.postBack }));
  assert.ok(await screen.findByText(words.shared));
  assert.deepEqual(posted, { run: "r-2", text: "The kit ships October 28." });
});

test("a side thread that is gone says so", async () => {
  let closed = 0;
  net = stubFetch({
    "GET /api/v1/sessions/s_00000000000000000000000000000404": () =>
      new Response("{}", { status: 404 }),
  });
  inWork(
    {},
    <SideThreadView
      id="s_00000000000000000000000000000404"
      onAnother={() => {}}
      onMissing={() => closed++}
    />,
  );
  assert.ok(await screen.findByText(words.missing));
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.computers.dismiss }));
  assert.equal(closed, 1);
});

test("in the session, a side thread opens beside it from an answer, and the answer stays marked", async () => {
  const run = {
    id: "r-1",
    agent: "lead",
    thread: session.id,
    project: "Field",
    status: "completed",
    text: "Can we hit November 12?",
    answer: "Yes, if the kit ships.",
    message: "m-1",
    created_at: at,
    updated_at: at,
  };
  const page = {
    thread: session,
    turns: [
      {
        kind: "message",
        message: {
          id: "m-1",
          thread: session.id,
          by: "ana",
          name: "Ana",
          text: "Can we hit November 12?",
          mentions: [],
          via: "console",
          at,
        },
      },
      { kind: "run", run },
    ],
    next: null,
    answers: { agent: "lead", from: "session" },
  } as unknown as ThreadPage;
  const computers = `/api/v1/sessions/${session.id}/computers`;
  net = stubFetch({
    [`GET /api/v1/sessions/${session.id}/side`]: () => ({ side_threads: [] }),
    [`GET ${computers}`]: () => ({ computers: [], classes: [] }),
    [`POST ${computers}/join`]: () => ({ id: "pc-1", status: "queued", automatic: true }),
    [`POST /api/v1/sessions/${session.id}/side`]: () => ({
      ...opened,
      thread: { ...opened.thread, fork: { ...side.fork!, through: "r-1" } },
    }),
    "GET /api/v1/runs/r-1/events": () => ({ events: [] }),
  });
  function Page() {
    const [view, setView] = useState({});
    return (
      <ThreadRoom
        id={session.id}
        me="ana"
        initial={page}
        tick={0}
        agents={[]}
        projects={[]}
        root={null}
        workspaceName="Acme"
        canRun
        view={view}
        onView={setView}
        onOpenChannel={() => {}}
        onChanged={() => {}}
      />
    );
  }
  render(<Page />);
  const answer = () => document.getElementById("turn-r-1") as HTMLElement;
  const agent = await within(answer()).findByRole("button", {
    name: defaultCopy.conversation.moreActions,
  });
  fireEvent.keyDown(agent, { key: "ArrowDown" });
  fireEvent.click(await screen.findByRole("menuitem", { name: words.open }));
  const box = await screen.findByLabelText(words.message("Lead"));
  assert.match(answer().className, /outline-2/);
  assert.ok(screen.getByRole("tab", { name: words.draft, selected: true }));
  fireEvent.change(box, { target: { value: "When does it ship?" } });
  fireEvent.click(screen.getByRole("button", { name: words.start }));
  // Its conversation is drawn beside the session, with a box of its own.
  const beside = await waitFor(() => {
    const found = document.querySelector(`[data-side-thread="${side.id}"]`) as HTMLElement;
    assert.ok(found);
    return found;
  });
  assert.ok(await within(beside).findByText("When does it ship?"));
  assert.equal(
    within(beside).queryByRole("button", { name: words.open }),
    null,
    "a side thread opens none of its own",
  );
  // Closing its tab leaves it where it is.
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.computers.close(words.open) }));
  assert.equal(document.querySelector("[data-side-thread-draft], [data-side-thread^='s_']"), null);
  assert.ok(await screen.findByText(defaultCopy.computers.queued));
});

test("a side thread says it is the reader's own and leads back, and posts back in its own words", async () => {
  render(<ForkContext thread={side} />);
  assert.ok(screen.getByText(words.only));
  assert.ok(screen.getByText(words.seeded));
  cleanup();
  render(<ForkContext thread={{ ...side, fork: { ...side.fork!, cut: 3 } }} />);
  assert.ok(screen.getByText(`${words.seeded} ${words.cut(3)}`));
  assert.equal(
    screen.getByRole("link", { name: words.from }).getAttribute("href"),
    `/messages/${session.id}`,
  );
  cleanup();
  render(<ForkContext thread={{ ...side, session: { agent: "helper", parent: session.id } }} />);
  assert.equal(screen.queryByText(words.only), null);
  assert.ok(screen.getByText(defaultCopy.forking.context));
  cleanup();
  let posted: unknown;
  net = stubFetch({
    [`POST /api/v1/sessions/${side.id}/bring-back`]: (body) => {
      posted = body;
      return { id: "m-9", thread: session.id, text: "x" };
    },
  });
  let done = false;
  render(
    <BringBackResult
      thread={side}
      run="r1"
      text="PRIVATE-COMPUTER-OUTPUT"
      onClose={() => {}}
      onPosted={() => {
        done = true;
      }}
    />,
  );
  assert.ok(screen.getByText(words.postHint));
  const field = screen.getByRole("textbox") as HTMLTextAreaElement;
  assert.equal(field.value, "");
  assert.ok((screen.getByRole("button", { name: words.postBack }) as HTMLButtonElement).disabled);
  fireEvent.change(field, { target: { value: "The price holds." } });
  fireEvent.click(screen.getByRole("button", { name: words.postBack }));
  await waitFor(() => assert.ok(done));
  assert.deepEqual(posted, { run: "r1", text: "The price holds." });
});
