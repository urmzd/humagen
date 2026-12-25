import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { App } from "./App.tsx";
import { servedBranding } from "./branding.ts";
import { stubFetch } from "./dom.ts";
import { dropInvite, heldInvite, takeInviteLink } from "./inviteLink.ts";
import { Join } from "./Join.tsx";

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  dropInvite();
  net?.restore();
  net = undefined;
  window.history.replaceState(null, "", "/");
});

const words = defaultCopy.join;
const token = "one.secret";
const invite = (proof: "sign_in" | "code" | "none") => ({
  role: "operator",
  address: "b***@acme.com",
  proof,
  expires_at: "2027-01-02T09:00:00Z",
});
const refusal = (status: number, code: string, detail = "No.") =>
  new Response(JSON.stringify({ detail, status, code }), { status });
const nobody = {
  principal: { subject: "person:BO", tenant: "acme", kind: "user", name: "Bo" },
  permissions: null,
};

function arrive(
  routes: { read?: () => unknown; code?: () => unknown; join?: () => unknown },
  held: string | null = token,
) {
  let joined = 0;
  net = stubFetch({
    "POST /api/v1/me/invite": routes.read ?? (() => invite("sign_in")),
    "POST /api/v1/me/invite/code": routes.code ?? (() => undefined),
    "POST /api/v1/me/invite/join": routes.join ?? (() => undefined),
  });
  render(
    <Join
      branding={servedBranding("Acme")}
      token={held}
      onSignOut={() => {}}
      onJoined={() => {
        joined++;
      }}
    />,
  );
  return () => joined;
}
const press = async (name: string) => fireEvent.click(await screen.findByRole("button", { name }));
const posted = (path: string) =>
  net?.seen.filter((r) => r.path === `/api/v1/me/invite${path}`) ?? [];

test("a link's token leaves the address at once and waits in this tab", () => {
  window.history.replaceState(null, "", `/join#${token}`);
  takeInviteLink();
  assert.equal(window.location.href.includes("secret"), false);
  assert.equal(window.location.pathname, "/join");
  assert.equal(heldInvite(), token);
  // Back from sign-in, the address has none and the tab still does.
  takeInviteLink();
  assert.equal(heldInvite(), token);
  dropInvite();
  assert.equal(heldInvite(), null);
});

test("Join: the workspace and the role are shown, and nothing happens before Join", async () => {
  const joined = arrive({});
  assert.ok(await screen.findByText(words.offer("Acme", "Operator")));
  assert.equal(posted("/join").length, 0);
  assert.equal(joined(), 0);
  assert.ok(!net?.seen.some((r) => r.path.includes("secret")), "the token is in no address");
  await press(words.action);
  await waitFor(() => assert.equal(joined(), 1));
  assert.deepEqual(
    posted("/join").map((r) => r.body),
    [{ token }],
  );
  assert.equal(posted("/code").length, 0);
});

test("Join: a sign-in without the address is asked for the code sent there", async () => {
  let answer: () => unknown = () => refusal(403, "sign_in_code_wrong", "That is not the code.");
  const joined = arrive({ read: () => invite("code"), join: () => answer() });
  await screen.findByText(words.offer("Acme", "Operator"));
  assert.equal(posted("/code").length, 0, "no code is sent before Join");
  await press(words.action);
  assert.ok(await screen.findByText(words.sent("b***@acme.com")));
  const field = screen.getByLabelText(words.code);
  fireEvent.change(field, { target: { value: "1234 5678" } });
  await press(words.action);
  assert.equal((await screen.findByRole("alert")).textContent, "That is not the code.");
  assert.equal(joined(), 0);
  await press(words.again);
  await waitFor(() => assert.equal((field as HTMLInputElement).value, ""));
  assert.equal(posted("/code").length, 2);
  assert.equal(screen.queryByRole("alert"), null);
  answer = () => undefined;
  fireEvent.change(field, { target: { value: "87654321" } });
  await press(words.action);
  await waitFor(() => assert.equal(joined(), 1));
  assert.deepEqual(posted("/join").at(-1)?.body, { token, code: "87654321" });
});

test("Join: someone who cannot prove the address waits for an admin", async () => {
  arrive({ read: () => invite("none") });
  await press(words.action);
  assert.ok(await screen.findByText(words.waiting));
  assert.equal(posted("/join").length, 0);
  assert.equal(screen.queryByRole("button", { name: words.action }), null);
  cleanup();
  net?.restore();
  // A code that could not be sent, and a role that was taken away, end there too.
  arrive({ read: () => invite("code"), code: () => refusal(503, "invite_code_unsent") });
  await press(words.action);
  assert.ok(await screen.findByText(words.waiting));
  cleanup();
  net?.restore();
  arrive({ read: () => refusal(403, "invite_refused") });
  assert.ok(await screen.findByText(words.waiting));
});

test("Join: an invite that is over says so, and one for someone with a role opens the workspace", async () => {
  window.history.replaceState(null, "", `/join#${token}`);
  takeInviteLink();
  arrive({ read: () => refusal(404, "invite_over") });
  assert.ok(await screen.findByText(words.over));
  assert.equal(screen.queryByRole("button", { name: words.action }), null);
  await waitFor(() => assert.equal(heldInvite(), null, "it is not asked about again"));
  cleanup();
  net?.restore();
  arrive({ read: () => refusal(409, "invite_role_held") });
  assert.ok(await screen.findByText(words.held));
  assert.equal(screen.getByRole("link", { name: words.open }).getAttribute("href"), "/");
  cleanup();
  net?.restore();
  arrive({ join: () => refusal(404, "invite_over") });
  await press(words.action);
  assert.ok(await screen.findByText(words.over));
});

test("Join: too many codes is said, and a read that fails is tried again", async () => {
  arrive({
    read: () => invite("code"),
    code: () => refusal(429, "sign_in_code_limit", "Too many codes were asked for."),
  });
  await press(words.action);
  assert.equal((await screen.findByRole("alert")).textContent, "Too many codes were asked for.");
  assert.ok(screen.getByRole("button", { name: words.action }));
  cleanup();
  net?.restore();
  let reads = 0;
  arrive({ read: () => (reads++ ? invite("sign_in") : refusal(500, "internal_error")) });
  assert.ok(await screen.findByText(words.failed));
  await press(defaultCopy.splash.tryAgain);
  assert.ok(await screen.findByText(words.offer("Acme", "Operator")));
});

test("the console opens an invite in place of the page, for someone with no role and at its own address", async () => {
  // Humagen's own name: the console writes a brand's into the copy every test here shares.
  const routes = (me: unknown) => ({
    "GET /api/v1/me": () => me,
    "GET /api/v1/branding": () => servedBranding("Humagen"),
    "POST /api/v1/me/invite": () => invite("sign_in"),
  });
  window.history.replaceState(null, "", `/join#${token}`);
  takeInviteLink();
  // A sign-in that failed first came back to the console's root.
  window.history.replaceState(null, "", "/");
  net = stubFetch(routes(nobody));
  render(<App />);
  assert.ok(await screen.findByText(words.offer("Humagen", "Operator")));
  cleanup();
  net.restore();
  dropInvite();

  // The link without its token, as after a proxy's own sign-in page.
  window.history.replaceState(null, "", "/join");
  net = stubFetch(routes({ ...nobody, permissions: ["people:read"] }));
  render(<App />);
  assert.ok(await screen.findByText(words.lost));
  assert.ok(screen.getByRole("link", { name: words.open }));
});

test("signed out, an invite's link asks for sign-in and comes back to it", async () => {
  window.history.replaceState(null, "", `/join#${token}`);
  takeInviteLink();
  net = stubFetch({ "GET /api/v1/me": () => new Response("{}", { status: 401 }) });
  render(<App />);
  const signIn = await screen.findByRole("link", { name: defaultCopy.splash.signIn });
  assert.equal(signIn.getAttribute("href"), "/auth/login?return_to=%2Fjoin");
  assert.equal(heldInvite(), token);
});
