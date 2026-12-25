import assert from "node:assert/strict";
import { afterEach, beforeEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { computerSelection, MINE, nextTab, sideSelection, sshCommand } from "./computer.ts";
import { stubFetch } from "./dom.ts";
import { type MyWork, MyWorkContext, useMyComputer } from "./myWork.tsx";
import { forgetSessionOptions } from "./sessionOptions.ts";
import { WorkbenchComputers } from "./WorkbenchComputers.tsx";

const words = defaultCopy.computers;
const machine = {
  id: "pc-1234567",
  status: "ready" as const,
  name: "Dev",
  image: "dev",
  digest: "sha256:fixture",
  createdAt: new Date().toISOString(),
  expiresAt: new Date(Date.now() + 3600000).toISOString(),
  sshHostKey: "ssh-ed25519 AQID",
  agent: false,
};
const mine = {
  ...machine,
  id: "pc-mine",
  name: "My Computer",
  automatic: true,
  loaded: {
    conversation: true,
    files: true,
    repositories: [
      { repo: "acme/site", dir: "/project/repos/site" },
      { repo: "acme/big", reason: "it is larger than a checkout may be" },
    ],
    problems: [],
  },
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
  threads: [],
  reloadThreads: () => {},
  source: () => undefined,
};
const options = { images: [{ id: "dev", name: "Cloud development", status: "ready" }], repos: [] };
const path = "/api/v1/sessions/s_ui/computers";

function Panel({ selection, canPost = true }: { selection?: string; canPost?: boolean }) {
  const [value, setValue] = useState(selection);
  return (
    <WorkbenchComputers
      canPost={canPost}
      selection={value}
      onSelection={setValue}
      thread="s_ui"
      runs={[]}
      responses={[]}
      summary={undefined}
      openTab={() => {}}
      record={() => assert.fail("computer activity was shared")}
      expanded={false}
    />
  );
}

/** Stands in for the console's sockets, closed and opened by the test. */
class Socket {
  static OPEN = 1;
  static all: Socket[] = [];
  readyState = 1;
  sent: unknown[] = [];
  onopen?: () => void;
  onclose?: (event: { code: number }) => void;
  onmessage?: (event: { data: ArrayBuffer }) => void;
  constructor(readonly url: string) {
    Socket.all.push(this);
  }
  send(data: string) {
    this.sent.push(JSON.parse(data));
  }
  close() {
    this.readyState = 3;
  }
  prints(text: string) {
    act(() => this.onmessage?.({ data: new TextEncoder().encode(text).buffer as ArrayBuffer }));
  }
  opens() {
    act(() => this.onopen?.());
  }
  closes(code: number) {
    act(() => this.onclose?.({ code }));
  }
}

const realSocket = globalThis.WebSocket;
beforeEach(() => {
  Socket.all = [];
  globalThis.WebSocket = Socket as unknown as typeof WebSocket;
});
afterEach(() => {
  cleanup();
  globalThis.WebSocket = realSocket;
  forgetSessionOptions();
  sessionStorage.removeItem(`computer-tabs:${machine.id}`);
});

test("private computers validate links, tab limits and the SSH command", () => {
  assert.equal(computerSelection("pc-x.terminal9").tab, undefined);
  assert.equal(computerSelection("pc-x.browser2").tab, "browser2");
  assert.equal(computerSelection(`${MINE}.files`).tab, "files");
  assert.deepEqual(computerSelection(sideSelection({ session: "s_1" })), { side: "s_1" });
  assert.deepEqual(computerSelection(sideSelection({ turn: "run_1" })), { draft: "run_1" });
  assert.equal(nextTab("terminal", ["terminal1", "terminal3"]), "terminal2");
  assert.equal(
    nextTab(
      "browser",
      Array.from({ length: 8 }, (_, i) => `browser${i + 1}`),
    ),
    undefined,
  );
  assert.equal(sshCommand("s_ui", machine), "humagen-ssh s_ui pc-1234567 AQID");
  assert.equal(sshCommand("s_ui", { ...machine, sshHostKey: "ssh-ed25519 AA;whoami" }), undefined);
  assert.equal(sshCommand("s_ui $HOME", machine), undefined);
});

/** Opens the drawer that starts one more computer. */
async function another() {
  fireEvent.click(await screen.findByRole("button", { name: words.newTab }));
  fireEvent.click(await screen.findByRole("option", { name: words.add }));
  return screen.findByRole("dialog", { name: words.add });
}

test("the reader's computer opens at its browser, with a terminal and files beside it", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [mine], classes: [] }),
  });
  let asked = 0;
  const on: MyWork = {
    ...work,
    computer: { ...work.computer, status: "ready", computer: mine, turnOn: () => void asked++ },
  };
  try {
    render(
      <MyWorkContext.Provider value={on}>
        <Panel />
      </MyWorkContext.Provider>,
    );
    assert.deepEqual(
      screen.getAllByRole("tab").map((t) => t.textContent),
      [words.tab.browser, words.tab.terminal, words.files],
    );
    assert.equal(
      Socket.all[0]?.url,
      `ws://localhost:5173${path}/${mine.id}/connect?kind=browser&tab=browser1`,
    );
    assert.equal(asked, 1, "opening the pane looks at once");
    // The one the reader has is no choice among others until there are others.
    assert.equal(screen.queryByRole("combobox"), null);
    fireEvent.click(screen.getByRole("tab", { name: words.files }));
    assert.ok(screen.getByText("/work"));
    assert.ok(screen.getByText("/project/repos/site"));
    assert.ok(screen.getByText("/me/conversation.md"));
    assert.ok(screen.getByText(words.notLoaded("acme/big")));
    assert.ok(screen.getByText("it is larger than a checkout may be"));
    assert.equal(screen.queryByRole("button", { name: words.stop }), null);
  } finally {
    api.restore();
  }
});

test("a computer on its way says so, and never asks to be started", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [], classes: [] }),
  });
  const at = (status: MyWork["computer"]["status"], turnOn = () => {}, problem?: string) => (
    <MyWorkContext.Provider
      value={{ ...work, computer: { ...work.computer, status, turnOn, problem } }}
    >
      <Panel />
    </MyWorkContext.Provider>
  );
  try {
    const shown = render(at("off"));
    assert.ok(screen.getByText(words.joining));
    shown.rerender(at("starting"));
    assert.ok(screen.getByText(words.joining));
    shown.rerender(at("queued"));
    assert.ok(screen.getByText(words.queued));
    assert.equal(screen.queryByRole("button", { name: words.retry }), null);
    let tried = 0;
    const again = () => void tried++;
    shown.rerender(at("failed", again));
    assert.ok(screen.getByText(words.off));
    const before = tried;
    fireEvent.click(screen.getByRole("button", { name: words.retry }));
    assert.equal(tried, before + 1);
    shown.rerender(at("unavailable", again, "This deployment has no sandbox."));
    assert.ok(screen.getByText(words.unavailable));
    assert.ok(screen.getByText("This deployment has no sandbox."));
    assert.equal(Socket.all.length, 0);
  } finally {
    api.restore();
  }
});

/** Shows what the hook holds, with its two ways to lose a computer. */
function Joined({ on = true }: { on?: boolean }) {
  const computer = useMyComputer("s_ui", on);
  return (
    <div>
      <p data-testid="state">
        {[computer.status, computer.computer?.id, computer.fresh && "fresh"]
          .filter(Boolean)
          .join(" ")}
      </p>
      <button type="button" onClick={computer.gone}>
        gone
      </button>
      <button type="button" onClick={() => void computer.startOver()}>
        over
      </button>
    </div>
  );
}
const state = () => screen.getByTestId("state").textContent;
const joins = (api: ReturnType<typeof stubFetch>) =>
  api.seen.filter((e) => e.method === "POST" && e.path === `${path}/join`).length;

test("staying in a session turns the reader's computer on, once", async () => {
  let listed: unknown[] = [];
  const api = stubFetch({
    [`POST ${path}/join`]: () => ({ ...mine, status: "queued" }),
    [`GET ${path}`]: () => ({ computers: listed, classes: [] }),
  });
  try {
    // One the reader only passes turns nothing on.
    render(<Joined />).unmount();
    render(<Joined on={false} />).unmount();
    await new Promise((done) => setTimeout(done, 1700));
    assert.equal(joins(api), 0);

    render(<Joined />);
    assert.equal(state(), "off");
    await waitFor(() => assert.equal(state(), "queued pc-mine"), { timeout: 3000 });
    listed = [mine];
    await waitFor(() => assert.equal(state(), "ready pc-mine"), { timeout: 5000 });
    assert.equal(joins(api), 1, "one on its way is read, not asked for again");
  } finally {
    api.restore();
  }
});

test("a computer that ends at once is not started over and over", async () => {
  let id = "pc-one";
  const api = stubFetch({
    [`POST ${path}/join`]: () => ({ ...mine, id }),
    [`DELETE ${path}/pc-one`]: () => undefined,
  });
  try {
    render(<Joined />);
    await waitFor(() => assert.equal(state(), "ready pc-one"), { timeout: 3000 });
    fireEvent.click(screen.getByRole("button", { name: "gone" }));
    assert.equal(state(), "failed");
    cleanup();

    render(<Joined />);
    await waitFor(() => assert.equal(state(), "ready pc-one"), { timeout: 3000 });
    const now = Date.now;
    Date.now = () => now() + 60_000;
    try {
      id = "pc-two";
      fireEvent.click(screen.getByRole("button", { name: "gone" }));
      await waitFor(() => assert.equal(state(), "ready pc-two fresh"));
    } finally {
      Date.now = now;
    }
    cleanup();

    id = "pc-one";
    render(<Joined />);
    await waitFor(() => assert.equal(state(), "ready pc-one"), { timeout: 3000 });
    id = "pc-three";
    fireEvent.click(screen.getByRole("button", { name: "over" }));
    await waitFor(() => assert.equal(state(), "ready pc-three"));
    assert.ok(api.seen.some((e) => e.method === "DELETE"));
  } finally {
    api.restore();
  }
});

test("another computer asks for a ready image and grants no agent access in the room", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({
      computers: [],
      classes: [{ name: "small", cpuMillis: 2000, memoryMiB: 1024, diskMiB: 256, pids: 128 }],
    }),
    [`POST ${path}`]: () => machine,
    [`DELETE ${path}/${machine.id}`]: () => undefined,
  });
  try {
    render(<Panel />);
    await waitFor(() => assert.ok(api.seen.some((e) => e.path === path)));
    const drawer = await another();
    assert.equal(within(drawer).queryByRole("checkbox"), null);
    fireEvent.change(within(drawer).getByLabelText(words.name), {
      target: { value: machine.name },
    });
    fireEvent.change(within(drawer).getByRole("combobox", { name: words.environment }), {
      target: { value: "dev" },
    });
    fireEvent.change(within(drawer).getByRole("combobox", { name: words.size }), {
      target: { value: "small" },
    });
    fireEvent.click(within(drawer).getByRole("button", { name: words.start }));
    await waitFor(() => assert.equal(Socket.all.length, 1));
    assert.deepEqual(api.seen.find((e) => e.method === "POST")?.body, {
      name: "Dev",
      image: "dev",
      class: "small",
      agent: false,
    });
    fireEvent.click(screen.getByRole("button", { name: words.newTab }));
    fireEvent.click(await screen.findByRole("option", { name: words.tab.ssh }));
    assert.ok(await screen.findByText("humagen-ssh s_ui pc-1234567 AQID"));
    fireEvent.click(screen.getByRole("tab", { name: words.files }));
    fireEvent.click(screen.getByRole("button", { name: words.stop }));
    assert.equal(
      api.seen.some((e) => e.method === "DELETE"),
      false,
    );
    fireEvent.click(screen.getByRole("button", { name: words.stop }));
    // Back to the one the reader has.
    assert.ok(await screen.findByText(words.joining));
    assert.equal(api.seen.at(-1)?.method, "DELETE");
  } finally {
    api.restore();
  }
});

test("agent access is opt-in for another computer inside a side thread", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [] }),
    [`POST ${path}`]: () => ({ ...machine, agent: true }),
  });
  try {
    render(
      <MyWorkContext.Provider value={{ ...work, side: true }}>
        <Panel />
      </MyWorkContext.Provider>,
    );
    const drawer = await another();
    const grant = within(drawer).getByRole("checkbox") as HTMLInputElement;
    assert.equal(grant.checked, false);
    fireEvent.click(grant);
    fireEvent.change(within(drawer).getByLabelText(words.name), {
      target: { value: machine.name },
    });
    fireEvent.click(within(drawer).getByRole("button", { name: words.start }));
    fireEvent.click(await screen.findByRole("tab", { name: words.files }));
    assert.ok(await screen.findByText(machine.id));
    assert.deepEqual(api.seen.find((e) => e.method === "POST")?.body, {
      name: "Dev",
      image: "",
      agent: true,
    });
  } finally {
    api.restore();
  }
});

test("a link to another person's computer cannot select a different one", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [machine] }),
  });
  try {
    const panel = render(<Panel canPost={false} />);
    assert.ok(screen.getByText(words.restricted));
    assert.equal(api.seen.length, 0);
    panel.unmount();
    render(<Panel selection="pc-elsewhere.desktop" />);
    assert.ok(await screen.findByText(words.unknown));
    assert.equal(screen.queryByRole("img"), null);
  } finally {
    api.restore();
  }
});

test("two browser windows reconnect by tab ID and close only on request", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [machine] }),
  });
  const url = (n: number) =>
    `ws://localhost:5173${path}/${machine.id}/connect?kind=browser&tab=browser${n}`;
  try {
    render(<Panel selection={`${machine.id}.browser1`} />);
    await waitFor(() => assert.equal(Socket.all[0]?.url, url(1)));
    assert.equal(
      screen.queryByRole("button", { name: words.close(words.tab.browser) }),
      null,
      "the first browser is always there",
    );
    fireEvent.click(screen.getByRole("button", { name: words.newTab }));
    fireEvent.click(await screen.findByRole("option", { name: words.tab.browser }));
    assert.ok(await screen.findByRole("tab", { name: "Browser 2" }));
    assert.equal(Socket.all[0]?.readyState, 3);
    assert.equal(Socket.all[0]?.sent.length, 0);
    assert.equal(Socket.all[1]?.url, url(2));
    Socket.all[1]?.opens();
    // A closed socket sends nothing more.
    const second = Socket.all[1];
    fireEvent.click(screen.getByRole("button", { name: words.close("Browser 2") }));
    assert.deepEqual(second?.sent, [{ type: "close" }]);
    assert.equal(Socket.all[2]?.url, url(1));
  } finally {
    api.restore();
  }
});

async function connected(
  tab: string,
  reach: () => unknown,
  run: (on: {
    panel: ReturnType<typeof render>;
    socket: (n: number) => Promise<Socket>;
    shell: () => Element | null;
  }) => Promise<void>,
) {
  let listed = [machine];
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: listed }),
    [`GET ${path}/${machine.id}/connect`]: (_, query) => {
      assert.equal(query.toString(), `kind=${tab.replace(/\d$/, "")}&tab=${tab}`);
      const answer = reach();
      if (answer) listed = [];
      return answer;
    },
  });
  try {
    const panel = render(<Panel selection={`${machine.id}.${tab}`} />);
    await run({
      panel,
      socket: async (n) => {
        await waitFor(() => assert.equal(Socket.all.length, n), { timeout: 4000 });
        return Socket.all[n - 1] as Socket;
      },
      shell: () => {
        const all = panel.container.querySelectorAll(".xterm");
        assert.ok(all.length <= 1, "one terminal at a time");
        return all[0] ?? null;
      },
    });
    panel.unmount();
  } finally {
    api.restore();
  }
}

test("a shell that ended keeps its last output and does not start again by itself", () =>
  connected(
    "terminal1",
    () => assert.fail("asked to connect again"),
    async ({ socket, shell }) => {
      const first = await socket(1);
      first.opens();
      const kept = shell();
      first.prints("build failed");
      first.closes(1000);
      assert.ok(await screen.findByText(words.ended));
      assert.equal(shell(), kept);
      // An ended shell must not keep Tab from reaching the button.
      const input = kept?.querySelector("textarea") as HTMLTextAreaElement;
      assert.equal(fireEvent.keyDown(input, { key: "Tab", keyCode: 9 }), true);
      // Coming back online is no reason to start it either.
      act(() => {
        window.dispatchEvent(new Event("online"));
      });
      await new Promise((done) => setTimeout(done, 700));
      assert.equal(Socket.all.length, 1);
      fireEvent.click(screen.getByRole("button", { name: words.reopen }));
      const second = await socket(2);
      assert.equal(shell(), kept, "kept until there is another to show");
      second.opens();
      assert.notEqual(shell(), kept);
    },
  ));

test("a lost connection comes back to the same tab by itself, and takes no focus", () =>
  connected(
    "terminal1",
    () => undefined,
    async ({ socket, shell }) => {
      const first = await socket(1);
      first.opens();
      const kept = shell();
      first.closes(1006);
      assert.ok(await screen.findByText(words.reconnecting));
      assert.equal(shell(), kept);
      (document.activeElement as HTMLElement | null)?.blur();
      const second = await socket(2);
      second.opens();
      assert.ok(await screen.findByText(words.connected));
      assert.equal(shell()?.contains(document.activeElement), false);
      // The network went away and came back: the open socket is not trusted.
      act(() => {
        window.dispatchEvent(new Event("online"));
      });
      assert.equal(second.readyState, 3);
      (await socket(3)).opens();
      assert.ok(await screen.findByText(words.connected));
    },
  ));

test("a tab opened in another window is not taken back", () =>
  connected(
    "terminal1",
    () => assert.fail("asked to connect again"),
    async ({ socket }) => {
      const first = await socket(1);
      first.opens();
      first.closes(4001);
      assert.ok(await screen.findByText(words.elsewhere));
      await new Promise((done) => setTimeout(done, 700));
      assert.equal(Socket.all.length, 1);
      fireEvent.click(screen.getByRole("button", { name: words.here }));
      await socket(2);
    },
  ));

test("a computer with no browser says so once, and leads to its terminal", () =>
  connected(
    "browser1",
    () => assert.fail("asked to connect again"),
    async ({ socket, shell }) => {
      const first = await socket(1);
      first.opens();
      first.closes(4002);
      assert.ok(await screen.findByText(words.noDisplay));
      await new Promise((done) => setTimeout(done, 700));
      assert.equal(Socket.all.length, 1);
      fireEvent.click(screen.getByRole("button", { name: words.openTerminal }));
      (await socket(2)).opens();
      await waitFor(() => assert.ok(shell(), "the terminal opens in its place"));
    },
  ));

test("a computer that stopped is not asked for again, and leaves the list", () =>
  connected(
    "browser1",
    () => new Response("{}", { status: 404 }),
    async ({ socket }) => {
      const first = await socket(1);
      first.opens();
      first.closes(1006);
      assert.ok(await screen.findByText(words.unknown, undefined, { timeout: 4000 }));
      assert.equal(Socket.all.length, 1);
    },
  ));

test("another computer with no room waits in the list, opens by itself and can be cancelled", async () => {
  const waiting = { ...machine, status: "queued" as "queued" | "starting" | "ready" | "failed" };
  let listed = [waiting];
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: listed }),
    [`DELETE ${path}/${machine.id}`]: () => undefined,
  });
  try {
    render(<Panel selection={machine.id} />);
    assert.ok(await screen.findByText(words.queued));
    assert.equal(Socket.all.length, 0);
    listed = [{ ...waiting, status: "ready" }];
    await waitFor(() => assert.equal(Socket.all.length, 1, "opens without a press"), {
      timeout: 5000,
    });
    cleanup();
    listed = [{ ...waiting, status: "failed" }];
    render(<Panel selection={machine.id} />);
    assert.ok(await screen.findByText(words.unstarted));
    fireEvent.click(screen.getByRole("button", { name: words.dismiss }));
    assert.ok(await screen.findByText(words.joining));
    cleanup();
    listed = [waiting];
    render(<Panel selection={machine.id} />);
    fireEvent.click(await screen.findByRole("button", { name: words.leave }));
    assert.ok(await screen.findByText(words.joining));
    assert.equal(api.seen.filter((e) => e.method === "DELETE").length, 2);
  } finally {
    api.restore();
  }
});
