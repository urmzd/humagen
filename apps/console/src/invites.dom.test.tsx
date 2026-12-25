import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import type { WaitingPerson } from "./api.ts";
import { DirectoryPage } from "./Directory.tsx";
import { stubFetch } from "./dom.ts";
import type { Invite } from "./invitesApi.ts";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!net) return;
  cleanup();
  net.restore();
  net = undefined;
});

const words = defaultCopy.directory.invite;
const toGive = ["viewer", "operator", "manager", "admin"];
const inDays = (n: number) => new Date(Date.now() + n * 86_400_000 + 60_000).toISOString();
const open = (id: string, address: string, role = "viewer"): Invite => ({
  id,
  address,
  role,
  invited_at: inDays(-1),
  expires_at: inDays(6),
});
const bo = open("one", "bo@acme.com", "operator");
const cy = open("two", "cy@acme.com");
const link = "https://humagen.test/join#one.secret";
const refusal = (status: number, detail: string, code = "invite_open") =>
  new Response(JSON.stringify({ detail, status, code }), { status });

function people(
  opts: {
    offers?: string[];
    invites?: Invite[];
    emails?: boolean;
    view?: "waiting";
    waiting?: WaitingPerson[];
    blocked?: string;
    list?: () => unknown;
    make?: () => unknown;
    resend?: () => unknown;
    cancel?: () => unknown;
  } = {},
) {
  const offers = "offers" in opts ? opts.offers : toGive;
  const emails = opts.emails ?? true;
  net = stubFetch({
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
        : { people: [], next: null, roles_to_give: offers },
    "GET /api/v1/invites": opts.list ?? (() => ({ invites: opts.invites ?? [], emails })),
    "POST /api/v1/invites": opts.make ?? (() => ({ invite: bo, emailed: true })),
    "POST /api/v1/invites/check": () =>
      opts.blocked ? { blocked: true, domain: opts.blocked } : { blocked: false },
    "POST /api/v1/invites/one/resend": opts.resend ?? (() => ({ invite: bo, emailed: true })),
    "DELETE /api/v1/invites/one": opts.cancel ?? (() => undefined),
  });
  render(<DirectoryPage can={() => true} view={opts.view} onView={() => {}} />);
}

const sent = (path: string) => net?.seen.filter((r) => r.path === path && r.method !== "GET") ?? [];

/** Opens the form. A page's actions are drawn for a phone and for a desktop, one of them hidden. */
async function start() {
  fireEvent.click((await screen.findAllByRole("button", { name: words.action }))[0] as HTMLElement);
}
async function form() {
  await start();
  const drawer = await screen.findByRole("dialog", { name: words.title });
  const address = within(drawer).getByLabelText(words.address);
  return {
    drawer,
    type: (value: string) => fireEvent.change(address, { target: { value } }),
    role: (value: string) =>
      fireEvent.change(within(drawer).getByLabelText(words.role), { target: { value } }),
    submit: () => {
      const f = drawer.querySelector("form");
      assert.ok(f);
      fireEvent.submit(f);
    },
  };
}

test("Invite: an address and a role are sent, and the list has the invite", async () => {
  people({ view: "waiting", make: () => ({ invite: bo, emailed: true }) });
  const f = await form();
  assert.deepEqual(
    within(f.drawer)
      .getAllByRole("option")
      .map((o) => o.textContent),
    ["Viewer", "Operator", "Manager", "Admin"],
  );
  const send = within(f.drawer).getByRole("button", { name: words.send }) as HTMLButtonElement;
  assert.equal(send.disabled, true, "nothing is sent without an address");
  f.type(" bo@acme.com ");
  f.role("operator");
  f.submit();
  assert.ok(await screen.findByText(words.sent("bo@acme.com")));
  assert.deepEqual(
    sent("/api/v1/invites").map((r) => r.body),
    [{ address: "bo@acme.com", role: "operator" }],
  );
  assert.ok(screen.getByText("bo@acme.com"));
  assert.ok(screen.getByText(words.expires("in 6 days")));
  assert.equal(screen.queryByDisplayValue(link), null, "an emailed link is not shown");
});

test("Invite: a server that sends no email gives the link to copy, and says so first", async () => {
  people({ emails: false, make: () => ({ invite: bo, emailed: false, link }) });
  const f = await form();
  assert.ok(await within(f.drawer).findByRole("button", { name: words.create }));
  f.type("bo@acme.com");
  f.submit();
  assert.ok(await screen.findByDisplayValue(link));
  assert.ok(screen.getByText(words.linkFor("bo@acme.com")));
  let copied = "";
  const real = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText: async (text: string) => void (copied = text) },
  });
  try {
    fireEvent.click(screen.getByRole("button", { name: words.copy }));
    assert.ok(await screen.findByText(words.copied));
    assert.equal(copied, link);
  } finally {
    if (real) Object.defineProperty(navigator, "clipboard", real);
    else delete (navigator as { clipboard?: unknown }).clipboard;
  }
  // The form is empty again the next time.
  fireEvent.click(screen.getByRole("button", { name: words.done }));
  await start();
  await screen.findByRole("dialog", { name: words.title });
  assert.equal(screen.queryByDisplayValue(link), null);
});

test("Invite: an address the sign-in settings keep out is warned of, and may still be sent", async () => {
  people({ blocked: "acme.com" });
  const f = await form();
  f.type("bo@exam");
  await new Promise((done) => setTimeout(done, 350));
  assert.deepEqual(sent("/api/v1/invites/check"), [], "half an address is not asked about");
  f.type("bo@example.com");
  assert.ok(await screen.findByText(words.blocked("acme.com")));
  assert.deepEqual(
    sent("/api/v1/invites/check").map((r) => r.body),
    [{ address: "bo@example.com" }],
  );
  const send = within(f.drawer).getByRole("button", { name: words.send }) as HTMLButtonElement;
  assert.equal(send.disabled, false);
});

test("Invite: a refusal is said in the form, which stays as it was", async () => {
  const detail = "That address has an open invite. Send it again or cancel it.";
  people({ make: () => refusal(409, detail) });
  const f = await form();
  f.type("bo@acme.com");
  f.submit();
  assert.equal((await screen.findByRole("alert")).textContent, detail);
  assert.ok(within(f.drawer).getByDisplayValue("bo@acme.com"));
});

test("Invite: only an admin of a server that keeps given roles is offered it", async () => {
  people({ offers: undefined, view: "waiting" });
  await screen.findByText(defaultCopy.directory.waiting.empty);
  assert.equal(screen.queryByRole("button", { name: words.action }), null);
  assert.equal(net?.seen.filter((r) => r.path.includes("invites")).length, 0);
});

async function row(address: string) {
  const el = (await screen.findByText(address)).closest("li");
  assert.ok(el);
  return el;
}
async function choose(address: string, action: string) {
  fireEvent.click(within(await row(address)).getByRole("button", { name: /More/ }));
  fireEvent.click(await screen.findByRole("menuitem", { name: action }));
}

test("Open invites: one is sent again, or cancelled once confirmed", async () => {
  people({ view: "waiting", invites: [bo, cy] });
  assert.match((await row("bo@acme.com")).textContent ?? "", /Operator/);
  await choose("bo@acme.com", words.resend);
  assert.ok(await screen.findByText(words.sent("bo@acme.com")));
  assert.equal(sent("/api/v1/invites/one/resend").length, 1);

  await choose("bo@acme.com", words.withdraw);
  assert.ok(screen.getByText(words.ask));
  assert.deepEqual(sent("/api/v1/invites/one"), [], "nothing is cancelled before it is confirmed");
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.confirm.keep }));
  assert.equal(screen.queryByText(words.ask), null);
  await choose("bo@acme.com", words.withdraw);
  fireEvent.click(screen.getByRole("button", { name: words.withdraw }));
  assert.ok(await screen.findByText(words.cancelled("bo@acme.com")));
  assert.equal(screen.queryByText("bo@acme.com"), null);
  assert.ok(screen.getByText("cy@acme.com"));
  assert.equal(sent("/api/v1/invites/one").length, 1);
});

test("Open invites: without email a new link is made to copy", async () => {
  people({
    view: "waiting",
    emails: false,
    invites: [bo],
    resend: () => ({ invite: bo, emailed: false, link }),
  });
  await choose("bo@acme.com", words.renew);
  assert.ok(await screen.findByDisplayValue(link));
});

test("Open invites: a change that fails is said on its row, and a list that cannot be read is said", async () => {
  people({
    view: "waiting",
    invites: [bo],
    cancel: () => refusal(404, "This invite no longer works.", "invite_over"),
  });
  await choose("bo@acme.com", words.withdraw);
  fireEvent.click(screen.getByRole("button", { name: words.withdraw }));
  await waitFor(async () =>
    assert.match((await row("bo@acme.com")).textContent ?? "", /This invite no longer works/),
  );
  cleanup();
  net?.restore();
  people({ view: "waiting", list: () => refusal(500, "no", "internal_error") });
  assert.equal((await screen.findByRole("alert")).textContent, words.unread);
});
