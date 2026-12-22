import assert from "node:assert/strict";
import { test } from "node:test";
import type { AgentSession } from "../../../packages/client/src/generated/types.ts";
import { sessionPage } from "./sessionAdapter.ts";

test("a specialist's sessions are every one it was called into, and no other child", () => {
  const child = (id: string, label: string) => ({ id, agent: "ops", label });
  const page = sessionPage({
    thread: { id: "s_root" },
    agent: "humagen",
    messages: [],
    children: [
      child("s_1", "specialist"),
      child("s_2", "specialist-2"),
      child("s_3", ""),
      child("s_4", "specialist-notes"),
    ],
  } as unknown as AgentSession);
  assert.deepEqual(
    page.specialists?.map((s) => s.id),
    ["s_1", "s_2"],
  );
});
