import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Menu, type Option } from "./ui.tsx";

// The shared Menu once open: its filter is a combobox over the list, its
// groups are labelled, the row the keys reached is ringed, and a pane's menu
// fits the pane it is in.

const undo: (() => void)[] = [];
afterEach(() => {
  cleanup();
  for (const put of undo.splice(0).reverse()) put();
});

const many: Option[] = Array.from({ length: 10 }, (_, i) => ({
  value: `agent-${i}`,
  label: `Agent ${i}`,
  keywords: `@agent-${i}`,
  hint: `What agent ${i} does`,
  ...(i < 2 ? { group: "In this session" } : { group: "Other agents" }),
}));
const few: Option[] = [
  { value: "lead", label: "Lead" },
  { value: "helper", label: "Helper" },
];

const openMenu = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

test("a long menu's filter is a combobox that owns the list and names the row the keys reached", () => {
  render(<Menu label="Agent" value="" shows="Pick" options={many} onChange={() => {}} />);
  openMenu("Agent");
  const filter = screen.getByRole("combobox", { name: "Filter agent" });
  const list = screen.getByRole("listbox", { name: "Agent" });
  assert.equal(document.activeElement, filter);
  assert.equal(filter.getAttribute("aria-controls"), list.id);
  assert.equal(filter.getAttribute("aria-expanded"), "true");
  assert.equal(filter.getAttribute("aria-autocomplete"), "list");
  const first = within(list).getAllByRole("option")[0];
  assert.equal(filter.getAttribute("aria-activedescendant"), first?.id);
  // The list is not focused, so it does not claim the active row.
  assert.equal(list.hasAttribute("aria-activedescendant"), false);
  fireEvent.keyDown(filter, { key: "ArrowDown" });
  const second = within(list).getAllByRole("option")[1];
  assert.equal(filter.getAttribute("aria-activedescendant"), second?.id);
  // The filter matches an option's own words, such as its handle.
  fireEvent.change(filter, { target: { value: "@agent-4" } });
  assert.deepEqual(
    within(list)
      .getAllByRole("option")
      .map((o) => o.textContent),
    ["Agent 4What agent 4 does"],
  );
});

test("a menu's groups are labelled for assistive technology, and a menu without groups has none", () => {
  render(<Menu label="Agent" value="" shows="Pick" options={many} onChange={() => {}} />);
  openMenu("Agent");
  const groups = within(screen.getByRole("listbox")).getAllByRole("group");
  assert.deepEqual(
    groups.map(
      (g) => document.getElementById(g.getAttribute("aria-labelledby") ?? "")?.textContent,
    ),
    ["In this session", "Other agents"],
  );
  assert.deepEqual(
    groups.map((g) => within(g).getAllByRole("option").length),
    [2, 8],
  );
  cleanup();
  render(<Menu label="Agent" value="lead" options={few} onChange={() => {}} />);
  openMenu("Agent: Lead");
  assert.equal(within(screen.getByRole("listbox")).queryAllByRole("group").length, 0);
});

test("the row the keys reached is ringed, and the pointer only tints it", () => {
  render(<Menu label="Agent" value="lead" options={few} onChange={() => {}} />);
  fireEvent.keyDown(screen.getByRole("button", { name: "Agent: Lead" }), { key: "ArrowDown" });
  const [lead, helper] = within(screen.getByRole("listbox")).getAllByRole("option");
  assert.equal(lead?.getAttribute("data-via"), "keys", "opened from the keyboard");
  fireEvent.keyDown(screen.getByRole("listbox"), { key: "ArrowDown" });
  assert.equal(helper?.getAttribute("data-via"), "keys");
  assert.ok(helper?.className.includes("data-[via=keys]:outline-aui-accent"));
  fireEvent.mouseMove(lead as HTMLElement);
  assert.equal(lead?.getAttribute("data-active"), "true");
  assert.equal(lead?.hasAttribute("data-via"), false);
  assert.equal(helper?.hasAttribute("data-via"), false);
});

test("Escape in a filled filter clears it without closing a sheet; on an empty one it closes the menu only", () => {
  render(<Menu label="Agent" value="" shows="Pick" options={many} onChange={() => {}} />);
  openMenu("Agent");
  const filter = screen.getByRole("combobox");
  fireEvent.change(filter, { target: { value: "4" } });
  assert.equal(
    fireEvent.keyDown(filter, { key: "Escape" }),
    false,
    "the sheet is not asked to close",
  );
  assert.equal((filter as HTMLInputElement).value, "");
  assert.ok(screen.getByRole("listbox"));
  assert.equal(fireEvent.keyDown(filter, { key: "Escape" }), false);
  assert.equal(
    screen.getByRole("button", { name: "Agent" }).getAttribute("aria-expanded"),
    "false",
  );
});

test("a long menu's list, once clicked into, names the row the keys reach; the filter names it once it has focus again", () => {
  render(<Menu label="Agent" value="" shows="Pick" options={many} onChange={() => {}} />);
  openMenu("Agent");
  const filter = screen.getByRole("combobox");
  const list = screen.getByRole("listbox");
  assert.equal(list.hasAttribute("aria-activedescendant"), false);
  // A click on a heading, the padding or the scrollbar moves focus to the list.
  act(() => list.focus());
  assert.equal(document.activeElement, list);
  fireEvent.keyDown(list, { key: "ArrowDown" });
  const second = within(list).getAllByRole("option")[1];
  assert.equal(list.getAttribute("aria-activedescendant"), second?.id);
  assert.equal(second?.getAttribute("data-via"), "keys");
  act(() => filter.focus());
  assert.equal(list.hasAttribute("aria-activedescendant"), false);
  assert.equal(filter.getAttribute("aria-activedescendant"), second?.id);
});
