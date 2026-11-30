import { ApprovalBatch, defaultCopy } from "@humagen/components";
import { ActionId, type Approval } from "@humagen/core";
import { describe, expect, it } from "vitest";
import { decodeSlackAction, renderToSlack } from "./index";

const call = (id: string, summary: string): Approval => ({
  type: "approval",
  id,
  summary,
  tool: "deploy",
  args: { service: "web" },
  decision: { kind: "pending" },
});
// Real ids are long: a run's id and the questions' ids fill a menu value fast.
const run = "r0123456789abcdef0123456789abcdef";
const calls = [
  call("q0123456789abcdef0123456789abcd1", "Deploy web"),
  call("q0123456789abcdef0123456789abcd2", "Deploy api"),
  call("q0123456789abcdef0123456789abcd3", "Deploy jobs"),
];

type Element = {
  type: string;
  action_id: string;
  value?: string;
  text?: { text: string };
  options?: { text: { text: string }; value: string }[];
};
type Block = { type: string; block_id?: string; elements?: Element[] };
const blocks = () =>
  renderToSlack(<ApprovalBatch turnId={run} approvals={calls} />, { native: false })
    .blocks as Block[];
const elements = () => blocks().flatMap((b) => b.elements ?? []);
const name = `batch:${run}`;
// What Slack sends with a click: every ticked box of the message.
const ticked = (ids: string[]) => ({
  values: {
    [`checkboxes:${name}`]: {
      [`aui.select#${name}`]: { selected_options: ids.map((value) => ({ value })) },
    },
  },
});

describe("a batch of approvals in Slack", () => {
  it("fits every menu value, and Approve All never takes the ticks for its list", () => {
    const menu = elements().find((e) => e.type === "overflow");
    for (const o of menu?.options ?? []) {
      expect(o.value.length).toBeLessThanOrEqual(150);
      expect(() => JSON.parse(o.value)).not.toThrow();
    }
    const all = menu?.options?.find((o) => o.text.text === defaultCopy.approveAll(3));
    const ui = decodeSlackAction(
      { action_id: menu?.action_id ?? "", selected_option: { value: all?.value ?? "" } },
      ticked([calls[0]?.id ?? ""]),
    );
    expect(ui?.id).toBe(ActionId.approveAll);
    // Too long to carry its list, it carries none: the app reads the list
    // from the message Slack sent, never from the ticks.
    expect(ui?.payload.selection === undefined || ui?.payload.selection.length === 3).toBe(true);
  });

  it("sends the ticked calls with Approve Selected and Decline", () => {
    const selected = elements().find((e) => e.text?.text === defaultCopy.approveSelected);
    const ui = decodeSlackAction(
      { action_id: selected?.action_id ?? "", value: selected?.value ?? "" },
      ticked([calls[1]?.id ?? ""]),
    );
    expect(ui).toEqual({
      id: ActionId.approveSelected,
      payload: { turnId: run, target: name, selection: [calls[1]?.id] },
    });
    const decline = elements().find((e) => e.text?.text === defaultCopy.declineSelected);
    expect(
      decodeSlackAction(
        { action_id: decline?.action_id ?? "", value: decline?.value ?? "" },
        ticked([]),
      )?.payload.selection,
    ).toEqual([]);
  });
});
