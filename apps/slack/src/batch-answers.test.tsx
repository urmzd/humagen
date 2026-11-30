import "./react.ts";
import assert from "node:assert/strict";
import { test } from "node:test";
import { defaultCopy } from "@humagen/components";
import type { Approval } from "@humagen/core";
import { approvalCarousel } from "@humagen/render-slack";
import { click, OTHER_USER, SUBJECT, settle, TEAM, USER, type World, world } from "./harness.ts";
import { HumagenError } from "./humagen.ts";

const CLIENT = "app";
const RUN = "r1";
const TS = "1700000000.000200";
const words = defaultCopy.batchAnswers;

function mapped(): World {
  const w = world({ clientId: CLIENT });
  w.humagen.clients.set(CLIENT, {
    id: CLIENT,
    surface: "slack",
    enabled: true,
    default_agent: "lead",
    identity: { team: TEAM },
    slack: { machine: SUBJECT, people: { [USER]: "ana", [OTHER_USER]: "olu" } },
  });
  return w;
}

const call = (id: string, tool: string, args: Record<string, unknown>): Approval => ({
  type: "approval",
  id,
  summary: `Run ${tool}?`,
  tool,
  args,
  decision: { kind: "pending" },
});
// A long value keeps a call out of the list: Slack draws the checklist, with
// the long call on its own card under it.
const long = call("a1", "set_prompt", { config: { text: "x".repeat(400), more: { deep: true } } });
const listed = [call("a2", "t", { x: "y" }), call("a3", "u", { z: "w" })];
const blocks = approvalCarousel([long, ...listed], { turnId: RUN }).blocks as unknown[];
const name = `batch:${RUN}`;
const ticked = (ids: string[]) => ({
  values: {
    [`checkboxes:${name}`]: {
      [`aui.select#${name}`]: { selected_options: ids.map((value) => ({ value })) },
    },
  },
});

async function press(w: World, label: string, state?: unknown) {
  await w.app.handle(
    click(blocks, label, { ts: TS, user: OTHER_USER, ...(state ? { state } : {}) }),
  );
  await settle();
  await w.app.idle();
}
const whispered = (w: World) => w.slack.of("chat.postEphemeral").map((c) => String(c.text));

test("Approve All answers the listed calls, as the person who pressed it, and nothing else", async () => {
  const w = mapped();
  await press(w, defaultCopy.approveAll(2), ticked(["a2"]));
  assert.equal(w.humagen.batches.length, 1);
  assert.deepEqual(w.humagen.batches[0]?.batch, {
    run: RUN,
    body: { action: "approve", questions: ["a2", "a3"] },
  });
  assert.deepEqual(w.humagen.batches[0]?.as, { client: CLIENT, user: OTHER_USER });
  assert.equal(w.humagen.answered.length, 0, "no call is answered one by one");
  assert.deepEqual(whispered(w), [], "every call went as asked: the cards say so");
});

test("Cancel All denies the listed calls, and Approve Selected only the ticked ones", async () => {
  const w = mapped();
  await press(w, defaultCopy.denyAll);
  assert.deepEqual(w.humagen.batches.at(-1)?.batch.body, {
    action: "deny",
    questions: ["a2", "a3"],
  });
  // A tick of a call the list does not show (the long one, or one added since) is dropped.
  await press(w, defaultCopy.approveSelected, ticked(["a3", "a1", "a9"]));
  assert.deepEqual(w.humagen.batches.at(-1)?.batch.body, { action: "approve", questions: ["a3"] });
});

test("nothing ticked answers nothing, and says so", async () => {
  const w = mapped();
  await press(w, defaultCopy.approveSelected, ticked([]));
  assert.equal(w.humagen.batches.length, 0);
  assert.deepEqual(whispered(w), [words.noneChosen]);
});

test("a partial batch tells the person which calls did not go through, and why", async () => {
  const w = mapped();
  w.humagen.batchSays.set("a2", {
    status: "refused",
    reason: "ana asked for this work, so someone else must approve its calls",
  });
  w.humagen.batchSays.set("a3", { status: "settled", by: "pat" });
  await press(w, defaultCopy.approveAll(2));
  const [said] = whispered(w);
  assert.ok(said?.startsWith(words.approved(0, 2)), said ?? "");
  assert.ok(
    said?.includes(
      words.refused(
        "Run t (x: y)",
        "ana asked for this work, so someone else must approve its calls",
      ),
    ),
    said ?? "",
  );
  assert.ok(said?.includes(words.settled("Run u (z: w)", words.approvedBy("pat"))), said ?? "");
});

test("a batch refused as a whole says so", async () => {
  const w = mapped();
  w.humagen.refuseBatch = new HumagenError(403, "forbidden");
  await press(w, defaultCopy.approveAll(2));
  assert.deepEqual(whispered(w), [defaultCopy.noPermission]);
});

test("a batch pressed where no message lists its calls answers nothing, and says where to answer", async () => {
  const w = mapped();
  const envelope = click(blocks, defaultCopy.approveAll(2), { ts: TS, user: OTHER_USER });
  delete (envelope.payload as { message?: unknown }).message;
  await w.app.handle(envelope);
  await settle();
  await w.app.idle();
  assert.equal(w.humagen.batches.length, 0);
  assert.deepEqual(whispered(w), [words.fromMessage]);
});
