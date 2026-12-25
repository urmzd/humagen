import type { TaskStatus } from "@humagen/core";
import type { PrimitiveProps } from "@humagen/primitives";
import { useEffect, useRef, useState } from "react";
import { CodeText } from "./CodeText";
import { languageOf, lineTokens, useHighlight } from "./highlight";
import {
  BanIcon,
  CheckCircleIcon,
  CircleIcon,
  CopyIcon,
  FileIcon,
  HourglassIcon,
  Spinner,
  TerminalIcon,
  XCircleIcon,
} from "./icons";

/**
 * Copy to clipboard. The control itself never changes: same icon, same label,
 * same width. A short note appears beside it and is announced, then goes.
 */
export function CopyButton({
  text,
  label = "Copy",
  tone = "page",
  note = "before",
}: {
  text: string;
  label?: string;
  tone?: "page" | "terminal";
  /** Where the note appears: before the button (at a right edge) or above it (in a toolbar). */
  note?: "before" | "above";
}) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setState("copied");
    } catch {
      setState("failed");
    }
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => setState("idle"), 1600);
  };
  const colors =
    tone === "terminal"
      ? "text-aui-term-muted hover:bg-aui-term-border hover:text-aui-term-fg"
      : "text-aui-muted hover:bg-aui-hover hover:text-aui-fg";
  const place =
    note === "above"
      ? "bottom-full left-1/2 mb-1 -translate-x-1/2"
      : "top-1/2 right-full mr-1 -translate-y-1/2";
  return (
    <span className="relative inline-flex">
      <button
        type="button"
        onClick={copy}
        aria-label={label}
        title={label}
        className={`inline-flex size-8 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui-sm text-aui-xs transition-colors focus-visible:outline-2 focus-visible:outline-aui-accent ${colors}`}
      >
        <CopyIcon size={16} />
      </button>
      {/* Always in the tree so the announcement is heard; out of flow so nothing shifts. */}
      <output className={`pointer-events-none absolute z-10 ${place}`}>
        {state !== "idle" && (
          <span
            className={`aui-pop-in block whitespace-nowrap rounded-aui-sm border border-aui-border bg-aui-bg px-1.5 py-0.5 text-aui-2xs shadow-sm ${state === "failed" ? "text-aui-bad" : "text-aui-fg"}`}
          >
            {state === "copied" ? "Copied" : "Couldn't copy"}
          </span>
        )}
      </output>
    </span>
  );
}

const COLLAPSED_LINES = 16;
/** Characters a folded value to read keeps (`wrap`): its lines wrap, so a long line is long too. */
const COLLAPSED_CHARS = 1200;

/**
 * The lines shown while folded, or null when nothing is folded. Code folds by
 * its lines. A value to read folds by its length as well, and a line cut short
 * ends in an ellipsis, so the cut is plain where it is made.
 */
export function foldedLines(
  lines: string[],
  wrap: boolean,
  keep = { lines: COLLAPSED_LINES, chars: COLLAPSED_CHARS },
): string[] | null {
  const byLines = lines.length > keep.lines + 4;
  const head = byLines ? lines.slice(0, keep.lines) : lines;
  const chars = head.reduce((n, l) => n + l.length + 1, 0);
  if (!wrap || chars <= keep.chars + 240) return byLines ? head : null;
  let room = keep.chars;
  const out: string[] = [];
  for (const line of head) {
    if (line.length > room) {
      out.push(`${line.slice(0, room).trimEnd()}…`);
      break;
    }
    out.push(line);
    room -= line.length + 1;
  }
  return out;
}

/** Code with a file/language header, syntax colour, copy, and a fold for long excerpts. */
export function CodeBlock({
  text,
  language,
  title,
  wrap = false,
}: PrimitiveProps["Code"] & {
  /**
   * A value to read, not a file (a long field's block): long lines wrap, the
   * title is a label with no file's icon, and a long text folds by its length
   * as well as its lines.
   */
  wrap?: boolean;
}) {
  const body = text.replace(/\n$/, "");
  const lines = body.split("\n");
  const [expanded, setExpanded] = useState(false);
  const folded = foldedLines(lines, wrap);
  // A value to read is words, not code. A fence says its language; a file's name says its own.
  const colours = useHighlight(body, wrap ? undefined : languageOf(language) ? language : title);
  const shown = folded && !expanded ? folded : lines;
  return (
    <figure
      data-aui="code"
      className="not-prose my-0 min-w-0 overflow-hidden rounded-aui border border-aui-border bg-aui-code"
    >
      <figcaption className="flex h-8 items-center gap-2 border-aui-border border-b bg-aui-surface pr-1.5 pl-3 text-aui-xs">
        {title ? (
          <>
            {/* A value to read is titled by its label, not a file. */}
            {!wrap && <FileIcon size={13} className="text-aui-muted" />}
            <span className="min-w-0 truncate font-aui-mono text-aui-fg" title={title}>
              {title}
            </span>
          </>
        ) : null}
        {language && (
          <span
            className={`${title ? "" : "-ml-0.5"} rounded-aui-sm bg-aui-subtle px-1.5 py-0.5 font-aui-mono text-aui-2xs text-aui-muted`}
          >
            {language}
          </span>
        )}
        <span className="ml-auto">
          <CopyButton text={text} label={title ? `Copy ${title}` : "Copy code"} />
        </span>
      </figcaption>
      <pre
        // biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be keyboard reachable
        tabIndex={0}
        className="overflow-x-auto px-0 py-2 font-aui-mono text-aui-xs leading-5 text-aui-fg outline-none focus-visible:ring-2 focus-visible:ring-aui-accent focus-visible:ring-inset"
      >
        <code className="grid">
          {shown.map((line, i) =>
            wrap ? (
              // biome-ignore lint/suspicious/noArrayIndexKey: lines are positional
              <span key={i} className="min-w-0 whitespace-pre-wrap break-words px-3">
                {line || " "}
              </span>
            ) : (
              // biome-ignore lint/suspicious/noArrayIndexKey: lines are positional
              <span key={i} className="flex">
                <span
                  aria-hidden
                  className="inline-block w-10 shrink-0 select-none pr-3 text-right text-aui-muted opacity-60"
                >
                  {i + 1}
                </span>
                <span className="whitespace-pre pr-4">
                  <CodeText text={line} tokens={lineTokens(colours, i, line)} />
                </span>
              </span>
            ),
          )}
        </code>
      </pre>
      {folded && (
        <button
          type="button"
          aria-expanded={expanded}
          onClick={() => setExpanded((e) => !e)}
          className="flex w-full items-center justify-center border-aui-border border-t bg-aui-surface py-1.5 text-aui-muted text-aui-xs transition-colors hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
        >
          {expanded
            ? "Show less"
            : lines.length > 1
              ? `Show all ${lines.length} lines`
              : "Show all"}
        </button>
      )}
    </figure>
  );
}

const TAIL = 12;

function terminalState(status: TaskStatus, exitCode?: number) {
  if (status === "error" || (exitCode !== undefined && exitCode !== 0)) {
    return { label: "Failed", icon: <XCircleIcon size={13} />, className: "text-aui-bad" };
  }
  if (status === "in_progress") {
    return { label: "Running", icon: <Spinner size={13} />, className: "text-aui-accent" };
  }
  if (status === "waiting") {
    return {
      label: "Waiting for approval",
      icon: <HourglassIcon size={13} />,
      className: "text-aui-accent/80",
    };
  }
  if (status === "denied") {
    return { label: "Not run", icon: <BanIcon size={13} />, className: "text-aui-term-muted" };
  }
  if (status === "pending") {
    return { label: "Queued", icon: <CircleIcon size={13} />, className: "text-aui-term-muted" };
  }
  return {
    label: exitCode === 0 ? "Passed" : "Done",
    icon: <CheckCircleIcon size={13} />,
    className: "text-aui-ok",
  };
}

function formatDuration(ms: number) {
  return ms < 1000
    ? `${ms}ms`
    : ms < 60_000
      ? `${(ms / 1000).toFixed(1)}s`
      : `${Math.round(ms / 60_000)}m`;
}

/** A command and its output. Shows the tail; earlier lines are one click away. */
export function Terminal({
  command,
  cwd,
  status,
  exitCode,
  durationMs,
  output,
}: PrimitiveProps["Terminal"]) {
  const lines = output ? output.replace(/\n$/, "").split("\n") : [];
  const hidden = Math.max(0, lines.length - TAIL);
  const [expanded, setExpanded] = useState(false);
  const shown = expanded ? lines : lines.slice(-TAIL);
  const state = terminalState(status, exitCode);
  const body = useRef<HTMLPreElement>(null);

  // Follow live output, the way a terminal does.
  // biome-ignore lint/correctness/useExhaustiveDependencies: scroll on every new chunk
  useEffect(() => {
    const el = body.current;
    if (el && status === "in_progress") el.scrollTop = el.scrollHeight;
  }, [output, status]);

  return (
    <figure
      data-aui="terminal"
      className="not-prose my-0 min-w-0 overflow-hidden rounded-aui border border-aui-border bg-aui-term text-aui-term-fg shadow-aui-sm"
    >
      <figcaption className="flex h-8 items-center gap-2 border-aui-term-border border-b pr-1.5 pl-3 text-aui-xs">
        <TerminalIcon size={13} className="text-aui-term-muted" />
        <span className={`inline-flex items-center gap-1.5 font-medium ${state.className}`}>
          {state.icon}
          {state.label}
        </span>
        {exitCode !== undefined && (
          <span className="font-aui-mono text-aui-term-muted">exit {exitCode}</span>
        )}
        {durationMs !== undefined && (
          <span className="text-aui-term-muted tabular-nums">{formatDuration(durationMs)}</span>
        )}
        {cwd && (
          <span className="ml-auto hidden min-w-0 truncate font-aui-mono text-aui-term-muted sm:block">
            {cwd}
          </span>
        )}
        <span className={cwd ? "" : "ml-auto"}>
          <CopyButton
            tone="terminal"
            text={output ? `$ ${command}\n${output}` : command}
            label="Copy command and output"
          />
        </span>
      </figcaption>
      {hidden > 0 && (
        <button
          type="button"
          aria-expanded={expanded}
          onClick={() => setExpanded((e) => !e)}
          className="flex w-full items-center gap-2 border-aui-term-border border-b px-3 py-1 text-left font-aui-mono text-aui-2xs text-aui-term-muted transition-colors hover:bg-aui-term-border hover:text-aui-term-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent"
        >
          {expanded ? "Show last lines only" : `… ${hidden} earlier lines`}
        </button>
      )}
      <pre
        ref={body}
        // biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be keyboard reachable
        tabIndex={0}
        aria-busy={status === "in_progress"}
        className="max-h-96 overflow-auto px-3 py-2.5 font-aui-mono text-aui-xs leading-5 outline-none focus-visible:ring-2 focus-visible:ring-aui-accent focus-visible:ring-inset"
      >
        <span className="select-none text-aui-accent">$ </span>
        <span className="font-semibold">{command}</span>
        {shown.length > 0 && "\n"}
        <span className="text-aui-term-fg/85">{shown.join("\n")}</span>
        {status === "in_progress" && (
          <span
            aria-hidden
            className="ml-0.5 inline-block h-3.5 w-1.5 animate-pulse bg-aui-term-fg/70 align-[-2px] motion-reduce:animate-none"
          />
        )}
      </pre>
    </figure>
  );
}
