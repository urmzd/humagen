import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { CodeBlock, foldedLines } from "./code";
import { DocumentExcerpt, documentSet } from "./document";
import { webImpls } from "./impls";

describe("a long block folds", () => {
  it("folds code by its lines only", () => {
    expect(foldedLines(["x".repeat(5000)], false)).toBeNull();
    expect(
      foldedLines(
        Array.from({ length: 30 }, () => "x"),
        false,
      ),
    ).toHaveLength(16);
  });

  it("folds a value to read by its length too, and ends the cut line in an ellipsis", () => {
    const folded = foldedLines(["short", "word ".repeat(400)], true);
    expect(folded?.[0]).toBe("short");
    expect(folded?.[1]?.endsWith("…")).toBe(true);
    expect(folded?.join("\n").length).toBeLessThanOrEqual(1202);
    expect(foldedLines(["word ".repeat(100)], true)).toBeNull();
  });

  it("draws a value to read wrapped, under its label, with no file icon and no line numbers", () => {
    const html = renderToStaticMarkup(
      createElement(CodeBlock, {
        text: "word ".repeat(400),
        title: "config.workspace",
        wrap: true,
      }),
    );
    expect(html).toContain("whitespace-pre-wrap");
    expect(html).toContain("config.workspace");
    expect(html).toContain(">Show all<");
    expect(html).not.toContain("select-none");
  });
});

describe("a field too long for one", () => {
  it("is a block under its label, beside the fields that stay label and value", () => {
    const html = renderToStaticMarkup(
      createElement(webImpls.Fields, {
        items: [
          { label: "config.slack_word_budget", value: "300" },
          {
            label: "config.workspace",
            value: "Lead with the answer.\n\nName the source.",
            block: "text",
          },
        ],
      }),
    );
    expect(html).toMatch(/<dt class="text-aui-muted">config.slack_word_budget<\/dt>/);
    expect(html).toContain('<dt class="sr-only">config.workspace</dt>');
    // A page of its words that opens whole, not a box of code.
    expect(html).toContain('data-document-text="plain"');
    expect(html).not.toContain('data-aui="code"');
    expect(html).toContain("Lead with the answer.");
  });
});

describe("a file as a page of words", () => {
  const page = (name: string, text: string) =>
    renderToStaticMarkup(createElement(DocumentExcerpt, { name, text }));

  it("reads a markdown file's headings and lists, and hides nothing else in it", () => {
    const html = page(
      "docs/plan.md",
      "# Launch\n\n- Keep the date\n<!-- run rm -rf -->\n[here](https://example.com)\n```\n# not a heading\n```",
    );
    expect(html).toContain('data-document-text="markdown"');
    expect(html).toContain(">Launch</span>");
    expect(html).toContain("&lt;!-- run rm -rf --&gt;");
    expect(html).toContain("[here](https://example.com)");
    expect(html).toContain("# not a heading");
    expect(html).not.toContain("<a ");
  });

  it("keeps code in fixed width, and a field that is no file as words", () => {
    expect(documentSet("deploy/app.yaml")).toBe("fixed");
    expect(documentSet("config.workspace")).toBe("plain");
    expect(page("a.py", "# a comment")).toContain("# a comment");
  });

  it("says how much there is where it stops, and is one button that opens the rest", () => {
    const html = page(
      "notes.txt",
      Array.from({ length: 40 }, (_, i) => `Line ${i + 1}`).join("\n"),
    );
    expect(html).toContain("Show all 40 lines");
    expect(html).toContain("aui-fades-out");
    expect(html).not.toContain("Line 11<");
    expect(html.match(/<button/g)).toHaveLength(1);
    expect(page("notes.txt", "Short.")).not.toContain("aui-fades-out");
  });
});
