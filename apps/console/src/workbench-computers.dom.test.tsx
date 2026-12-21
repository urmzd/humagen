import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";
import { computerSelection, nextTab, sshCommand } from "./computer.ts";
import { stubFetch } from "./dom.ts";
import { PrivateWork } from "./privateWork.tsx";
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

afterEach(() => {
  cleanup();
  forgetSessionOptions();
  sessionStorage.removeItem(`computer-tabs:${machine.id}`);
});

test("private computers validate links, tab limits and the SSH command", () => {
  assert.equal(computerSelection("pc-x.terminal9").tab, undefined);
  assert.equal(computerSelection("pc-x.browser2").tab, "browser2");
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

test("computer creation asks for a ready image and grants no agent access in the room", async () => {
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
    fireEvent.click(await screen.findByRole("button", { name: words.add }));
    const drawer = await screen.findByRole("dialog", { name: words.add });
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
    const ssh = await screen.findByRole("button", { name: words.tab.ssh });
    assert.deepEqual(api.seen.find((e) => e.method === "POST")?.body, {
      name: "Dev",
      image: "dev",
      class: "small",
      agent: false,
    });
    fireEvent.click(ssh);
    assert.ok(await screen.findByText("humagen-ssh s_ui pc-1234567 AQID"));
    fireEvent.click(screen.getByRole("tab", { name: words.settings }));
    fireEvent.click(screen.getByRole("button", { name: words.stop }));
    assert.equal(
      api.seen.some((e) => e.method === "DELETE"),
      false,
    );
    fireEvent.click(screen.getByRole("button", { name: words.stop }));
    assert.ok(await screen.findByText(words.empty));
    assert.equal(api.seen.at(-1)?.method, "DELETE");
  } finally {
    api.restore();
  }
});

test("agent access is opt-in inside a side thread and requires its own computer", async () => {
  const api = stubFetch({
    "GET /api/v1/sessions/options": () => options,
    [`GET ${path}`]: () => ({ computers: [] }),
    [`POST ${path}`]: () => ({ ...machine, agent: true }),
  });
  try {
    render(
      <PrivateWork.Provider value={{ side: true }}>
        <Panel />
      </PrivateWork.Provider>,
    );
    fireEvent.click(await screen.findByRole("button", { name: words.add }));
    const drawer = await screen.findByRole("dialog", { name: words.add });
    const grant = within(drawer).getByRole("checkbox") as HTMLInputElement;
    assert.equal(grant.checked, false);
    fireEvent.click(grant);
    fireEvent.change(within(drawer).getByLabelText(words.name), {
      target: { value: machine.name },
    });
    fireEvent.click(within(drawer).getByRole("button", { name: words.start }));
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
  const real = globalThis.WebSocket;
  const sockets: Socket[] = [];
  class Socket {
    static OPEN = 1;
    readyState = 1;
    sent: unknown[] = [];
    closed = false;
    onopen?: () => void;
    constructor(readonly url: string) {
      sockets.push(this);
    }
    send(data: string) {
      this.sent.push(JSON.parse(data));
    }
    close() {
      this.closed = true;
    }
  }
  globalThis.WebSocket = Socket as unknown as typeof WebSocket;
  try {
    render(<Panel selection={`${machine.id}.browser1`} />);
    assert.ok(await screen.findByRole("tab", { name: "Browser 1" }));
    assert.equal(
      sockets[0]?.url,
      `ws://localhost:5173${path}/${machine.id}/connect?kind=browser&tab=browser1`,
    );
    fireEvent.click(screen.getByRole("button", { name: words.newTab }));
    fireEvent.click(await screen.findByRole("option", { name: words.tab.browser }));
    assert.ok(await screen.findByRole("tab", { name: "Browser 2" }));
    assert.equal(sockets[0]?.closed, true);
    assert.equal(sockets[0]?.sent.length, 0);
    assert.ok(sockets[1]?.url.endsWith("tab=browser2"));
    act(() => sockets[1]?.onopen?.());
    fireEvent.click(screen.getByRole("button", { name: words.close(words.tab.browser) }));
    assert.deepEqual(sockets[1]?.sent, [{ type: "close" }]);
    assert.equal(sockets[2]?.url, sockets[0]?.url);
  } finally {
    globalThis.WebSocket = real;
    api.restore();
  }
});

/** Stands in for the console's sockets, closed and opened by the test. */
class Socket {
  static OPEN = 1;
  static all: Socket[] = [];
  readyState = 1;
  sent: unknown[] = [];
  onopen?: () => void;
  onclose?: (event: { code: number }) => void;
  onmessage?: (event: { data: ArrayBuffer }) => void;
  constructor() {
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
  const real = globalThis.WebSocket;
  Socket.all = [];
  globalThis.WebSocket = Socket as unknown as typeof WebSocket;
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
    globalThis.WebSocket = real;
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

test("a computer with no room waits in the list, opens by itself and can be cancelled", async () => {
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
    assert.equal(screen.queryByRole("button", { name: words.tab.terminal }), null);
    listed = [{ ...waiting, status: "ready" }];
    assert.ok(
      await screen.findByRole("button", { name: words.tab.terminal }, { timeout: 5000 }),
      "opens without a press",
    );
    cleanup();
    listed = [{ ...waiting, status: "failed" }];
    render(<Panel selection={machine.id} />);
    assert.ok(await screen.findByText(words.unstarted));
    fireEvent.click(screen.getByRole("button", { name: words.dismiss }));
    assert.ok(await screen.findByText(words.empty));
    cleanup();
    listed = [waiting];
    render(<Panel selection={machine.id} />);
    fireEvent.click(await screen.findByRole("button", { name: words.leave }));
    assert.ok(await screen.findByText(words.empty));
    assert.equal(api.seen.filter((e) => e.method === "DELETE").length, 2);
  } finally {
    api.restore();
  }
});
