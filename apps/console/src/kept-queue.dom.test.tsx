import assert from "node:assert/strict";
import { afterEach, beforeEach, test } from "node:test";
import type { QueuedMessage } from "@humagen/core";
import { useQueue } from "@humagen/web";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { CompanyMark } from "./BrandMark.tsx";
import { servedBranding } from "./branding.ts";
import { clearDrafts, setDraftOwner } from "./drafts.ts";
import { keepQueue, keptQueue } from "./keptQueue.ts";

// Messages that wait in a session outlive a reload of its tab, and wait for
// the person rather than going on their own.

const me = { tenant: "acme", kind: "user", subject: "ada" } as const;
beforeEach(() => setDraftOwner(me));
afterEach(() => {
  cleanup();
  clearDrafts();
});

const msg = (id: string, more: Partial<QueuedMessage> = {}): QueuedMessage => ({
  id,
  text: `say ${id}`,
  queuedAt: "2026-12-21T09:00:00Z",
  ...more,
});

function Page({ sent }: { sent: string[] }) {
  const queue = useQueue({
    kept: { read: () => keptQueue("s1"), write: (pending) => keepQueue("s1", pending) },
    onStart: (m) => sent.push(m.text),
    onInterrupt: () => {},
  });
  return (
    <>
      <output>{`${queue.state.status} ${queue.state.pending.map((m) => m.text).join(", ")}`}</output>
      <button type="button" onClick={() => queue.send("one")}>
        one
      </button>
      <button type="button" onClick={() => queue.send("two")}>
        two
      </button>
      <button type="button" onClick={queue.resume}>
        resume
      </button>
    </>
  );
}
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

test("a waiting message is still there after a reload, and goes only when the person says", () => {
  const sent: string[] = [];
  const first = render(<Page sent={sent} />);
  press("one");
  press("two");
  assert.deepEqual(sent, ["one"]);
  first.unmount();
  render(<Page sent={sent} />);
  assert.equal(screen.getByRole("status").textContent, "held two");
  assert.deepEqual(sent, ["one"], "nothing goes on its own, and what was sent is not sent again");
  press("resume");
  assert.deepEqual(sent, ["one", "two"]);
  assert.deepEqual(keptQueue("s1"), [], "a sent message is kept no longer");
});

test("what is kept belongs to one session and one person", () => {
  keepQueue("s1", [msg("a")]);
  assert.deepEqual(keptQueue("s2"), []);
  setDraftOwner({ ...me, subject: "grace" });
  assert.deepEqual(keptQueue("s1"), []);
});

test("a message whose file is still in the browser, and picked activity, are not kept", () => {
  keepQueue("s1", [
    msg("a", { uploads: [{ name: "a.png", data: "aGk=" }] }),
    msg("b", { activity: { included: ["x"], bare: [] } }),
  ]);
  assert.deepEqual(keptQueue("s1"), [msg("b")]);
});

test("the company's logo is drawn ahead of the product's only when branding sets one", () => {
  const branding = servedBranding("Atlas");
  const { container, rerender } = render(<CompanyMark branding={branding} />);
  assert.equal(container.innerHTML, "");
  rerender(
    <CompanyMark
      branding={{ ...branding, company_logo: "/c.svg", company_logo_alt: "Acme Holdings" }}
    />,
  );
  assert.equal(screen.getByRole("img", { name: "Acme Holdings" }).getAttribute("src"), "/c.svg");
});
