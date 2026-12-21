import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import type { Branding } from "./api.ts";
import { BrandingSettings } from "./BrandingSettings.tsx";
import { servedBranding } from "./branding.ts";
import { stubFetch } from "./dom.ts";
import { settingsGroups } from "./navigationLists.ts";

// Settings › Branding: the workspace's name, accent and logos, for its owners.

let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});

const none = { name: "", accent_light: "", accent_dark: "", logos: [] };
const plain = (patch: Partial<Branding> = {}): Branding => ({
  ...servedBranding("Acme"),
  chosen: none,
  ...patch,
});

function Page({ first }: { first: Branding }) {
  const [branding, setBranding] = useState(first);
  return <BrandingSettings branding={branding} onBranding={setBranding} />;
}

const save = () => screen.getByRole("button", { name: "Save Changes" }) as HTMLButtonElement;

test("a name and accent are saved together, and shown at once", async () => {
  net = stubFetch({
    "PUT /api/v1/branding": (body) =>
      plain({ wordmark: "Acme Labs", chosen: { ...none, ...(body as object) } }),
  });
  render(<Page first={plain()} />);
  assert.ok(save().disabled, "nothing to save yet");
  fireEvent.change(screen.getByLabelText("Name"), { target: { value: " Acme Labs " } });
  fireEvent.change(screen.getByLabelText("Accent, light theme"), { target: { value: "#1a5fb4" } });
  fireEvent.click(save());
  await waitFor(() =>
    assert.match(
      screen.getByRole("img", { name: "How the workspace is shown" }).textContent ?? "",
      /Acme Labs/,
    ),
  );
  assert.deepEqual(net.seen.find((r) => r.method === "PUT")?.body, {
    name: "Acme Labs",
    accent_light: "#1a5fb4",
    accent_dark: "",
  });
  await waitFor(() => assert.ok(save().disabled, "saved"));
});

test("a refused accent says why and keeps what was typed", async () => {
  net = stubFetch({
    "PUT /api/v1/branding": () =>
      new Response(JSON.stringify({ error: "the accent is too faint" }), { status: 400 }),
  });
  render(<Page first={plain()} />);
  fireEvent.change(screen.getByLabelText("Accent, dark theme"), { target: { value: "#111111" } });
  fireEvent.click(save());
  await waitFor(() => assert.ok(screen.getByText("the accent is too faint")));
  assert.equal((screen.getByLabelText("Accent, dark theme") as HTMLInputElement).value, "#111111");
});

test("a dark variant waits for its logo, and Remove is only for an uploaded one", async () => {
  net = stubFetch({
    "PUT /api/v1/branding/logos/logo": () =>
      plain({ logo: "/api/v1/branding/logo?v=1", chosen: { ...none, logos: ["logo"] } }),
    "DELETE /api/v1/branding/logos/logo": () => plain(),
  });
  render(<Page first={plain({ logo: "/file.svg" })} />);
  const dark = () => screen.queryByRole("button", { name: "Upload: Product logo, dark" });
  const remove = () => screen.queryByRole("button", { name: "Remove: Product logo" });
  assert.equal(dark(), null);
  assert.equal(remove(), null, "the files' logo is not theirs to remove here");
  fireEvent.change(screen.getByLabelText("Choose a file: Product logo"), {
    target: { files: [new File(["x"], "mark.png", { type: "image/png" })] },
  });
  await waitFor(() => assert.ok(dark()));
  fireEvent.click(remove() as HTMLElement);
  await waitFor(() => assert.equal(remove(), null));
  assert.equal(dark(), null);
});

test("only an owner is shown Branding", () => {
  const listed = (permissions: string[]) =>
    settingsGroups((p) => permissions.includes(p), ["admin"])
      .flatMap((g) => g.items)
      .some((i) => i.id === "branding");
  assert.equal(listed(["agents:write"]), false);
  assert.equal(listed(["agents:write", "projects:govern"]), true);
});
