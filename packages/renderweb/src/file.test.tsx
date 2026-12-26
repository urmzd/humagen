import type { FileProps } from "@humagen/primitives";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { FileTile } from "./file";
import { FileLookContext } from "./meta";

const report: FileProps = {
  id: "f1",
  artifactId: "a1",
  title: "Report.pdf",
  kind: "pdf",
  phase: "ready",
  mimeType: "application/pdf",
};

describe("a file an agent hands back shows what it looks like", () => {
  const drawn = (file: FileProps) => {
    const look = vi.fn(() => createElement("i", null, "first page"));
    const html = renderToStaticMarkup(
      createElement(FileLookContext.Provider, { value: look }, createElement(FileTile, file)),
    );
    return { html, look };
  };

  it("asks the host for a file that came with no text or picture", () => {
    const { html, look } = drawn(report);
    expect(look).toHaveBeenCalledWith(report);
    expect(html).toContain("first page");
  });

  it("draws its own lines, or its picture, without asking", () => {
    const text = drawn({ ...report, title: "plan.md", kind: "document", previewText: "# Plan" });
    expect(text.html).toContain('data-thumb="text"');
    const picture = drawn({ ...report, title: "chart.png", kind: "image", url: "/chart.png" });
    expect(picture.html).toContain('data-thumb="image"');
    expect(text.look).not.toHaveBeenCalled();
    expect(picture.look).not.toHaveBeenCalled();
  });

  it("draws nothing for a file still being written, or where there is no host", () => {
    expect(drawn({ ...report, phase: "generating" }).look).not.toHaveBeenCalled();
    expect(renderToStaticMarkup(createElement(FileTile, report))).not.toContain("data-thumb");
  });
});
