import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { defaultCopy } from "@humagen/components";
import { ChangeReview, CodeEditor, type ReviewComment } from "@humagen/web";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { useState } from "react";

afterEach(cleanup);

function Editor({
  initial = "  first\nsecond",
  onSave = () => {},
  maxBytes,
}: {
  initial?: string;
  onSave?: () => void;
  maxBytes?: number;
}) {
  const [value, setValue] = useState(initial);
  return (
    <CodeEditor
      path="src/app.ts"
      value={value}
      onChange={setValue}
      onSave={onSave}
      maxBytes={maxBytes}
    />
  );
}

test("editor indents, preserves newline indentation, and lets Escape then Tab move focus", async () => {
  let closed = false;
  render(
    // biome-ignore lint/a11y/noNoninteractiveElementInteractions: reproduce the enclosing inspector's Escape handler
    <dialog
      open
      onKeyDown={(event) => {
        if (event.key === "Escape") closed = true;
      }}
    >
      <Editor />
    </dialog>,
  );
  const input = screen.getByRole("textbox", { name: "Edit src/app.ts" }) as HTMLTextAreaElement;
  input.setSelectionRange(7, 7);
  fireEvent.keyDown(input, { key: "Enter" });
  await waitFor(() => assert.equal(input.value, "  first\n  \nsecond"));
  await waitFor(() => assert.equal(input.selectionStart, 10));
  fireEvent.keyDown(input, { key: "Tab" });
  await waitFor(() => assert.equal(input.value, "  first\n    \nsecond"));
  fireEvent.keyDown(input, { key: "Escape" });
  assert.equal(closed, false);
  assert.equal(fireEvent.keyDown(input, { key: "Tab" }), true);
});

test("find selects file content, keyboard save uses host callback, readonly cannot save", () => {
  let saves = 0;
  const view = render(<Editor onSave={() => saves++} />);
  const input = screen.getByRole("textbox", { name: "Edit src/app.ts" }) as HTMLTextAreaElement;
  fireEvent.click(screen.getByRole("button", { name: "Find" }));
  fireEvent.change(screen.getByRole("searchbox", { name: "Find in file" }), {
    target: { value: "second" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Find Next" }));
  assert.equal(input.value.slice(input.selectionStart, input.selectionEnd), "second");
  fireEvent.keyDown(input, { key: "s", ctrlKey: true });
  assert.equal(saves, 1);
  view.rerender(
    <CodeEditor
      path="src/app.ts"
      value="read only"
      onChange={() => assert.fail("readonly changed")}
      readOnly
      onSave={() => saves++}
    />,
  );
  fireEvent.keyDown(screen.getByRole("textbox", { name: "Edit src/app.ts" }), {
    key: "s",
    metaKey: true,
  });
  assert.equal(saves, 1);
  assert.equal((screen.getByRole("button", { name: "Save" }) as HTMLButtonElement).disabled, true);
});

test("unindent works from a line start and whole-line selections preserve the next line", async () => {
  render(<Editor initial={"  first\nsecond"} />);
  const input = screen.getByRole("textbox", { name: "Edit src/app.ts" }) as HTMLTextAreaElement;
  input.setSelectionRange(0, 0);
  fireEvent.click(screen.getByRole("button", { name: "Unindent" }));
  await waitFor(() => assert.equal(input.value, "first\nsecond"));
  input.setSelectionRange(0, 6);
  fireEvent.click(screen.getByRole("button", { name: "Indent" }));
  await waitFor(() => assert.equal(input.value, "  first\nsecond"));
});

test("edits over the size bound preserve the file and report the refusal", () => {
  render(<Editor initial="ok" maxBytes={4} />);
  const input = screen.getByRole("textbox", { name: "Edit src/app.ts" }) as HTMLTextAreaElement;
  fireEvent.change(input, { target: { value: "too large" } });
  assert.equal(input.value, "ok");
  assert.ok(screen.getByText("The edit exceeds the file size or 20,000-line limit."));
});

test("selected code prepares exact draft text and line coordinates without saving", () => {
  const selections: { text: string; startLine: number; endLine: number }[] = [];
  render(
    <CodeEditor
      path="a.ts"
      value={"first\nsecond\nthird"}
      onChange={() => {}}
      onAskSelection={(selection) => selections.push(selection)}
    />,
  );
  const input = screen.getByRole("textbox", { name: "Edit a.ts" }) as HTMLTextAreaElement;
  assert.equal(
    (screen.getByRole("button", { name: "Ask About Selection" }) as HTMLButtonElement).disabled,
    true,
  );
  input.setSelectionRange(6, 13);
  fireEvent.select(input);
  assert.deepEqual(selections, []);
  fireEvent.click(screen.getByRole("button", { name: "Ask About Selection" }));
  assert.deepEqual(selections, [{ text: "second\n", startLine: 2, endLine: 2 }]);
});

test("review comments retain exact file, side and line and only prepare a draft", () => {
  const comments: ReviewComment[] = [];
  render(
    <ChangeReview
      patch={"--- a/src/app.ts\n+++ b/src/app.ts\n@@ -8 +8 @@\n-old\n+new\n"}
      onComment={(comment) => comments.push(comment)}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Comment on src/app.ts, old line 8" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Comment on src/app.ts, old line 8" }), {
    target: { value: "Keep this behavior." },
  });
  assert.deepEqual(comments, []);
  fireEvent.click(screen.getByRole("button", { name: "Add To Draft" }));
  assert.deepEqual(comments, [
    { path: "src/app.ts", side: "old", line: 8, text: "Keep this behavior." },
  ]);
  assert.ok(screen.getByText("Review comment prepared in the conversation draft."));
});

test("patch content stays inert text and invalid hunks have no comment action", () => {
  const view = render(
    <ChangeReview before="old" after="<img src=x onerror=alert(1)>" path="page.html" />,
  );
  assert.ok(screen.getByText("<img src=x onerror=alert(1)>"));
  assert.equal(view.container.querySelector("img"), null);
  view.rerender(
    <ChangeReview
      patch="--- a/a\n+++ b/a\n@@ -1,2 +1 @@\n-a\n+b"
      onComment={() => assert.fail("invalid review")}
    />,
  );
  assert.ok(screen.getByRole("alert"));
  assert.deepEqual(screen.queryAllByRole("button", { name: /^Comment on/ }), []);
});

test("switching the reviewed comparison cancels a comment on the previous version", () => {
  const view = render(
    <ChangeReview
      before="old"
      after="new"
      path="one.ts"
      onComment={() => assert.fail("stale comment")}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: "Comment on one.ts, new line 1" }));
  fireEvent.change(screen.getByRole("textbox", { name: "Comment on one.ts, new line 1" }), {
    target: { value: "Stale review" },
  });
  view.rerender(
    <ChangeReview
      before="old"
      after="other"
      path="two.ts"
      onComment={() => assert.fail("stale comment")}
    />,
  );
  assert.equal(screen.queryByRole("textbox"), null);
});

test("several files are one page, each under its own name, and close one at a time", () => {
  const view = render(
    <ChangeReview
      files={[
        { path: "cmd/api/main.go", patch: "@@ -1 +1 @@\n-old one\n+new one" },
        { path: "README.md", patch: "@@ -1 +1,2 @@\n hello\n+more" },
        { path: "logo.png" },
      ]}
    />,
  );
  const words = defaultCopy.editor;
  assert.ok(screen.getByText(words.fileCount(3)));
  const main = screen.getByRole("region", { name: words.diffFor("cmd/api/main.go") });
  assert.ok(within(main).getByRole("table"));
  assert.ok(within(main).getByRole("button", { name: words.copyPath("cmd/api/main.go") }));
  // The words that changed, and not the word both lines keep.
  assert.deepEqual(
    [...main.querySelectorAll("[data-mark]")].map((el) => el.textContent),
    ["old", "new"],
  );
  const name = within(main).getByRole("button", { expanded: true });
  fireEvent.click(name);
  assert.equal(within(main).queryByRole("table"), null);
  assert.equal(name.getAttribute("aria-expanded"), "false");
  assert.ok(screen.getByRole("table", { name: words.diffFor("README.md") }));
  assert.ok(screen.getByText(words.binary));
  view.unmount();
});

test("a place to look at opens its file and is drawn even inside a fold", async () => {
  const before = Array.from({ length: 60 }, (_, i) => `line ${i + 1}`);
  const after = [...before.slice(0, 59), "changed"];
  const props = { before: before.join("\n"), after: after.join("\n"), path: "a.txt" };
  const view = render(<ChangeReview {...props} />);
  assert.equal(view.container.querySelector('[data-review-line="10"]'), null);
  view.rerender(<ChangeReview {...props} focus={{ path: "a.txt", line: 10 }} />);
  assert.ok(view.container.querySelector('[data-review-line="10"]'));
  // What is folded opens in place.
  fireEvent.click(screen.getAllByRole("button", { name: /^Show All/ })[0] as HTMLElement);
  assert.ok(view.container.querySelector('[data-review-line="1"]'));
});

test("code is coloured by its language once it is read, and its text stays exact", async () => {
  const code = 'const name = "Ada"; // greet';
  const view = render(<ChangeReview before="" after={code} path="a.ts" layout="unified" />);
  await waitFor(() =>
    assert.ok(view.container.querySelector('[style*="--aui-syntax-token-keyword"]')),
  );
  assert.equal(view.container.querySelector('[data-line="add"] td:last-child')?.textContent, code);
});
