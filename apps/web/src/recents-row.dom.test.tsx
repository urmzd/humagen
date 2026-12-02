import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, renderHook, waitFor } from "@testing-library/react";
import { stubFetch } from "./dom.ts";
import { useRecentsRow } from "./recents.ts";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const settle = () => new Promise((r) => setTimeout(r, 60));

test("a session opened at its address asks nothing while the list is being read, and is its own row once listed", async () => {
  const server = stubFetch({});
  net = server;
  const { result, rerender } = renderHook(
    ({ listed, reading }) => useRecentsRow("s_mine", listed, reading),
    { initialProps: { listed: false, reading: true } },
  );
  await settle();
  assert.equal(result.current, null, "no row is marked while that is found out");
  assert.equal(
    server.seen.length,
    0,
    "the session the page is reading is not read again to find its root",
  );
  // The list lands, and holds it.
  rerender({ listed: true, reading: false });
  assert.equal(result.current, "s_mine");
  await settle();
  assert.equal(server.seen.length, 0);
});

test("an agent's session the list does not hold is shown as its root's row, found once the list is read", async () => {
  const server = stubFetch({
    "GET /api/sessions/s_child": () => ({ id: "s_child", parent: "s_root" }),
    "GET /api/sessions/s_root": () => ({ id: "s_root", parent: "" }),
  });
  net = server;
  const { result, rerender } = renderHook(
    ({ reading }) => useRecentsRow("s_child", false, reading),
    { initialProps: { reading: true } },
  );
  await settle();
  assert.equal(server.seen.length, 0);
  rerender({ reading: false });
  await waitFor(() => assert.equal(result.current, "s_root"));
  assert.deepEqual(
    server.seen.map((s) => s.path),
    ["/api/sessions/s_child", "/api/sessions/s_root"],
  );
});
