import assert from "node:assert/strict";
import { test } from "node:test";
import type { Locator, Page } from "playwright-core";
import { defaultCopy } from "../../packages/components/src/copy.ts";
import { fixtureResponse } from "./native.ts";
import type { SessionFixtures } from "./session-fixtures.ts";
import { sessionScreens } from "./sessions.ts";
import { viewports } from "./viewports.ts";

const ids = {
  work: { id: "s_work" },
  review: { id: "s_review" },
  approval: { id: "s_approval" },
  child: { id: "s_child" },
  inlineCode: { id: "s_inline" },
  stepLimit: { id: "s_step" },
  stepLimitFailed: { id: "s_step_failed" },
  shared: { id: "s_shared" },
  side: { id: "s_side", through: "run_shared" },
  draft: "th-0123456789abcdef",
  whoAgent: { id: "s_who_agent" },
  whoNamed: { id: "s_who_named" },
} as SessionFixtures;

/** Runs selector actions without starting Playwright or claiming browser validation. */
function recorder({ fileContent = "" } = {}) {
  const calls: { action: string; selector: string }[] = [];
  const role = (name: string, options?: { name?: string | RegExp }) =>
    `${name}:${String(options?.name ?? "")}`;
  const locate = (selector: string): Locator =>
    ({
      getByRole: (name: string, options?: { name?: string | RegExp }) =>
        locate(`${selector}>${role(name, options)}`),
      getByText: (text: string) => locate(`${selector}>text:${text}`),
      locator: (next: string) => locate(`${selector}>${next}`),
      isVisible: async () => true,
      count: async () => (selector === "testid:drawer-button" ? 1 : 0),
      evaluate: async () => true,
      boundingBox: async () => ({ x: 0, width: 390 }),
      inputValue: async () => {
        assert.equal(selector, `dialog:Workspace>textbox:${defaultCopy.editor.edit("plan.md")}`);
        return fileContent;
      },
      scrollIntoViewIfNeeded: async () => calls.push({ action: "scroll", selector }),
      first: () => locate(selector),
      or: (other: Locator) => locate(`${selector}|${String(other)}`),
      toString: () => selector,
      waitFor: async () => calls.push({ action: "wait", selector }),
      click: async () => calls.push({ action: "click", selector }),
    }) as unknown as Locator;
  const page = {
    getByRole: (name: string, options?: { name?: string | RegExp }) => locate(role(name, options)),
    getByText: (text: string) => locate(`text:${text}`),
    getByTestId: (id: string) => locate(`testid:${id}`),
    waitForURL: async (selector: string) => calls.push({ action: "navigate", selector }),
    locator: locate,
    viewportSize: () => ({ width: 390, height: 844 }),
  } as unknown as Page;
  return { page, calls };
}

test("the canonical session suite keeps 86 unique states at all five widths", () => {
  const screens = sessionScreens(ids);
  assert.equal(screens.length, 86);
  assert.equal(new Set(screens.map((screen) => screen.name)).size, screens.length);
  assert.equal(screens.length * viewports().length, 430);
  for (const [name, path] of Object.entries({
    new: "/",
    "home-next-actions": "/",
    "home-skills": "/",
    "session-reply-approval": "/messages/s_work",
    sessions: "/sessions",
    alerts: "/alerts",
    "alerts-selection": "/alerts",
    "notifications-selection": "/notifications",
    "notifications-muted": "/settings/notifications",
    "project-action-items": "/projects/Launch",
    agents: "/agents",
    "agent-instructions": "/agents",
    connections: "/settings/apps",
    app: "/settings/apps/github/screens-github",
    "app-setup": "/settings/apps",
    "app-capabilities": "/settings/apps/github/screens-github/capabilities",
    "settings-accounts-google-sign-in-failed": "/settings/plugins",
    artifacts: "/files?tab=deliverables",
    "project-setup": "/projects/Launch/setup",
    "corpus-setup": "/knowledge-setup",
    "get-started": "/get-started",
    people: "/settings/people",
    "people-waiting": "/settings/people/waiting",
    "people-invite": "/settings/people",
    join: "/join",
    settings: "/settings/appearance",
    audit: "/settings/audit",
    "workbench-coordinator": "/messages/s_who_agent",
    "session-legacy-routing": "/messages/s_who_named",
    "session-pane-tabs": "/messages/s_work?panel=details",
    "memory-suggested": "/library/memory",
    "agent-memory-suggested": "/agents/screens-writer/memory",
    "session-changes-diff": "/messages/s_work?panel=details&bench=changes&benchRef=plan.md",
    "notifications-panel": "/messages/s_work",
    "session-details": "/messages/s_work?panel=details",
    "project-instructions": "/projects/Launch",
  })) {
    assert.equal(screens.find((screen) => screen.name === name)?.path, path);
  }
  assert.ok(!screens.some((screen) => screen.name === "library"));
  // A server without side threads captures the shared session alone.
  assert.equal(sessionScreens({ ...ids, side: undefined }).length, screens.length - 3);
  assert.equal(screens.find((screen) => screen.name === "side-thread")?.path, "/messages/s_side");
  assert.equal(
    screens.find((screen) => screen.name === "side-thread-draft")?.path,
    "/messages/s_shared?panel=details&bench=computers&benchRef=side:new:run_shared",
  );
});

test("Files opens the actual native multi-step draft from its list", async () => {
  const response = fixtureResponse({
    messages: [
      { role: "user", content: "Write a multi-step plan for launch." },
      { role: "assistant", content: "Step one" },
      { role: "assistant", content: "Step two" },
    ],
  });
  assert.ok("tool_calls" in response.delta);
  const write = response.delta.tool_calls?.[0];
  assert.equal(write?.function.name, "file_write");
  const file = JSON.parse(write?.function.arguments ?? "{}");
  assert.equal(file.path, "plan.md");
  const scenario = sessionScreens(ids).find((screen) => screen.name === "session-details-files");
  assert.equal(scenario?.path, "/messages/s_work?panel=files");
  assert.ok(scenario?.act);
  const { page, calls } = recorder({ fileContent: file.content });
  await scenario.act(page);
  const clicked = calls.filter((call) => call.action === "click").map((call) => call.selector);
  assert.deepEqual(clicked.slice(-3), [
    'dialog:Workspace>[data-slot="file-browser"]>button:plan.md',
    `dialog:Workspace>button:${defaultCopy.workspaceFiles.edit}`,
    `dialog:Workspace>button:${defaultCopy.workspaceFiles.preview}`,
  ]);
  assert.deepEqual(calls.at(-1), {
    action: "scroll",
    selector: "dialog:Workspace>text:Developer owns the briefing",
  });
  await assert.rejects(scenario.act(recorder({ fileContent: "A stale or missing draft" }).page), {
    message: /native work-session file must contain/,
  });
});

test("navigation checks every current destination as a real link", async () => {
  const { page, calls } = recorder();
  await sessionScreens(ids)
    .find((screen) => screen.name === "navigation")
    ?.act?.(page);
  assert.deepEqual(
    calls.filter((call) => call.action === "navigate" || call.selector === "testid:drawer-button"),
    [
      { action: "navigate", selector: "**/agents" },
      { action: "navigate", selector: "**/sessions" },
      { action: "click", selector: "testid:drawer-button" },
    ],
  );
  assert.deepEqual(
    calls
      .filter((call) => call.action === "wait" && call.selector.startsWith("navigation:Sections>"))
      .map((call) => call.selector),
    ["New", "Projects", "Library", "Customize"].map(
      (name) => `navigation:Sections>link:/^${name}(?:[ ,]|$)/`,
    ),
  );
});

test("artifacts waits for loaded content and Connections waits for its MCPs", async () => {
  const { page, calls } = recorder();
  const screens = sessionScreens(ids);
  await screens.find((screen) => screen.name === "artifacts")?.act?.(page);
  await screens.find((screen) => screen.name === "connections-mcps")?.act?.(page);
  assert.deepEqual(calls, [
    { action: "wait", selector: "searchbox:Search" },
    { action: "wait", selector: "combobox:Made by>text:Made by agents" },
    { action: "wait", selector: "list:Deliverables|text:Nothing matches" },
    { action: "wait", selector: "heading:Plugins" },
    { action: "wait", selector: "region:MCPs" },
  ]);
});

test("session-list readiness requires a native link to the seeded session", async () => {
  const { page, calls } = recorder();
  await sessionScreens(ids)
    .find((screen) => screen.name === "sessions")
    ?.act?.(page);
  assert.ok(
    calls.some(
      (call) => call.action === "wait" && call.selector === 'main a[href="/messages/s_work"]',
    ),
  );
});
