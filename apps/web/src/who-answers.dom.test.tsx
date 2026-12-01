import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { WhoAnswers } from "../../../packages/client/src/generated/types.ts";
import type { ThreadPage } from "./api.ts";
import { stubFetch } from "./dom.ts";
import {
  fadesBelow,
  HandoffEvent,
  postOnlyPick,
  unansweredLine,
  WhoAnswersControl,
  WhoAnswersEvent,
} from "./WhoAnswers.tsx";

// Who answers a session's untagged messages: quiet text under the composer,
// never a box, that opens a menu of the three modes, a one-message escape and
// a handoff to another agent.

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const words = defaultCopy.whoAnswers;
const session = { id: "s_1" };
const agents = [{ name: "lead" }, { name: "helper" }];

function control(
  who: WhoAnswers,
  more: Partial<Parameters<typeof WhoAnswersControl>[0]> = {},
): Parameters<typeof WhoAnswersControl>[0] {
  return {
    thread: session,
    agent: "lead",
    who,
    agents,
    postOnly: false,
    onPostOnly: () => {},
    canHandOff: true,
    canDecide: true,
    ...more,
  };
}

test("it is quiet text naming who answers, and its menu offers the three modes", async () => {
  net = stubFetch({});
  render(
    <WhoAnswersControl
      {...control({ mode: "agent", chosen: false, default: "agent", router: false })}
    />,
  );
  const face = screen.getByRole("button", { name: `${words.label}: ${words.agent("lead")}` });
  assert.equal(face.textContent, "@lead answers");
  // Text, not a box: no fill, no border, no pill.
  assert.doesNotMatch(face.className, /\bbg-|\bborder\b|rounded-full/);
  assert.equal(face.getAttribute("aria-haspopup"), "menu");
  fireEvent.click(face);
  const menu = await screen.findByRole("menu", { name: words.label });
  assert.equal(menu.firstElementChild?.textContent, words.question);
  const rows = [...menu.querySelectorAll('[role="menuitemradio"]')];
  assert.deepEqual(
    rows.map((r) => r.getAttribute("data-who-option")),
    ["agent", "decide", "named"],
  );
  assert.deepEqual(
    rows.map((r) => r.getAttribute("aria-checked")),
    ["true", "false", "false"],
  );
  // Without a router the agents decide by search, and the row says so.
  assert.ok(rows[1]?.textContent?.includes(words.decideSearch));
  // Nobody chose it: the menu says it is the default.
  assert.ok(menu.textContent?.includes(words.byDefault));
  // The escape and the handoff sit under the modes.
  assert.ok(menu.querySelector('[role="menuitemcheckbox"][data-who-post-only]'));
  assert.ok(menu.querySelector('[data-hand-to="helper"]'));
  assert.equal(menu.querySelector('[data-hand-to="lead"]'), null, "not to the agent it is with");
});

test("choosing a mode sets it on the conversation, and the text follows", async () => {
  net = stubFetch({
    "PUT /api/threads/s_1/who-answers": (body) => ({
      id: "s_1",
      who_answers: (body as { mode: string }).mode,
    }),
  });
  render(
    <WhoAnswersControl
      {...control({ mode: "agent", chosen: false, default: "agent", router: true })}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  await screen.findByRole("menu");
  const named = document.querySelector<HTMLElement>('[data-who-option="named"]');
  assert.ok(named);
  fireEvent.click(named);
  await waitFor(() =>
    assert.ok(screen.getByRole("button", { name: `${words.label}: ${words.named}` })),
  );
  assert.deepEqual(
    net.seen.map((s) => [s.method, s.path, s.body]),
    [["PUT", "/api/threads/s_1/who-answers", { mode: "named" }]],
  );
  // Only when named, the escape has nothing to do and is not offered.
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: ${words.named}` }));
  const menu = await screen.findByRole("menu");
  assert.equal(menu.querySelector("[data-who-post-only]"), null);
  // The default stays said under its own row once another is chosen.
  assert.ok(
    menu.querySelector('[data-who-option="agent"]')?.textContent?.includes(words.byDefault),
  );
});

test("the escape arms the next message, and the text says so until it is sent", async () => {
  net = stubFetch({});
  const armed: boolean[] = [];
  const { rerender } = render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: true, default: "agent", router: true },
        { onPostOnly: (on) => armed.push(on) },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  const row = (await screen.findByRole("menu")).querySelector<HTMLElement>("[data-who-post-only]");
  assert.ok(row);
  assert.equal(row.getAttribute("aria-checked"), "false");
  fireEvent.click(row);
  assert.deepEqual(armed, [true]);
  rerender(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: true, default: "agent", router: true },
        { postOnly: true },
      )}
    />,
  );
  const face = screen.getByRole("button", { name: `${words.label}: ${words.postOnlyOn}` });
  assert.equal(face.textContent, words.postOnlyOn);
  assert.equal(net.seen.length, 0, "the escape is the message's, not the conversation's");
});

test("handing off posts to the session and gives back the session as it now reads", async () => {
  const page: ThreadPage[] = [];
  net = stubFetch({
    "POST /api/sessions/s_1/handoff": () => ({
      id: "s_1",
      agent: "helper",
      parent: "console://x",
      project: "",
      title: "t",
      status: "done",
      updated_at: "2026-12-01T00:00:00Z",
      conversation: {},
      thread: {
        id: "s_1",
        project: "",
        channel: "general",
        visibility: "private",
        participants: [],
      },
      messages: [],
      children: [],
      links: [],
      people: [],
      cursor: "",
      who_answers: { mode: "agent", chosen: false, default: "agent", router: true },
    }),
  });
  render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: false, default: "agent", router: true },
        { onHandedOff: (p) => page.push(p) },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  const to = (await screen.findByRole("menu")).querySelector<HTMLElement>(
    '[data-hand-to="helper"]',
  );
  assert.ok(to);
  assert.equal(to.textContent, words.handOffTo("helper"));
  fireEvent.click(to);
  await waitFor(() => assert.equal(page.length, 1));
  assert.equal(page[0]?.answers.agent, "helper");
  assert.deepEqual(net.seen.at(-1)?.body, { agent: "helper" });
});

test("someone who may not hand the session off is not offered it", async () => {
  net = stubFetch({});
  render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: false, default: "agent", router: true },
        { canHandOff: false },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  const menu = await screen.findByRole("menu");
  assert.equal(menu.querySelector("[data-hand-to]"), null);
  assert.equal(menu.textContent?.includes(words.handOff), false);
});

test("a handoff in the transcript is one quiet line naming who handed it and to whom", () => {
  render(<HandoffEvent id="m-3" who="Ada" from="lead" to="helper" />);
  const note = screen.getByRole("note");
  assert.equal(note.textContent, words.handedOff("Ada", "lead", "helper"));
  assert.equal(note.getAttribute("data-handoff"), "helper");
});

test("the default is said under its own row, whatever is chosen", async () => {
  net = stubFetch({});
  render(
    <WhoAnswersControl
      {...control({ mode: "named", chosen: true, default: "agent", router: true })}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: ${words.named}` }));
  const menu = await screen.findByRole("menu");
  const agentRow = menu.querySelector('[data-who-option="agent"]');
  const namedRow = menu.querySelector('[data-who-option="named"]');
  assert.ok(agentRow?.textContent?.includes(words.byDefault), "under the default's row");
  assert.equal(namedRow?.textContent?.includes(words.byDefault), false);
});

test("choosing only when named turns a pending post only off", async () => {
  const armed: boolean[] = [];
  net = stubFetch({
    "PUT /api/threads/s_1/who-answers": () => ({ id: "s_1", who_answers: "named" }),
  });
  render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: true, default: "agent", router: true },
        { postOnly: true, onPostOnly: (on) => armed.push(on) },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: ${words.postOnlyOn}` }));
  const named = (await screen.findByRole("menu")).querySelector<HTMLElement>(
    '[data-who-option="named"]',
  );
  assert.ok(named);
  fireEvent.click(named);
  assert.deepEqual(armed, [false]);
});

test("every agent that may answer is offered for a handoff, in a list that scrolls", async () => {
  net = stubFetch({});
  const many = Array.from({ length: 12 }, (_, i) => ({ name: `agent-${i}` }));
  render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: false, default: "agent", router: true },
        { agents: [{ name: "lead" }, ...many] },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  const menu = await screen.findByRole("menu");
  assert.equal(menu.querySelectorAll("[data-hand-to]").length, 12);
  assert.match(menu.querySelector("[data-hand-list]")?.className ?? "", /overflow-y-auto/);
});

test("a change of who answers is one quiet line in the transcript", () => {
  render(<WhoAnswersEvent id="m-4" who="Grace" from="agent" to="named" />);
  assert.equal(screen.getByRole("note").textContent, words.changed("Grace", "named"));
});

test("a message nothing answered because no agent was named says so", () => {
  assert.equal(unansweredLine({ unanswered: "named" }), words.unanswered);
  assert.equal(unansweredLine({}), "");
});

test("post only takes the next message, never a child session's pick", () => {
  assert.deepEqual(postOnlyPick(true, undefined), { pick: { post_only: true }, used: true });
  assert.deepEqual(postOnlyPick(true, { agent: "helper", fresh: true }), {
    pick: { agent: "helper", fresh: true },
    used: false,
  });
  assert.deepEqual(postOnlyPick(false, { agent: "helper" }), {
    pick: { agent: "helper" },
    used: false,
  });
});

test("someone who may not let the agents decide sees the row disabled, saying why", async () => {
  net = stubFetch({});
  render(
    <WhoAnswersControl
      {...control(
        { mode: "agent", chosen: false, default: "agent", router: true },
        { canDecide: false, canHandOff: false },
      )}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: `${words.label}: @lead answers` }));
  const decide = (await screen.findByRole("menu")).querySelector<HTMLElement>(
    '[data-who-option="decide"]',
  );
  assert.ok(decide);
  assert.equal(decide.getAttribute("aria-disabled"), "true");
  assert.ok(decide.textContent?.includes(words.decideNotYours));
  fireEvent.click(decide);
  assert.equal(net.seen.length, 0, "choosing it asks nothing of the server");
});

test("the handoff list fades at its foot while more agents are below", () => {
  assert.equal(fadesBelow({ scrollHeight: 600, scrollTop: 0, clientHeight: 224 }), true);
  assert.equal(fadesBelow({ scrollHeight: 600, scrollTop: 376, clientHeight: 224 }), false);
  assert.equal(fadesBelow({ scrollHeight: 200, scrollTop: 0, clientHeight: 224 }), false);
});
