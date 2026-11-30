import { ActionId, type Approval, type Turn } from "@humagen/core";
import { batchTurn } from "@humagen/core/fixtures";
import { describe, expect, it } from "vitest";
import { taskDecision } from "./components";
import { defaultCopy } from "./copy";

const approveAllOf = (turn: Turn, id: string) => {
  const item = taskDecision(turn, id, defaultCopy)?.menu.find(
    (m) => m.action.id === ActionId.approveAll,
  );
  return (
    item && {
      label: item.label,
      selection: (item.action.payload as { selection?: string[] }).selection,
    }
  );
};

describe("Approve All on a gated step", () => {
  it("carries exactly the calls it counts, so nothing added later is approved by it", () => {
    const all = approveAllOf(batchTurn, "a1");
    const ids = batchTurn.interrupts.map((i) => i.id);
    expect(all?.label).toBe(defaultCopy.approveAll(ids.length));
    expect(all?.selection).toEqual(ids);
  });

  it("leaves out a call with a long value, which is approved on its own", () => {
    const long: Approval = {
      ...(batchTurn.interrupts[1] as Approval),
      id: "a3",
      preview: [{ label: "Body", value: "x".repeat(2000) }],
    };
    const turn = { ...batchTurn, interrupts: [...batchTurn.interrupts, long] };
    const all = approveAllOf(turn, "a1");
    expect(all?.selection).toEqual(["a1", "a2"]);
    expect(all?.label).toBe(defaultCopy.approveAll(2));
    // Not offered from the long call's own row.
    expect(approveAllOf(turn, "a3")).toBeUndefined();
  });

  it("is not offered for a single call that waits", () => {
    const one = { ...batchTurn, interrupts: batchTurn.interrupts.slice(0, 1) };
    expect(approveAllOf(one, "a1")).toBeUndefined();
  });
});
