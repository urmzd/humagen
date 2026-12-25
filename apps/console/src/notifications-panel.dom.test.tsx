import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { MailMark, PlatformMessage, Source, Transport } from "./mail.ts";
import { NotificationsPanel } from "./NotificationsPanel.tsx";
import type { Route } from "./route.ts";

const words = defaultCopy.notifications.panel;
const views = defaultCopy.inboxViews;
const at = "2026-12-01T09:00:00Z";

const base = {
  from: { kind: "agent", name: "release-bot" },
  at,
  unread: true,
  budgets: {},
  sender: "release-bot",
} as const;
const approval = {
  ...base,
  id: "in-approval",
  subject: "release-bot wants to publish",
  kind: "approval",
  about: [
    { kind: "run", id: "run-1", label: "Run" },
    { kind: "thread", id: "s_release", label: "Release" },
  ],
  parts: [
    {
      id: "p1",
      type: "approval",
      approval: { id: "p1", summary: "Publish version 2.1?", decision: { kind: "pending" } },
    },
  ],
} as unknown as PlatformMessage;
const alert = {
  ...base,
  id: "in-alert",
  subject: "Confirm the owner",
  kind: "alert",
  about: [{ kind: "rule", id: "owners", label: "Owners" }],
  parts: [
    { id: "p2", type: "alert", alert: { id: "p2", service: "", title: "Confirm the owner" } },
  ],
} as unknown as PlatformMessage;
const note = {
  ...base,
  id: "in-note",
  subject: "Weekly update",
  unread: false,
  kind: "announcement",
  about: [],
  parts: [{ id: "p3", type: "text", text: "Three projects shipped." }],
} as unknown as PlatformMessage;

function mail() {
  let all = [approval, alert, note];
  const marks: [string[], MailMark][] = [];
  const counts = () => ({
    open: 2,
    unread: all.filter((m) => m.unread).length,
    updates: 0,
    inbox: all.length,
    hidden: 0,
  });
  const via: Transport & Required<Pick<Transport, "mark" | "readAll">> = {
    list: async ({ view }) => ({
      messages: view === "unread" ? all.filter((m) => m.unread) : all,
      next: null,
      ...counts(),
    }),
    get: async (id) => all.find((m) => m.id === id) as PlatformMessage,
    send: async (message) => message,
    mark: async (ids, what) => {
      marks.push([ids, what]);
      all = all.map((m) => (ids.includes(m.id) ? { ...m, unread: what === "unread" } : m));
      return { messages: all.filter((m) => ids.includes(m.id)), skipped: [], counts: counts() };
    },
    readAll: async () => {
      const marked = all.filter((m) => m.unread).length;
      all = all.map((m) => ({ ...m, unread: false }));
      return { marked, more: false, counts: counts() };
    },
  };
  return { via, marks };
}

function panel(docked = true) {
  const { via, marks } = mail();
  const opened: (Source | Route)[] = [];
  let closed = 0;
  render(
    <>
      <button type="button" data-notifications-toggle="">
        Bell
      </button>
      <p>The page</p>
      <NotificationsPanel
        signal={0}
        docked={docked}
        onOpen={(source) => opened.push(source)}
        onGo={(route) => opened.push(route)}
        onClose={() => closed++}
        via={via}
      />
    </>,
  );
  return { marks, opened, closed: () => closed };
}
const row = (id: string) =>
  waitFor(() => {
    const el = document.querySelector<HTMLElement>(`[data-notification="${id}"]`);
    assert.ok(el, id);
    return el;
  });

afterEach(cleanup);

test("each notification says what it asks, and leads to its session where it has one", async () => {
  const { opened, marks, closed } = panel();
  const asks = await row("in-approval");
  assert.match(asks.textContent ?? "", /Release Bot wants to publish/);
  assert.match(asks.textContent ?? "", /Publish version 2\.1\?/);
  assert.ok(within(asks).getByText(words.approve));
  assert.equal(asks.getAttribute("href"), "/messages/s_release");
  fireEvent.click(asks);
  assert.deepEqual(opened, [{ kind: "thread", id: "s_release", label: "Release" }]);
  assert.deepEqual(marks, [[["in-approval"], "read"]]);
  // In a column of its own it stays, for the next one.
  assert.equal(closed(), 0);
  // With no session it opens as a message, and an alert never repeats its title.
  const plain = await row("in-alert");
  assert.equal((plain.textContent ?? "").match(/Confirm the owner/g)?.length, 1);
  fireEvent.click(plain);
  assert.deepEqual(opened.at(-1), { page: "notifications", message: "in-alert" });
});

test("Unread counts what is left, and a notification is marked read or unread in place", async () => {
  const { marks } = panel();
  await row("in-note");
  fireEvent.click(screen.getByRole("button", { name: words.unread(2) }));
  await waitFor(() => assert.equal(document.querySelector('[data-notification="in-note"]'), null));
  await row("in-alert");
  fireEvent.click(screen.getByRole("button", { name: `${views.markRead}: Confirm the owner` }));
  await waitFor(() => assert.equal(document.querySelector('[data-notification="in-alert"]'), null));
  assert.ok(await screen.findByRole("button", { name: words.unread(1) }));
  fireEvent.click(screen.getByRole("button", { name: words.all }));
  fireEvent.click(
    await screen.findByRole("button", { name: `${views.markUnread}: Confirm the owner` }),
  );
  await screen.findByRole("button", { name: words.unread(2) });
  assert.deepEqual(marks, [
    [["in-alert"], "read"],
    [["in-alert"], "unread"],
  ]);
  // The menu clears the rest at once.
  fireEvent.click(screen.getByRole("button", { name: words.more }));
  fireEvent.click(await screen.findByRole("menuitem", { name: views.markAllRead }));
  assert.ok(await screen.findByRole("button", { name: views.unread }));
});

test("over the page it closes once something is opened or pressed outside, and Escape always closes it", async () => {
  const over = panel(false);
  // The row that opened it is left to close it, or one press would do both.
  fireEvent.pointerDown(screen.getByRole("button", { name: "Bell" }));
  assert.equal(over.closed(), 0);
  fireEvent.pointerDown(screen.getByText("The page"));
  assert.equal(over.closed(), 1);
  fireEvent.click(await row("in-approval"));
  assert.equal(over.closed(), 2);
  cleanup();
  const docked = panel(true);
  const region = screen.getByRole("region", { name: defaultCopy.notifications.title });
  assert.equal(document.activeElement, region, "the focus starts in it");
  fireEvent.pointerDown(screen.getByText("The page"));
  assert.equal(docked.closed(), 0);
  await row("in-approval");
  fireEvent.keyDown(region, { key: "ArrowDown" });
  assert.equal(document.activeElement, await row("in-approval"));
  fireEvent.keyDown(document.activeElement as HTMLElement, { key: "ArrowDown" });
  assert.equal(document.activeElement, await row("in-alert"));
  fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
  assert.equal(docked.closed(), 1);
});
