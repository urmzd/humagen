import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { OwnSignIn } from "./api.ts";
import { stubFetch } from "./dom.ts";
import { SignInMethods } from "./SignInMethods.tsx";
import { takeSignInAdded } from "./signInProblem.ts";

const words = defaultCopy.signInMethods;
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  if (!net) return;
  cleanup();
  net.restore();
  net = undefined;
  window.history.replaceState(null, "", "/");
});

const okta: OwnSignIn = { id: "sso", name: "Okta", main: true, current: true, added: true };
const github: OwnSignIn = {
  id: "github",
  name: "GitHub",
  main: false,
  current: false,
  added: false,
};
const button = (name: string) => screen.getByRole("button", { name }) as HTMLButtonElement;

test("a server with one way to sign in shows no sign-in methods", async () => {
  net = stubFetch({ "GET /api/v1/me/sign-ins": () => ({ sign_ins: [] }) });
  const { container } = render(<SignInMethods />);
  await waitFor(() => assert.equal(net?.seen.length, 1));
  assert.equal(container.innerHTML, "");
});

test("adding one leaves for the address the server gives", async () => {
  const left: string[] = [];
  net = stubFetch({
    "GET /api/v1/me/sign-ins": () => ({ sign_ins: [okta, github] }),
    "POST /api/v1/me/sign-ins/github": () => ({ url: "https://login.example.com/authorize" }),
  });
  render(<SignInMethods leave={(url) => left.push(url)} />);
  await screen.findByText("Okta");
  assert.equal(
    screen.queryByRole("button", { name: words.removeNamed("Okta") }),
    null,
    "the server's own is not removed",
  );
  fireEvent.click(button(words.addNamed("GitHub")));
  await waitFor(() => assert.deepEqual(left, ["https://login.example.com/authorize"]));
});

test("one that was added shows its account, and goes when it is removed", async () => {
  let added = true;
  net = stubFetch({
    "GET /api/v1/me/sign-ins": () => ({
      sign_ins: [okta, added ? { ...github, added, account: "octocat" } : github],
    }),
    "DELETE /api/v1/me/sign-ins/github": () => {
      added = false;
    },
  });
  render(<SignInMethods />);
  await screen.findByText("octocat");
  fireEvent.click(button(words.removeNamed("GitHub")));
  await screen.findByRole("button", { name: words.addNamed("GitHub") });
  assert.equal(screen.queryByText("octocat"), null);
});

test("signed in with another way, a person is told what adding needs", async () => {
  net = stubFetch({
    "GET /api/v1/me/sign-ins": () => ({
      sign_ins: [
        { ...okta, current: false },
        { ...github, added: true, current: true, account: "octocat" },
        { ...github, id: "slack", name: "Slack" },
      ],
    }),
  });
  render(<SignInMethods />);
  await screen.findByText(words.needsMain("Okta"));
  assert.ok(button(words.addNamed("Slack")).disabled);
  assert.equal(screen.queryByRole("button", { name: words.removeNamed("GitHub") }), null);
});

test("why one was not added is said once, and leaves the address", async () => {
  window.history.replaceState(null, "", "/settings/profile?sign_in=taken");
  takeSignInAdded(window);
  assert.equal(window.location.search, "");
  net = stubFetch({ "GET /api/v1/me/sign-ins": () => ({ sign_ins: [okta, github] }) });
  const first = render(<SignInMethods />);
  await screen.findByText(words.problems.taken);
  first.unmount();
  render(<SignInMethods />);
  await screen.findByText("Okta");
  assert.equal(screen.queryByText(words.problems.taken), null);
  window.history.replaceState(null, "", "/settings/profile?sign_in=added");
  takeSignInAdded(window);
  assert.equal(window.location.search, "");
});
