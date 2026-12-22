import assert from "node:assert/strict";
import test from "node:test";
import type { ThreadTurn } from "./api.ts";
import { availableConnections, sessionHints, suggestion } from "./sessionHints.ts";

function message(text: string, by = "ada", via = "console"): ThreadTurn {
  return {
    kind: "message",
    message: {
      id: "m",
      by,
      via,
      text,
      name: by,
      thread: "one",
      mentions: [],
      at: "2026-01-01T00:00:00Z",
    },
  };
}

test("reuse only recent personal console prompts, newest first", () => {
  const turns = [
    message("Review old work"),
    ...Array.from({ length: 96 }, () => message("Review their work", "bob")),
    message("Review sales"),
    message("Review open PRs", "ada-id"),
    message("Review Slack", "ada", "slack"),
    message("Review a\nsecond line"),
    message("!rm"),
    message("Replying to someone"),
  ];
  const h = { ...sessionHints(turns, "ada-id", "humagen", "ada"), providers: [] };
  assert.deepEqual(h.history, ["Review open PRs", "Review sales"]);
  assert.deepEqual(suggestion(h, "rev"), { kind: "history", text: "Review open PRs" });
  assert.equal(suggestion(h, "Re"), undefined);
  assert.equal(suggestion(h, "Review open PRs"), undefined);
  assert.equal(suggestion(h, "@rev"), undefined);
  assert.deepEqual(sessionHints(turns, "", "humagen", "ada").history, []);
});

test("suggest a connection only for an available unconnected provider named as a word", () => {
  const providers = availableConnections([
    { provider: "slack", transport: "http", tools: 2, connected: false },
    { provider: "gamma", transport: "stdio", tools: 0, connected: false },
    { provider: "github", transport: "http", tools: 2, connected: true },
  ]);
  assert.deepEqual(providers, ["slack"]);
  const hints = { providers, history: [] };
  assert.equal(suggestion(hints, "slackline"), undefined);
  assert.equal(suggestion(hints, "/check slack"), undefined);
  assert.deepEqual(suggestion(hints, "Check Slack."), { kind: "connect", text: "slack" });
  assert.equal(suggestion(hints, "Check GitHub"), undefined);
});

test("only offer the last completed personal coordinator recommendation", () => {
  const turn = {
    kind: "run",
    run: {
      agent: "humagen",
      status: "completed",
      actor: { user: "ada" },
      outcome: { kind: "recommendation", next_action: "  Check the release. " },
    },
  } as ThreadTurn;
  const h = { ...sessionHints([turn], "ada", "humagen"), providers: [] };
  assert.deepEqual(suggestion(h, ""), { kind: "next", text: "Check the release." });
  assert.equal(sessionHints([turn], "bob", "humagen").next, undefined);
  assert.equal(sessionHints([turn], "ada", "coordinator").next, undefined);
  assert.equal(sessionHints([turn, message("Another request")], "ada", "humagen").next, undefined);
});
