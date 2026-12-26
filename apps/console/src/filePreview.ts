import { fileExcerpt, isCode } from "@humagen/renderweb/excerpt";
import type { FilePreview } from "./artifactPreview.ts";

/** Pictures the platform will serve inline. Everything else, HTML and SVG included, is a download. */
const INLINE = new Set(["image/png", "image/jpeg", "image/gif", "image/webp"]);
export const inlineType = (mime: string) => INLINE.has(mime);

/** A file as its preview needs it: what it is called and what it was found to be. */
export interface Described {
  title: string;
  mime: string;
}

const IMAGE = /\.(png|jpe?g|gif|webp)$/i;
const OFFICE = /\.(docx|xlsx|pptx|odt|ods|odp)$/i;
const TEXT_NAME =
  /\.(txt|md|markdown|csv|tsv|json|ya?ml|toml|xml|html?|css|log|sql|sh|py|go|rs|ts|tsx|js|jsx|java|rb|c|h|cpp|diff|patch)$/i;
const TEXT_MIME = /^text\/|[/+](json|yaml|x-yaml|toml|xml)$/;

/** A picked file's type, from its name where the browser gave none. */
export const imageType = (name: string, type = "") => {
  if (inlineType(type)) return type;
  const ext = IMAGE.exec(name)?.[1]?.toLowerCase();
  return ext ? `image/${ext === "jpg" ? "jpeg" : ext}` : undefined;
};

/**
 * How a file can be shown here: as a picture, by its first lines, as a PDF's
 * pages, or only as a download.
 */
export function shownAs({ title, mime }: Described): "image" | "lines" | "pages" | "download" {
  const type = mime.split(";")[0]?.trim().toLowerCase() ?? "";
  if (inlineType(type)) return "image";
  if (type === "application/pdf") return "pages";
  // An SVG is a document that can run, so it is read as its source.
  if (type === "image/svg+xml" || TEXT_MIME.test(type) || OFFICE.test(title)) return "lines";
  return type === "" && TEXT_NAME.test(title) ? "lines" : "download";
}

/** Whether its lines are read by their columns: code, or a sheet. */
export const inColumns = (title: string) => isCode({ title }) || /\.(xlsx|ods)$/i.test(title);

/** The first rows of a table, one to a line, each column as wide as its widest cell. */
function table(rows: string[][]): string {
  const top = rows.slice(0, 8).map((row) => row.slice(0, 5).map((cell) => cell.trim()));
  const cut = (cell: string) => (cell.length > 16 ? `${cell.slice(0, 15)}…` : cell);
  const wide = (i: number) => Math.max(...top.map((row) => cut(row[i] ?? "").length));
  return top
    .map((row) =>
      row
        .map((cell, i) => cut(cell).padEnd(wide(i)))
        .join("  ")
        .trimEnd(),
    )
    .join("\n");
}

/** The first lines of what a file was read as. */
export function excerptOf(preview: FilePreview, file: Described): string | undefined {
  const words =
    preview.kind === "text"
      ? preview.text
      : preview.kind === "table"
        ? table(preview.rows)
        : preview.kind === "document"
          ? (preview.blocks ?? preview.paragraphs.map((text) => ({ kind: "paragraph", text })))
              .slice(0, 12)
              .map((b) => ("rows" in b ? table(b.rows) : b.text))
              .join("\n")
          : preview.kind === "presentation"
            ? preview.slides
                .slice(0, 2)
                .map((s) => [s.title, ...s.paragraphs.filter((p) => p !== s.title)].join("\n"))
                .join("\n")
            : "";
  return fileExcerpt(words, preview.kind === "text" ? file : { title: "" }) || undefined;
}
