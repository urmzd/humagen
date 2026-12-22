import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { EnvironmentRecipe } from "./EnvironmentRecipe.tsx";
import { ImageSettings, type ImagesApi, type WorkspaceImage } from "./ImageSettings.tsx";

const words = defaultCopy.images;

afterEach(() => cleanup());

/** A server in memory: an image added checks for two reads, then is ready. */
function server(registries = ["ghcr.io"]) {
  const images: WorkspaceImage[] = [];
  const reads = new Map<string, number>();
  const calls: string[] = [];
  const api: ImagesApi = {
    list: async () => {
      for (const img of images) {
        if (img.status !== "checking" && !img.rechecking) continue;
        const n = (reads.get(img.id) ?? 0) + 1;
        reads.set(img.id, n);
        if (img.rechecking) {
          // A check again that fails: the image stays ready as it was.
          if (n >= 2) {
            img.rechecking = false;
            img.problem = "the sandbox host could not reach ghcr.io";
          }
          continue;
        }
        if (n >= 2) {
          img.status = img.ref.includes("broken") ? "failed" : "ready";
          if (img.status === "failed") img.problem = "docker pull: manifest unknown";
          else img.digest = `${img.ref.split(":")[0]}@sha256:${"ab".repeat(32)}`;
        }
      }
      return { images: images.map((i) => ({ ...i })), registries };
    },
    add: async (input) => {
      calls.push(`add ${input.name} ${input.ref} ${input.credential ?? ""}`);
      const img: WorkspaceImage = {
        id: `img_${images.length}`,
        name: input.name,
        ref: input.ref,
        status: "checking",
        credential: !!input.credential,
        description: input.description,
        repos: input.repos,
        createdBy: "ana",
        createdAt: "2026-11-21T00:00:00Z",
      };
      images.push(img);
      return img;
    },
    change: async (id, change) => {
      calls.push(`change ${id} ${JSON.stringify(change)}`);
      const img = images.find((i) => i.id === id);
      if (!img) throw new Error("not found");
      if (change.name !== undefined) img.name = change.name;
      if (change.description !== undefined) img.description = change.description;
      if (change.repos !== undefined) img.repos = change.repos;
      if (change.check) {
        reads.delete(img.id);
        if (img.status === "ready") img.rechecking = true;
        else img.status = "checking";
      }
      return img;
    },
    remove: async (id) => {
      calls.push(`remove ${id}`);
      images.splice(
        images.findIndex((i) => i.id === id),
        1,
      );
    },
    defaultRef: async () => "python:3.13-alpine",
  };
  return { api, calls };
}

test("an image added is checking, then ready and pinned; it can be removed", async () => {
  const { api, calls } = server();
  render(<ImageSettings canEdit api={api} pollMs={10} />);
  await screen.findByText(words.empty);
  assert.match(screen.getByTestId("image-settings").textContent ?? "", /python:3\.13-alpine/);

  const heading = screen.getByRole("heading", { name: words.title });
  fireEvent.click(within(heading.parentElement!).getByRole("button", { name: words.add }));
  const form = screen.getByRole("form", { name: words.add });
  fireEvent.change(within(form).getByLabelText(words.name), { target: { value: "Agent tools" } });
  fireEvent.change(within(form).getByLabelText(new RegExp(`^${words.ref}`)), {
    target: { value: "ghcr.io/acme/agent:1.4" },
  });
  fireEvent.change(within(form).getByLabelText(new RegExp(`^${words.credential}`)), {
    target: { value: "bot:s3cret" },
  });
  fireEvent.submit(form);
  await waitFor(() => assert.equal(calls[0], "add Agent tools ghcr.io/acme/agent:1.4 bot:s3cret"));

  const row = () => document.querySelector('[data-image="img_0"]') as HTMLElement;
  await waitFor(() => assert.equal(row()?.getAttribute("data-status"), "ready"));
  assert.match(row().textContent ?? "", /Pinned sha256:abababababab/);
  assert.match(row().textContent ?? "", new RegExp(words.status.ready));

  assert.equal(within(row()).queryByRole("checkbox"), null);
  fireEvent.click(within(row()).getByRole("button", { name: words.remove }));
  fireEvent.click(within(row()).getByRole("button", { name: `${words.remove} Agent tools` }));
  await waitFor(() => assert.equal(document.querySelector('[data-image="img_0"]'), null));
  assert.ok(calls.includes("remove img_0"));
});

test("an image that fails its check says why, and can be checked again", async () => {
  const { api, calls } = server();
  await api.add({ name: "Broken", ref: "ghcr.io/acme/broken:1" });
  render(<ImageSettings canEdit api={api} pollMs={10} />);
  await waitFor(() =>
    assert.match(screen.getByTestId("image-problem").textContent ?? "", /manifest unknown/),
  );
  fireEvent.click(screen.getByRole("button", { name: words.checkAgain }));
  await waitFor(() => assert.ok(calls.includes('change img_0 {"check":true}')));
});

test("a ready image checked again stays ready, and says why when that check fails", async () => {
  const { api, calls } = server();
  await api.add({ name: "Agent", ref: "ghcr.io/acme/agent:1" });
  render(<ImageSettings canEdit api={api} pollMs={10} />);
  const row = () => document.querySelector('[data-image="img_0"]') as HTMLElement;
  await waitFor(() => assert.equal(row()?.getAttribute("data-status"), "ready"));
  fireEvent.click(within(row()).getByRole("button", { name: words.checkAgain }));
  await waitFor(() => assert.ok(calls.includes('change img_0 {"check":true}')));
  // While it is checked again it is still ready, and cannot be asked twice.
  await waitFor(() => assert.match(row().textContent ?? "", new RegExp(words.rechecking)));
  assert.equal(row().getAttribute("data-status"), "ready");
  assert.equal(
    (within(row()).getByRole("button", { name: words.checkAgain }) as HTMLButtonElement).disabled,
    true,
  );
  // The check fails: ready, pinned as before, with the reason.
  await waitFor(() =>
    assert.equal(
      screen.getByTestId("image-problem").textContent,
      words.stillRuns("the sandbox host could not reach ghcr.io"),
    ),
  );
  assert.equal(row().getAttribute("data-status"), "ready");
  assert.match(row().textContent ?? "", /Pinned sha256:abababababab/);
  assert.match(row().textContent ?? "", new RegExp(words.status.ready));
});

test("a deployment that takes no images says so; a reader sees images and changes nothing", async () => {
  const off = server([]);
  render(<ImageSettings canEdit api={off.api} />);
  await screen.findByTestId("images-off");
  assert.equal(screen.queryByRole("button", { name: words.add }), null);
  cleanup();
  const on = server();
  await on.api.add({ name: "Agent", ref: "ghcr.io/acme/agent:1" });
  render(<ImageSettings canEdit={false} api={on.api} pollMs={10} />);
  await waitFor(() => assert.ok(document.querySelector('[data-image="img_0"]')));
  assert.equal(screen.queryByRole("button", { name: words.add }), null);
  assert.equal(screen.queryByRole("button", { name: words.remove }), null);
  assert.equal(screen.queryByRole("button", { name: words.editNamed("Agent") }), null);
});

test("editing an environment clears repository defaults without replacing its pinned image", async () => {
  const { api, calls } = server();
  await api.add({
    name: "Agent",
    ref: "ghcr.io/acme/agent:1",
    repos: ["acme/agent"],
    credential: "bot:s3cret",
  });
  render(
    <ImageSettings
      canEdit
      api={{ ...api, availableRepos: async () => ["acme/agent"] }}
      pollMs={10}
    />,
  );
  const row = () => document.querySelector('[data-image="img_0"]') as HTMLElement;
  await waitFor(() => assert.equal(row()?.getAttribute("data-status"), "ready"));
  fireEvent.click(within(row()).getByRole("button", { name: words.editNamed("Agent") }));
  const form = screen.getByRole("form", { name: words.edit });
  fireEvent.change(within(form).getByLabelText(words.name), { target: { value: "Agent tools" } });
  fireEvent.change(within(form).getByLabelText(words.description), {
    target: { value: "For build sessions" },
  });
  fireEvent.click(await within(form).findByRole("checkbox", { name: "acme/agent" }));
  assert.equal(within(form).queryByLabelText(new RegExp(`^${words.credential}`)), null);
  fireEvent.submit(form);
  await within(row()).findByText("For build sessions");
  assert.equal(within(row()).queryByText("acme/agent"), null);
  assert.match(row().textContent ?? "", /Pinned sha256:abababababab/);
  assert.ok(
    calls.includes(
      'change img_0 {"name":"Agent tools","description":"For build sessions","repos":[]}',
    ),
  );
});

test("a local setup script is editable and oversize files leave the script intact", async () => {
  render(<EnvironmentRecipe defaultRef="" registries={["ghcr.io"]} />);
  const upload = screen.getByLabelText(words.scriptFile);
  const script = screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Setup script" });
  fireEvent.change(upload, { target: { files: [new File(["#!/bin/sh\ntrue"], "setup.sh")] } });
  await waitFor(() => assert.equal(script.value, "#!/bin/sh\ntrue"));
  fireEvent.change(upload, {
    target: { files: [new File(["x".repeat(16 * 1024 + 1)], "big.sh")] },
  });
  assert.ok(screen.getByText(words.scriptTooLarge));
  assert.equal(script.value, "#!/bin/sh\ntrue");
});

test("a workspace with no registry adds one here and can then add an image from it", async () => {
  const { api } = server([]);
  let own: string[] = [];
  const list = api.list;
  const view = async () => ({
    ...(await list()),
    registries: ["cr.example.com", ...own],
    own_registries: own,
    available: true,
  });
  api.list = view;
  const sent: string[][] = [];
  api.setRegistries = async (next) => {
    sent.push(next);
    own = next;
    return view();
  };
  render(<ImageSettings canEdit api={api} />);
  const box = await screen.findByRole("textbox", { name: words.registry });
  assert.ok(screen.getByRole("button", { name: words.add }));
  assert.equal(screen.queryByText(words.off), null);
  fireEvent.change(box, { target: { value: " GHCR.io " } });
  fireEvent.click(screen.getByRole("button", { name: words.addRegistry }));
  fireEvent.click(await screen.findByRole("button", { name: words.removeRegistry("ghcr.io") }));
  await waitFor(() => assert.deepEqual(sent, [["ghcr.io"], []]));
  // The deployment's own is not the workspace's to take away.
  assert.equal(
    screen.queryByRole("button", { name: words.removeRegistry("cr.example.com") }),
    null,
  );
});
