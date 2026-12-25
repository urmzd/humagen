import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { stubFetch } from "./dom.ts";
import { PhoneTabs } from "./PhoneTabs.tsx";
import { parse, type Route } from "./route.ts";
import { SessionUsageRing } from "./SessionUsage.tsx";

// The phone's tab bar and the context ring in a session's header.

let mounted = false;
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!mounted) return;
  mounted = false;
  cleanup();
  net?.restore();
  net = undefined;
});

function bar(path: string, can: (permission: string) => boolean = () => true, inboxCount = 0) {
  mounted = true;
  const went: Route[] = [];
  render(
    <PhoneTabs
      route={parse(path, "")}
      go={(r) => went.push(r)}
      can={can}
      inboxCount={inboxCount}
    />,
  );
  return went;
}

test("a phone reaches every place from the bottom edge, and the bell says how many wait", () => {
  const went = bar("/sessions", () => true, 3);
  const tabs = within(screen.getByRole("navigation", { name: "Places" }));
  assert.deepEqual(
    tabs.getAllByRole("link").map((a) => a.getAttribute("aria-label")),
    ["Sessions", "Notifications, 3 waiting", "Projects", "Library", "Customize"],
  );
  assert.equal(tabs.getByRole("link", { name: "Sessions" }).getAttribute("aria-current"), "page");
  fireEvent.click(tabs.getByRole("link", { name: "Notifications, 3 waiting" }));
  assert.deepEqual(went, [{ page: "alerts" }]);
});

test("inside a session the bar marks Sessions as its place, not as the page", () => {
  bar("/messages/s_1");
  assert.equal(screen.getByRole("link", { name: "Sessions" }).getAttribute("aria-current"), "true");
});

test("a bar with one place to go is not drawn", () => {
  bar("/files", (p) => p === "artifacts:read");
  assert.equal(screen.queryByRole("navigation", { name: "Places" }), null);
});

test("the ring says how full the context is, and leaves the glyph until there is a reading", async () => {
  mounted = true;
  net = stubFetch({
    "GET /api/v1/sessions/s_1/usage": () => ({
      tokens: 44_000,
      runs: 2,
      agents: [],
      context: { tokens: 44_000, window: 200_000 },
    }),
    "GET /api/v1/usage": () => ({ scopes: [] }),
  });
  render(<SessionUsageRing thread="s_1" agents={[]} version="1" fallback={<span>glyph</span>} />);
  assert.ok(screen.getByText("glyph"));
  assert.ok(await screen.findByText("22"));
  assert.equal(screen.queryByText("glyph"), null);
});
