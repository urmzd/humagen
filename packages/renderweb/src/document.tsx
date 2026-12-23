import { Fragment, type ReactNode, useRef, useState } from "react";
import { CopyButton, foldedLines } from "./code";
import { Sheet, SheetBar, SheetBody, SheetPanel, SheetTitle } from "./ui/sheet";

/** How a document's words are set: as written, as markdown headings and lists, or in fixed width. */
export type DocumentSet = "plain" | "markdown" | "fixed";

const CODE = new Set(
  "bash c cc cfg conf cpp cs css csv diff env go gql graphql h hcl html ini java js json jsonl jsx kt lock lua mjs patch php proto ps1 py rb rs scss sh sql svelte swift tf toml ts tsv tsx vue xml yaml yml zsh".split(
    " ",
  ),
);

/** How a file's name says its words should be set. A name that is not a file's is words. */
export function documentSet(name: string): DocumentSet {
  const ending = /\.([a-z0-9]+)$/i.exec(name)?.[1]?.toLowerCase() ?? "";
  if (/^(md|mdx|markdown|mdown)$/.test(ending)) return "markdown";
  return CODE.has(ending) ? "fixed" : "plain";
}

const HEADING = /^(#{1,6})\s+(.*)$/;
const BULLET = /^(\s*)[-*+]\s+(.*)$/;
const FENCE = /^\s*(```|~~~)/;

/**
 * One line of a markdown file. A heading is bold and a list item has its
 * bullet; everything else stays as it was typed, links and HTML too, so a
 * person who decides on the file sees every character that matters in it.
 */
function MarkdownLine({ line }: { line: string }) {
  const heading = HEADING.exec(line);
  if (heading) {
    const top = (heading[1]?.length ?? 1) === 1;
    return (
      <span
        className={`block pt-2 font-semibold first:pt-0 ${top ? "text-[1.125em] leading-snug" : ""}`}
      >
        {heading[2]}
      </span>
    );
  }
  const bullet = BULLET.exec(line);
  if (bullet)
    return (
      <span
        className="flex gap-2"
        style={{ paddingInlineStart: `${(bullet[1] ?? "").length * 0.5}em` }}
      >
        <span aria-hidden="true">•</span>
        <span className="min-w-0">{bullet[2]}</span>
      </span>
    );
  return <span className="block">{line}</span>;
}

/**
 * A text file as a page of words, not as code: the reading font, lines that
 * wrap, no numbers and no box. Code and data keep the fixed width. It draws
 * the text it is given and never renders it, so nothing in the file can hide.
 */
export function DocumentText({ lines, set }: { lines: string[]; set: DocumentSet }) {
  let fenced = false;
  return (
    <div
      data-document-text={set}
      className={`min-w-0 whitespace-pre-wrap text-aui-fg [overflow-wrap:anywhere] ${set === "fixed" ? "font-aui-mono text-aui-xs leading-relaxed" : "text-aui-sm leading-relaxed"}`}
    >
      {lines.map((line, i) => {
        let shown: ReactNode;
        if (!line.trim()) shown = <span className="block h-[0.75em]" />;
        else if (set !== "markdown") shown = <span className="block">{line}</span>;
        else if (FENCE.test(line) || fenced) {
          if (FENCE.test(line)) fenced = !fenced;
          shown = (
            <span className="block font-aui-mono text-[max(0.92em,var(--text-aui-2xs))]">
              {line}
            </span>
          );
        } else shown = <MarkdownLine line={line} />;
        // biome-ignore lint/suspicious/noArrayIndexKey: lines are positional
        return <Fragment key={i}>{shown}</Fragment>;
      })}
    </div>
  );
}

/** The whole path, with the file's own name the part that is read. */
function DocumentName({ name }: { name: string }) {
  const at = name.lastIndexOf("/") + 1;
  return (
    <>
      {at > 0 && <span className="font-normal text-aui-muted">{name.slice(0, at)}</span>}
      {name.slice(at)}
    </>
  );
}

const PAGE_LINES = 10;
const PAGE_CHARS = 640;

/**
 * A file someone is asked about, as it would look on a page: its name, its
 * first lines, and an end that fades where there is more. Clicking it opens
 * the whole file beside the page, or over it on a phone (DES-178).
 */
export function DocumentExcerpt({
  name,
  text,
  set = documentSet(name),
}: {
  name: string;
  text: string;
  set?: DocumentSet;
}) {
  const [open, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const lines = text.replace(/\n$/, "").split("\n");
  const cut = foldedLines(lines, true, { lines: PAGE_LINES, chars: PAGE_CHARS });
  return (
    <figure data-document="">
      <figcaption className="mb-1 min-w-0">
        {/* The name is the button and its touch area is the whole page. */}
        <button
          ref={opener}
          type="button"
          aria-haspopup="dialog"
          onClick={() => setOpen(true)}
          className="static text-left font-medium text-aui-fg text-aui-xs outline-none [overflow-wrap:anywhere] after:absolute after:inset-0 after:z-[1] after:rounded-aui focus-visible:after:outline-2 focus-visible:after:outline-aui-accent"
        >
          <DocumentName name={name} />
        </button>
      </figcaption>
      <div className={cut ? "aui-fades-out" : undefined}>
        <DocumentText lines={cut ?? lines} set={set} />
      </div>
      {cut && (
        <p aria-hidden="true" className="mt-1 text-aui-muted text-aui-xs">
          {lines.length > 1 ? `Show all ${lines.length} lines` : "Show all"}
        </p>
      )}
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetPanel
          aria-describedby={undefined}
          className="sm:max-w-2xl"
          onCloseAutoFocus={(event) => {
            event.preventDefault();
            opener.current?.focus({ preventScroll: true });
          }}
        >
          <SheetBar>
            <SheetTitle className="min-w-0 flex-1 text-aui-sm [overflow-wrap:anywhere]">
              <DocumentName name={name} />
            </SheetTitle>
            <CopyButton text={text} label={`Copy ${name}`} />
          </SheetBar>
          <SheetBody>
            <DocumentText lines={lines} set={set} />
          </SheetBody>
        </SheetPanel>
      </Sheet>
    </figure>
  );
}
