import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { Me, Person, WaitingPerson } from "./api.ts";
import { DirectoryPage } from "./Directory.tsx";
import { stubFetch } from "./dom.ts";
import { mayGive } from "./PersonRole.tsx";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!net) return;
  cleanup();
  net.restore();
  net = undefined;
});

const give = defaultCopy.directory.give;
const at = "2026-12-24T09:00:00Z";
const toGive = ["viewer", "operator", "manager", "admin"];
const waiter = (id: string, name: string): WaitingPerson => ({
  subject: `person:${id}`,
  name,
  first_seen: at,
  seen_at: at,
});
const fox = waiter("FOX", "Fox Mulder");
const walt = waiter("WALT", "Walter Skinner");
const person = (id: string, name: string, more: Partial<Person> = {}): Person => ({
  subject: `person:${id}`,
  name,
  handle: id.toLowerCase(),
  roles: [],
  picture: null,
  ...more,
});
const ada = person("ADA", "Ada Vale", { roles: ["admin"], policy_roles: ["admin"] });
const bo = person("BO", "Bo Reyes", { roles: ["operator"], given_role: "operator" });
const cy = person("CY", "Cy Lund", { roles: ["viewer"], policy_roles: ["viewer"] });
const me: Me = {
  principal: { subject: "person:BO", tenant: "acme", kind: "user", name: "Bo Reyes" },
  permissions: ["people:read", "people:write"],
  handle: "bo",
};

/** What the server answers a change with: nothing, or why not. */
type Answer = () => unknown;

function open(
  opts: {
    waiting?: WaitingPerson[];
    people?: Person[];
    view?: "waiting";
    offers?: string[];
    me?: Me;
    answer?: Answer;
  } = {},
) {
  const answer = opts.answer ?? (() => undefined);
  const each = Object.fromEntries(
    ["FOX", "WALT", "ADA", "BO", "CY"].flatMap((id) =>
      ["PUT", "DELETE"].map((m) => [`${m} /api/v1/role-grants/person%3A${id}`, answer]),
    ),
  );
  const offers = "offers" in opts ? opts.offers : toGive;
  net = stubFetch({
    "GET /api/v1/invites": () => ({ invites: [], emails: true }),
    "GET /api/v1/people": (_: unknown, q: URLSearchParams) =>
      q.get("view") === "waiting"
        ? {
            people: [],
            next: null,
            total: opts.waiting?.length ?? 0,
            waiting: opts.waiting ?? [],
            grants: [],
            roles_to_give: offers,
          }
        : { people: opts.people ?? [ada, bo, cy], next: null, roles_to_give: offers },
    ...each,
  });
  render(<DirectoryPage can={() => true} view={opts.view} onView={() => {}} me={opts.me} />);
}

const sent = () =>
  net?.seen
    .filter((r) => r.method === "PUT" || r.method === "DELETE")
    .map((r) => [r.method, decodeURIComponent(r.path), r.body]);

const row = (handle: string) => {
  const el = document.querySelector(`[data-person="${handle}"]`);
  assert.ok(el, `${handle} has a row`);
  return el as HTMLElement;
};

/** Opens a person's picker and returns what it offers. */
function choices(name: RegExp): HTMLElement[] {
  fireEvent.click(screen.getByRole("button", { name }));
  return screen.getAllByRole("option");
}
const pick = (name: RegExp, role: string) => {
  const option = choices(name).find((o) => o.textContent === role);
  assert.ok(option, `${role} is offered`);
  fireEvent.click(option);
};

test("Waiting: an admin gives someone a role, and they leave the list with a way back", async () => {
  open({ view: "waiting", waiting: [fox, walt] });
  await screen.findByText("Fox Mulder");
  assert.deepEqual(
    choices(/Role for Fox Mulder/).map((o) => o.textContent),
    ["Viewer", "Operator", "Manager", "Admin"],
  );
  assert.deepEqual(sent(), [], "opening the picker gives nothing");
  fireEvent.click(screen.getAllByRole("option")[1] as HTMLElement);
  assert.ok(await screen.findByText(give.done("Fox Mulder", "Operator")));
  assert.equal(screen.queryByText("Fox Mulder"), null);
  assert.ok(screen.getByText("Walter Skinner"));
  assert.match(screen.getByRole("tab", { name: /^Waiting/ }).textContent ?? "", /1/);
  assert.deepEqual(sent(), [["PUT", "/api/v1/role-grants/person:FOX", { role: "operator" }]]);

  fireEvent.click(screen.getByRole("button", { name: defaultCopy.selection.undo }));
  await screen.findByText("Fox Mulder");
  assert.equal(sent()?.at(-1)?.[0], "DELETE");
  assert.match(screen.getByRole("tab", { name: /^Waiting/ }).textContent ?? "", /2/);
  assert.equal(screen.queryByText(give.done("Fox Mulder", "Operator")), null);
});

test("Waiting: the last one let in leaves the empty list and what was done", async () => {
  open({ view: "waiting", waiting: [fox] });
  await screen.findByText("Fox Mulder");
  pick(/Role for Fox Mulder/, "Viewer");
  assert.ok(await screen.findByText(defaultCopy.directory.waiting.empty));
  assert.ok(screen.getByText(give.done("Fox Mulder", "Viewer")));
});

test("Waiting: a refusal is said on the person's row, who stays", async () => {
  const detail = "That change would allow more than your own role does.";
  open({
    view: "waiting",
    waiting: [fox, walt],
    answer: () => new Response(JSON.stringify({ detail, status: 403 }), { status: 403 }),
  });
  await screen.findByText("Fox Mulder");
  pick(/Role for Fox Mulder/, "Admin");
  const alert = await screen.findByRole("alert");
  assert.equal(alert.textContent, detail);
  assert.ok(alert.closest("li")?.textContent?.includes("Fox Mulder"));
  assert.equal(screen.queryByText(give.done("Fox Mulder", "Admin")), null);
});

test("Waiting: only an admin's list offers roles, and only for someone sign-in gave an ID", async () => {
  open({ view: "waiting", waiting: [fox], offers: undefined });
  await screen.findByText("Fox Mulder");
  assert.equal(screen.queryByRole("button", { name: /Role for/ }), null);
  assert.equal(mayGive(toGive, "person:FOX"), true);
  assert.equal(mayGive(toGive, "tailscale:fox"), false);
  assert.equal(mayGive(toGive, undefined), false);
  assert.equal(mayGive([], "person:FOX"), false);
  assert.equal(mayGive(["viewer"], "person:FOX", "admin"), false, "a role above the reader's own");
});

test("People: a given role is changed and taken away in place, and Undo puts it back", async () => {
  open();
  await screen.findByText("Bo Reyes");
  pick(/Role for Bo Reyes: Operator/, "Viewer");
  assert.ok(await screen.findByText(give.done("Bo Reyes", "Viewer")));
  assert.ok(within(row("bo")).getByRole("button", { name: "Role for Bo Reyes: Viewer" }));
  pick(/Role for Bo Reyes: Viewer/, give.remove);
  assert.ok(await screen.findByText(give.done("Bo Reyes")));
  assert.ok(within(row("bo")).getByText(give.none));
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.selection.undo }));
  await waitFor(() =>
    assert.ok(within(row("bo")).getByRole("button", { name: "Role for Bo Reyes: Viewer" })),
  );
  assert.deepEqual(sent(), [
    ["PUT", "/api/v1/role-grants/person:BO", { role: "viewer" }],
    ["DELETE", "/api/v1/role-grants/person:BO", undefined],
    ["PUT", "/api/v1/role-grants/person:BO", { role: "viewer" }],
  ]);
  // Whoever lost their role waits again, so the tab's count is read again.
  await waitFor(() =>
    assert.equal(net?.seen.filter((r) => r.path.includes("view=waiting")).length, 4),
  );
});

test("People: a role the server sets is shown and never offered to be changed", async () => {
  open();
  await screen.findByText("Ada Vale");
  assert.ok(within(row("ada")).getByText("Admin"));
  assert.ok(within(row("ada")).getByText(give.fixed));
  assert.equal(within(row("ada")).queryByRole("button"), null);
  // Someone the server makes a viewer can still be given more beside it.
  assert.ok(within(row("cy")).getByText("Viewer"));
  assert.ok(within(row("cy")).getByText(give.fixed));
  pick(/Role for Cy Lund/, "Manager");
  await screen.findByText(give.done("Cy Lund", "Manager"));
  assert.match(row("cy").textContent ?? "", new RegExp(`Viewer, ${give.fixed}`));
  assert.equal(screen.queryByText(defaultCopy.directory.rolesSet), null);
});

test("People: an admin's own role changes only once confirmed, and offers no Undo", async () => {
  const own = person("BO", "Bo Reyes", { roles: ["admin"], given_role: "admin" });
  open({ people: [own, cy], me });
  await screen.findByText("Bo Reyes");
  pick(/Role for Bo Reyes: Admin/, "Viewer");
  assert.ok(screen.getByText(give.own));
  assert.deepEqual(sent(), []);
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.confirm.keep }));
  assert.equal(screen.queryByText(give.own), null);
  assert.deepEqual(sent(), []);
  pick(/Role for Bo Reyes: Admin/, "Viewer");
  fireEvent.click(screen.getByRole("button", { name: give.ownAction }));
  await screen.findByText(give.done("Bo Reyes", "Viewer"));
  assert.equal(screen.queryByRole("button", { name: defaultCopy.selection.undo }), null);
});

test("People: the last admin's refusal is said on their row, and the role stays", async () => {
  const detail = "The workspace needs an admin. Make someone else an admin first.";
  const last = person("CY", "Cy Lund", { roles: ["admin"], given_role: "admin" });
  open({
    people: [last],
    answer: () => new Response(JSON.stringify({ detail, status: 409 }), { status: 409 }),
  });
  await screen.findByText("Cy Lund");
  pick(/Role for Cy Lund: Admin/, give.remove);
  assert.equal((await screen.findByRole("alert")).textContent, detail);
  assert.ok(within(row("cy")).getByRole("button", { name: "Role for Cy Lund: Admin" }));
});
