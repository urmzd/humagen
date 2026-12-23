import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { Markdown } from "@humagen/primitives";
import { MarkdownHeadingContext, WebSurface } from "@humagen/renderweb";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { DOMParser as XMLParser } from "@xmldom/xmldom";
import { strToU8, zipSync } from "fflate";
import { StrictMode, useState } from "react";
import { stubFetch } from "./dom.ts";
import type { ConversationView } from "./route.ts";
import { WorkspaceFiles } from "./WorkspaceFiles.tsx";
import { staticWorkspaceHTML, validWorkspacePath } from "./workspace-files.ts";

const words = defaultCopy.workspaceFiles;
let net: ReturnType<typeof stubFetch> | undefined;
afterEach(() => {
  cleanup();
  net?.restore();
  net = undefined;
});
const base = "/api/v1/sessions/thread-1/files";
const file = { path: "src/main.ts", content: "const value = 1;\n", revision: "one" };
function Harness({
  initial = { file: file.path },
  requests = [] as string[],
}: {
  initial?: ConversationView;
  requests?: string[];
}) {
  const [view, setView] = useState<ConversationView>(initial);
  const [open, setOpen] = useState(true);
  return (
    <>
      <button type="button" onClick={() => setOpen((value) => !value)}>
        Toggle Workspace
      </button>
      <WorkspaceFiles
        thread="thread-1"
        open={open}
        onClose={() => setOpen(false)}
        view={view}
        onView={setView}
        onRequest={(text) => requests.push(text)}
        onPublished={() => {}}
      />
    </>
  );
}
function setup(extra: Parameters<typeof stubFetch>[0] = {}) {
  let saved = { ...file };
  net = stubFetch({
    "GET /api/v1/me": () => ({ permissions: ["runs:read", "runs:write", "artifacts:write"] }),
    [`GET ${base}`]: () => ({
      files: [{ path: saved.path, size: saved.content.length, revision: saved.revision }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: () => saved,
    [`PUT ${base}/content`]: (body) => {
      const value = body as typeof file;
      assert.equal(value.revision, saved.revision);
      saved = { ...value, revision: "two" };
      return saved;
    },
    [`POST ${base}/publish`]: (body) => {
      assert.deepEqual(body, { path: saved.path, revision: saved.revision });
      return { id: "artifact-1", version: 1 };
    },
    ...extra,
  });
  return net;
}
const editor = () =>
  screen.findByRole("textbox", { name: `Edit ${file.path}` }) as Promise<HTMLTextAreaElement>;
const save = () => fireEvent.click(screen.getByRole("button", { name: words.save }));
/** Opens a menu: the open file's ⋮ (the last one), or the plus over the list. */
const openMenu = (name: string = words.more) => {
  const trigger = screen.getAllByRole("button", { name }).at(-1) as HTMLElement;
  fireEvent.keyDown(trigger, { key: "ArrowDown" });
};
const choose = async (name: string, from: string = words.more) => {
  openMenu(from);
  fireEvent.click(await screen.findByRole("menuitem", { name }));
};
/** Whether a choice in the open file's menu can be picked now; closes the menu again. */
const offered = async (name: string) => {
  openMenu();
  const item = await screen.findByRole("menuitem", { name });
  const on = item.getAttribute("aria-disabled") !== "true";
  fireEvent.keyDown(item, { key: "Escape" });
  await waitFor(() => assert.equal(screen.queryByRole("menuitem", { name }), null));
  return on;
};
const canAdd = () =>
  !(screen.getByRole("button", { name: words.add }) as HTMLButtonElement).disabled;

test("file history restores an earlier version without discarding a draft", async () => {
  let current = { ...file };
  const old = { ...file, revision: "old", content: "const value = 0;\n" };
  const source = { hash: old.revision, executable: true };
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: current.path, size: current.content.length, revision: current.revision }],
      writable: true,
      file_history: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: () => current,
    [`GET ${base}/history`]: (_body, query) => {
      assert.equal(query.get("path"), file.path);
      return {
        current: { hash: current.revision, executable: current.revision === old.revision },
        versions: [{ version: 1, revision: source, at: "2026-12-03T12:00:00Z" }],
      };
    },
    [`POST ${base}/restore`]: (body) => {
      assert.deepEqual(body, {
        path: file.path,
        version: 1,
        source,
        current: { hash: file.revision, executable: false },
      });
      current = old;
      return new Response(null, { status: 204 });
    },
  });
  render(<Harness />);
  await editor();
  await choose(words.history);
  fireEvent.click(screen.getByRole("button", { name: words.findVersions }));
  const restore = (await screen.findByRole("button", {
    name: `${words.restoreVersion} ${words.versionAt(1)}`,
  })) as HTMLButtonElement;
  fireEvent.change(await editor(), { target: { value: "Draft" } });
  assert.equal(restore.disabled, true);
  fireEvent.change(await editor(), { target: { value: file.content } });
  assert.equal(restore.disabled, false);
  fireEvent.click(restore);
  await screen.findByText(words.restoredVersion);
  await waitFor(async () => assert.equal((await editor()).value, old.content));
});

test("the pane is the list, or the open file with one way back to it", async () => {
  const plan = { path: "docs/plan.md", content: "# Launch plan\n", revision: "plan1" };
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: plan.path, size: plan.content.length, revision: plan.revision }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: () => plan,
  });
  render(<Harness initial={{}} />);
  fireEvent.click(await screen.findByRole("button", { name: "plan.md" }));
  // A page to read opens as one, under its own name. Nothing is changed, so nothing offers to save.
  const opened = await screen.findByRole("region", { name: "plan.md" });
  assert.ok(await within(opened).findByRole("heading", { name: "Launch plan", level: 2 }));
  assert.equal(within(opened).queryByRole("button", { name: words.save }), null);
  assert.equal(within(opened).queryByRole("button", { name: words.changes }), null);
  // Its line has the way back, reading or editing, and one menu last for everything else.
  assert.deepEqual(
    within(opened)
      .getAllByRole("button")
      .map((b) => b.getAttribute("aria-label") ?? b.textContent),
    [words.back, words.preview, words.edit, words.more],
  );
  fireEvent.click(within(opened).getByRole("button", { name: words.back }));
  assert.equal(screen.queryByRole("region", { name: "plan.md" }), null);
  assert.ok(screen.getByRole("button", { name: "plan.md" }));
});

test("the files keep themselves current, and what changed is read again without a conflict", async () => {
  let saved = { ...file };
  const network = setup({
    [`GET ${base}`]: () => ({
      files: [{ path: saved.path, size: 1, revision: saved.revision }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: () => saved,
  });
  render(<Harness />);
  assert.equal((await editor()).value, file.content);
  saved = { ...file, content: "const value = 2;\n", revision: "two" };
  fireEvent.focus(window);
  await waitFor(async () => assert.equal((await editor()).value, "const value = 2;\n"));
  assert.equal(screen.queryByRole("button", { name: words.compareLatest }), null);
  assert.equal(network.seen.filter((request) => request.method !== "GET").length, 0);
});

/** A workspace whose one file an agent can delete. */
const deletable = () => {
  let there = true;
  setup({
    [`GET ${base}`]: () => ({
      files: there ? [{ path: file.path, size: 17, revision: file.revision }] : [],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: () =>
      there ? file : new Response(JSON.stringify({ error: "not found" }), { status: 404 }),
  });
  return () => {
    there = false;
    fireEvent.focus(window);
  };
};

test("a file deleted while it is read goes back to the list and says so", async () => {
  const remove = deletable();
  render(<Harness />);
  await editor();
  remove();
  assert.ok(await screen.findByText(words.gone("main.ts")));
  assert.ok(screen.getByText(words.empty));
  assert.equal(screen.queryByRole("textbox", { name: `Edit ${file.path}` }), null);
  assert.equal(screen.queryByText(words.conflict), null);
});

test("a draft of a deleted file is kept until it is discarded, and then it is gone", async () => {
  const remove = deletable();
  render(<Harness />);
  fireEvent.change(await editor(), { target: { value: "const value = 2;\n" } });
  remove();
  assert.ok(await screen.findByText(words.latestMissing));
  assert.equal((await editor()).value, "const value = 2;\n");
  assert.equal(screen.queryByRole("button", { name: words.compareLatest }), null);
  await choose(words.discard);
  assert.ok(await screen.findByText(words.empty));
  assert.equal(screen.queryByRole("textbox", { name: `Edit ${file.path}` }), null);
  const leaving = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(leaving);
  assert.equal(leaving.defaultPrevented, false);
});

test("workspace loads in StrictMode and saves then publishes the exact revision", async () => {
  const network = setup();
  render(
    <StrictMode>
      <Harness />
    </StrictMode>,
  );
  const input = await editor();
  fireEvent.change(input, { target: { value: "const value = 2;\n" } });
  await waitFor(async () => assert.equal(await offered(words.publish), false));
  save();
  await waitFor(() => assert.ok(network.seen.some((request) => request.method === "PUT")));
  await screen.findByText(words.saved);
  assert.equal(await offered(words.publish), true);
  await choose(words.publish);
  assert.ok(await screen.findByText(words.published(1)));
  assert.deepEqual(network.seen.find((request) => request.method === "PUT")?.body, {
    path: file.path,
    content: "const value = 2;\n",
    revision: "one",
  });
});

test("stale revision preserves the draft and requires an explicit reviewed base before saving", async () => {
  let stale = false;
  let latestRevision = "one";
  const network = setup({
    [`GET ${base}/content`]: () => ({
      ...file,
      content: stale ? "const value = 9;\n" : file.content,
      revision: latestRevision,
    }),
    [`GET ${base}`]: () => ({
      files: [{ path: file.path, size: 17, revision: latestRevision }],
      writable: true,
      retention_days: 7,
    }),
    [`PUT ${base}/content`]: (body) => {
      if (!stale) {
        stale = true;
        latestRevision = "remote";
        return new Response(JSON.stringify({ error: "conflict" }), { status: 409 });
      }
      assert.equal((body as typeof file).revision, "remote");
      latestRevision = "three";
      return { ...(body as typeof file), revision: latestRevision };
    },
  });
  render(<Harness />);
  fireEvent.change(await editor(), { target: { value: "const value = 2;\n" } });
  save();
  assert.ok(await screen.findByRole("button", { name: words.compareLatest }));
  assert.equal((await editor()).value, "const value = 2;\n");
  fireEvent.click(screen.getByRole("button", { name: words.compareLatest }));
  const useBase = await screen.findByRole("button", { name: words.useLatestBase });
  assert.ok(document.body.textContent?.includes("const value = 9;"));
  fireEvent.click(useBase);
  save();
  await waitFor(() =>
    assert.equal(network.seen.filter((request) => request.method === "PUT").length, 2),
  );
});

test("new file drafts survive drawer closure and prevent accidental navigation", async () => {
  setup();
  render(<Harness initial={{}} />);
  await waitFor(() => assert.equal(!canAdd(), false));
  await choose(words.newFile, words.add);
  fireEvent.change(screen.getByLabelText(words.path), { target: { value: "notes/plan.md" } });
  fireEvent.click(screen.getByRole("button", { name: words.create }));
  const input = (await screen.findByRole("textbox", {
    name: "Edit notes/plan.md",
  })) as HTMLTextAreaElement;
  fireEvent.change(input, { target: { value: "# My pending plan\n" } });
  fireEvent.click(screen.getByRole("button", { name: "Toggle Workspace" }));
  fireEvent.click(screen.getByRole("button", { name: "Toggle Workspace" }));
  await waitFor(() =>
    assert.equal(
      (screen.getByRole("textbox", { name: "Edit notes/plan.md" }) as HTMLTextAreaElement).value,
      "# My pending plan\n",
    ),
  );
  const confirm = window.confirm;
  window.confirm = () => false;
  try {
    const event = new Event("humagen:before-navigate", { cancelable: true });
    assert.equal(window.dispatchEvent(event), false);
    assert.equal(event.defaultPrevented, true);
  } finally {
    window.confirm = confirm;
  }
});

test("read-only workspace shows the actual reason and disables editing", async () => {
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: file.path, size: 17, revision: "one" }],
      writable: false,
      reason: "An agent is working",
      retention_days: 7,
    }),
  });
  render(<Harness />);
  const input = await editor();
  assert.ok(await screen.findByText("An agent is working"));
  assert.equal(input.readOnly, true);
  assert.equal(!canAdd(), true);
});

test("static HTML preview removes active content, remote resources and navigation", () => {
  const value = staticWorkspaceHTML(
    '<meta http-equiv="refresh" content="0;url=https://example.com"><script>alert(1)</script><iframe src="https://example.com"></iframe><a href="https://example.com" onclick="alert(2)">Link</a><img src="https://example.com/image.png"><h1>Preview</h1>',
  );
  const doc = new DOMParser().parseFromString(value, "text/html");
  assert.equal(doc.querySelectorAll("script,iframe,a[href],[onclick],img[src]").length, 0);
  assert.equal(doc.querySelectorAll('meta[http-equiv="refresh"]').length, 0);
  assert.equal(
    doc
      .querySelector('meta[http-equiv="Content-Security-Policy"]')
      ?.getAttribute("content")
      ?.includes("default-src 'none'"),
    true,
  );
  assert.equal(doc.querySelector("h1")?.textContent, "Preview");
  assert.equal(validWorkspacePath("../secret"), false);
  assert.equal(validWorkspacePath("a".repeat(241)), false);
  assert.equal(validWorkspacePath("src/main.ts"), true);
});

test("imported PR patches prepare line comments without executing work or saving implicitly", async () => {
  const network = setup();
  const requests: string[] = [];
  render(<Harness initial={{}} requests={requests} />);
  await waitFor(() => assert.equal(!canAdd(), false));
  const patch =
    "diff --git a/src/main.ts b/src/main.ts\n--- a/src/main.ts\n+++ b/src/main.ts\n@@ -1 +1 @@\n-const value = 1;\n+const value = 2;\n";
  const upload = screen.getByLabelText(words.import, { selector: "input" });
  fireEvent.change(upload, {
    target: { files: [new File([patch], "review.patch", { type: "text/plain" })] },
  });
  assert.ok(await screen.findByRole("textbox", { name: "Edit review.patch" }));
  fireEvent.click(screen.getByRole("button", { name: words.changes }));
  const label = defaultCopy.editor.comment("src/main.ts", "new", 1);
  fireEvent.click(await screen.findByRole("button", { name: label }));
  fireEvent.change(screen.getByRole("textbox", { name: label }), {
    target: { value: "Please explain this constant." },
  });
  fireEvent.click(screen.getByRole("button", { name: defaultCopy.editor.addToDraft }));
  assert.equal(requests.length, 1);
  assert.ok(
    requests[0]?.startsWith(
      'Review comment on "src/main.ts", new line 1: Please explain this constant.',
    ),
  );
  assert.match(requests[0] ?? "", /review\.patch/);
  assert.match(requests[0] ?? "", /Includes unsaved edits/);
  assert.match(requests[0] ?? "", /const value = 2;/);
  assert.equal(
    network.seen.some((request) => request.method !== "GET"),
    false,
  );
});

test("work starting after the file opens pauses saves without inventing a stale revision", async () => {
  let lists = 0;
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: file.path, size: file.content.length, revision: file.revision }],
      writable: lists++ === 0,
      reason: "Wait for active work to finish",
      retention_days: 7,
    }),
    [`PUT ${base}/content`]: () =>
      new Response(JSON.stringify({ error: "Wait for active work to finish" }), { status: 409 }),
  });
  render(<Harness />);
  const input = await editor();
  fireEvent.change(input, { target: { value: "Keep my draft" } });
  save();
  await screen.findAllByText("Wait for active work to finish");
  assert.equal(input.value, "Keep my draft");
  assert.equal(screen.queryByRole("button", { name: words.compareLatest }), null);
  assert.equal(
    (screen.getByRole("button", { name: words.save }) as HTMLButtonElement).disabled,
    true,
  );
});

const notText = () =>
  new Response(
    JSON.stringify({
      error: "sandbox: this binary file cannot be edited as text",
      code: "file_not_text",
    }),
    { status: 400 },
  );

test("a document an agent wrote opens on its preview, with the file to download", async (t) => {
  // Office XML is read by namespace, which this DOM's own parser does not keep.
  const parser = globalThis.DOMParser;
  globalThis.DOMParser = XMLParser as unknown as typeof DOMParser;
  t.after(() => {
    globalThis.DOMParser = parser;
  });
  const w = "http://schemas.openxmlformats.org/wordprocessingml/2006/main";
  const docx = zipSync({
    "word/document.xml": strToU8(
      `<w:document xmlns:w="${w}"><w:body><w:p><w:r><w:t>Quarterly plan</w:t></w:r></w:p><w:p><w:r><w:t>Revenue rose 4%.</w:t></w:r></w:p></w:body></w:document>`,
    ),
  });
  const network = setup({
    [`GET ${base}`]: () => ({
      files: [{ path: "reports/plan.docx", size: docx.length, revision: "d".repeat(64) }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: notText,
    [`GET ${base}/raw`]: (_body, query) => {
      assert.equal(query.get("path"), "reports/plan.docx");
      return new Response(docx);
    },
  });
  render(<Harness initial={{ file: "reports/plan.docx" }} />);
  // The previewer an artifact is drawn by, not a second one and not an error.
  assert.ok(await screen.findByText("Quarterly plan"));
  assert.ok(screen.getByText("Revenue rose 4%."));
  assert.ok(!screen.queryByRole("alert"));
  const download = screen.getByRole("link", { name: words.downloadFile });
  assert.equal(download.getAttribute("href"), `${base}/raw?path=reports%2Fplan.docx`);
  assert.equal(download.getAttribute("download"), "plan.docx");
  // There is no text, so nothing to edit, save or publish from a draft.
  assert.ok(!screen.queryByRole("textbox", { name: "Edit reports/plan.docx" }));
  assert.ok(!screen.queryByRole("button", { name: words.save }));
  assert.equal(await offered(defaultCopy.savedFiles.save), true);
  assert.equal(
    network.seen.some((request) => request.method !== "GET"),
    false,
  );
});

test("a file that is not text and has no preview says to download it", async () => {
  const network = setup({
    [`GET ${base}`]: () => ({
      files: [{ path: "model.bin", size: 2, revision: "b".repeat(64) }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: notText,
    [`GET ${base}/raw`]: () => new Response(new Uint8Array([0, 255])),
  });
  render(<Harness initial={{ file: "model.bin" }} />);
  assert.ok(await screen.findByText("Download this file to open it in its native application."));
  assert.ok(screen.getByRole("link", { name: words.downloadFile }));
  assert.ok(!screen.queryByRole("alert"));
  // Its bytes are not fetched only to say they cannot be shown.
  assert.ok(!network.seen.some((request) => request.path.includes("/raw")));
});

test("a file that cannot be read is not drawn as a document because of its name", async () => {
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: "binary-data.md", size: 12, revision: "m".repeat(64) }],
      writable: true,
      retention_days: 7,
    }),
    // The refusal quotes the path. Only its code says a file is not text.
    [`GET ${base}/content`]: () =>
      new Response(
        JSON.stringify({ error: 'platform: sandbox: there is no file at "binary-data.md"' }),
        { status: 400 },
      ),
  });
  render(<Harness initial={{ file: "binary-data.md" }} />);
  assert.match((await screen.findByRole("alert")).textContent ?? "", /there is no file/);
  assert.ok(!document.querySelector('[data-slot="workspace-document"]'));
  assert.ok(!screen.queryByRole("link", { name: words.downloadFile }));
});

test("a document rewritten as text is edited again once the files are read again", async () => {
  let text: string | undefined;
  const network = setup({
    [`GET ${base}`]: () => ({
      files: [
        { path: "notes.dat", size: 2, revision: (text === undefined ? "b" : "t").repeat(64) },
        { path: "other.txt", size: 2, revision: "o".repeat(64) },
      ],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: (_body, query) => {
      if (query.get("path") === "other.txt")
        return { path: "other.txt", content: "hi", revision: "o".repeat(64) };
      return text === undefined
        ? notText()
        : { path: "notes.dat", content: text, revision: "t".repeat(64) };
    },
  });
  const reads = () =>
    network.seen.filter((request) => request.path.includes("/content?path=notes.dat")).length;
  render(<Harness initial={{ file: "notes.dat" }} />);
  await waitFor(() => assert.ok(document.querySelector('[data-slot="workspace-document"]')));
  assert.equal(reads(), 1);
  // Choosing another file and coming back asks nothing again: the answer is known.
  fireEvent.click(screen.getByTitle("other.txt"));
  await screen.findByRole("textbox", { name: "Edit other.txt" });
  fireEvent.click(screen.getByTitle("notes.dat"));
  await waitFor(() => assert.ok(document.querySelector('[data-slot="workspace-document"]')));
  assert.equal(reads(), 1);
  // An agent writes it again, as text. Reading the files again forgets the old answer.
  text = "now text\n";
  fireEvent.focus(window);
  const editor = (await screen.findByRole("textbox", {
    name: "Edit notes.dat",
  })) as HTMLTextAreaElement;
  assert.equal(editor.value, "now text\n");
  assert.ok(!document.querySelector('[data-slot="workspace-document"]'));
  assert.equal(reads(), 2);
});

test("a document whose bytes cannot be loaded says so in words true of a working file", async () => {
  setup({
    [`GET ${base}`]: () => ({
      files: [{ path: "plan.docx", size: 9, revision: "d".repeat(64) }],
      writable: true,
      retention_days: 7,
    }),
    [`GET ${base}/content`]: notText,
    [`GET ${base}/raw`]: () =>
      new Response(JSON.stringify({ error: "something went wrong on our side" }), { status: 500 }),
  });
  render(<Harness initial={{ file: "plan.docx" }} />);
  assert.ok(await screen.findByText(words.previewFailed));
  assert.ok(!screen.queryByText(/artifact/i));
  assert.ok(screen.getByRole("button", { name: defaultCopy.retry }));
});

test("binary file import is refused before any file is saved", async () => {
  const network = setup();
  render(<Harness initial={{}} />);
  await waitFor(() => assert.equal(!canAdd(), false));
  fireEvent.change(screen.getByLabelText(words.import, { selector: "input" }), {
    target: { files: [new File([new Uint8Array([0, 255])], "binary.dat")] },
  });
  assert.ok(await screen.findByText(words.tooLarge));
  assert.equal(
    network.seen.some((request) => request.method !== "GET"),
    false,
  );
});

test("Markdown preview nests ATX and setext headings below the page title and leaves fenced code literal", async () => {
  const content =
    "# ATX heading\n\nSetext heading\n===\n\n```md\n# literal code\n```\n\n## Subtitle\n";
  setup({
    [`GET ${base}/content`]: () => ({ path: "notes.md", content, revision: "markdown-one" }),
  });
  render(
    <>
      <h1>Conversation title</h1>
      <Harness initial={{ file: "notes.md", workspaceTab: "preview" }} />
    </>,
  );
  assert.ok(await screen.findByRole("heading", { name: "ATX heading", level: 2 }));
  assert.ok(screen.getByRole("heading", { name: "Setext heading", level: 2 }));
  assert.ok(screen.getByRole("heading", { name: "Subtitle", level: 3 }));
  assert.equal(screen.getAllByRole("heading", { level: 1 }).length, 1);
  assert.equal(screen.queryByRole("heading", { name: "literal code" }), null);
  assert.ok(document.body.textContent?.includes("# literal code"));
});

test("Markdown heading context preserves default headings and caps embedded headings at level six", () => {
  const result = render(
    <WebSurface>
      <Markdown text={"# Default title\n\n## Default subtitle"} />
    </WebSurface>,
  );
  assert.ok(screen.getByRole("heading", { name: "Default title", level: 1 }));
  assert.ok(screen.getByRole("heading", { name: "Default subtitle", level: 2 }));
  result.rerender(
    <WebSurface>
      <MarkdownHeadingContext.Provider value={6}>
        <Markdown text={"# Embedded title\n\n## Embedded subtitle"} />
      </MarkdownHeadingContext.Provider>
    </WebSurface>,
  );
  assert.equal(screen.getAllByRole("heading", { level: 6 }).length, 2);
  assert.equal(screen.queryByRole("heading", { level: 1 }), null);
});

test("Markdown heading adjustment preserves footnote anchors and accessible labels", () => {
  render(
    <WebSurface>
      <MarkdownHeadingContext.Provider value={2}>
        <Markdown text={"A source.[^source]\n\n[^source]: Source details"} />
      </MarkdownHeadingContext.Provider>
    </WebSurface>,
  );
  const label = document.getElementById("footnote-label");
  assert.equal(label?.tagName, "H3");
  assert.equal(label?.className, "sr-only");
  assert.equal(label?.id, "footnote-label");
});
