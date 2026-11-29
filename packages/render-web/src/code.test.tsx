import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { CodeBlock, foldedLines } from "./code";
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
    expect(html).toContain('data-aui="code"');
    expect(html).toContain("Lead with the answer.");
  });
});
