import assert from "node:assert/strict";
import { test } from "node:test";
import type { Client } from "./api.ts";
import { slackChannel, slackRef } from "./slack-ref.ts";

const app = (id: string, team?: string) => ({ id, surface: "slack", identity: { team } }) as Client;

test("an address copied from Slack is read as the channel it is in", () => {
  for (const [address, ref] of [
    // A channel's Copy link, and a message's, in a thread or not.
    ["https://acme.slack.com/archives/C0LAUNCH", { channel: "C0LAUNCH" }],
    ["  https://acme.slack.com/archives/C0LAUNCH/\n", { channel: "C0LAUNCH" }],
    ["https://acme.slack.com/archives/C0LAUNCH/p1358546517000008", { channel: "C0LAUNCH" }],
    [
      "https://acme.slack.com/archives/C0LAUNCH/p135854651700023?thread_ts=1358546515.000008&cid=C0LAUNCH",
      { channel: "C0LAUNCH" },
    ],
    ["https://acme.enterprise.slack.com/archives/G0QUIET", { channel: "G0QUIET" }],
    ["https://acme.slack.com/archives/D0ANA", { channel: "D0ANA" }],
    // The web client's own address, and a deep link, name the workspace too.
    ["https://app.slack.com/client/T0ACME/C0LAUNCH", { channel: "C0LAUNCH", team: "T0ACME" }],
    [
      "https://app.slack.com/client/T0ACME/C0LAUNCH/thread/C0LAUNCH-1699.1",
      { channel: "C0LAUNCH", team: "T0ACME" },
    ],
    ["slack://channel?team=T0ACME&id=C0LAUNCH", { channel: "C0LAUNCH", team: "T0ACME" }],
    // An organization is not a workspace an app is known by.
    ["https://app.slack.com/client/E0ORG/C0LAUNCH", { channel: "C0LAUNCH" }],
  ] as const)
    assert.deepEqual(slackRef(address), ref, address);
});

test("nothing but Slack's own address of a channel is one", () => {
  for (const other of [
    "",
    "C0LAUNCH",
    "#launch",
    "https://evil.test/archives/C0LAUNCH",
    "https://acme.slack.com.evil.test/archives/C0LAUNCH",
    "https://notslack.com/archives/C0LAUNCH",
    "http://acme.slack.com/archives/C0LAUNCH",
    "https://acme.slack.com/files/U0ANA/F0PLAN/plan.pdf",
    "https://acme.slack.com/archives/U0ANA",
    "https://app.slack.com/client/T0ACME",
    "slack://user?team=T0ACME&id=U0ANA",
    "javascript:alert(1)",
  ])
    assert.equal(slackRef(other), undefined, other);
});

test("a channel is read with the app to reach it through, or with why there is none", () => {
  const apps = [app("acme", "T0ACME"), app("acme-two", "T0ACME"), app("field", "T0FIELD")];
  const read = (text: string, chosen = "acme") => slackChannel(text, apps, chosen);
  assert.deepEqual(read(" c0launch "), { channel: "C0LAUNCH", client: "acme" });
  assert.deepEqual(read("#launch"), { problem: "invalid" });
  assert.deepEqual(read("D0ANA"), { problem: "invalid" });
  assert.deepEqual(read("https://acme.slack.com/archives/D0ANA"), { problem: "direct" });
  // Its host names no workspace id, so the person's choice of app holds.
  assert.deepEqual(read("https://acme.slack.com/archives/C0LAUNCH", "field"), {
    channel: "C0LAUNCH",
    client: "field",
  });
  const web = "https://app.slack.com/client/T0ACME/C0LAUNCH";
  assert.deepEqual(read(web, "field"), { channel: "C0LAUNCH", client: "acme" });
  assert.deepEqual(read(web, "acme-two"), { channel: "C0LAUNCH", client: "acme-two" });
  assert.deepEqual(read("https://app.slack.com/client/T0OTHER/C0LAUNCH"), { problem: "workspace" });
});
