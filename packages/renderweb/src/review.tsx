import type { Tone } from "@humagen/core";
import type { PrimitiveProps } from "@humagen/primitives";
import { createContext, useContext, useEffect, useId, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import { ActionContext, Button, DenseContext } from "./buttons";
import { Feedback } from "./feedback";
import { highlight, type TokenKind } from "./highlight";
import {
  AlertOctagonIcon,
  AlertTriangleIcon,
  CheckIcon,
  ChevronRightIcon,
  CopyIcon,
  ExternalLinkIcon,
  FileIcon,
  InfoIcon,
  ListChecksIcon,
} from "./icons";

const toneText: Record<Tone, string> = {
  ok: "text-aui-ok",
  warn: "text-aui-warn",
  bad: "text-aui-bad",
  info: "text-aui-info",
  neutral: "text-aui-muted",
};
const toneDot: Record<Tone, string> = {
  ok: "bg-aui-ok",
  warn: "bg-aui-warn",
  bad: "bg-aui-bad",
  info: "bg-aui-info",
  neutral: "bg-aui-muted",
};
const ToneIcon = ({ tone }: { tone: Tone }) =>
  tone === "bad" ? (
    <AlertOctagonIcon size={16} />
  ) : tone === "warn" ? (
    <AlertTriangleIcon size={16} />
  ) : (
    <InfoIcon size={16} />
  );

/** Model words: emphasis and code, nothing that links, embeds or lays out. */
function Words({ text }: { text: string }) {
  return (
    <ReactMarkdown
      components={{ p: ({ children }) => <>{children}</> }}
      allowedElements={["p", "strong", "em", "code", "del"]}
      unwrapDisallowed
    >
      {text}
    </ReactMarkdown>
  );
}

/** A finding's body: paragraphs, lists and code as the model wrote them, still nothing that links or embeds. */
function BodyWords({ text }: { text: string }) {
  return (
    <ReactMarkdown
      components={{
        pre: ({ children }) => (
          <pre className="overflow-x-auto rounded-aui bg-aui-code p-3 text-aui-xs">{children}</pre>
        ),
      }}
      allowedElements={["p", "strong", "em", "code", "del", "ul", "ol", "li", "pre", "blockquote"]}
      unwrapDisallowed
    >
      {text}
    </ReactMarkdown>
  );
}

/** A state, filled so it reads before the words around it: the same Pill the console draws. */
const tonePill: Record<Tone, string> = {
  ok: "text-aui-ok bg-[color-mix(in_oklab,var(--aui-ok)_14%,transparent)]",
  warn: "text-aui-warn bg-[color-mix(in_oklab,var(--aui-warn)_14%,transparent)]",
  bad: "text-aui-bad bg-[color-mix(in_oklab,var(--aui-bad)_14%,transparent)]",
  info: "text-aui-info bg-[color-mix(in_oklab,var(--aui-info)_14%,transparent)]",
  neutral: "text-aui-muted bg-aui-hover",
};

const link =
  "inline-flex min-h-6 items-center rounded-aui-sm underline decoration-aui-border underline-offset-2 hover:text-aui-fg hover:decoration-current focus-visible:outline-2 focus-visible:outline-aui-accent";

/** Copies the review's Markdown; the label stays put and a note says it worked. */
function CopyMarkdown({ label, done, text }: { label: string; done: string; text: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (timer.current) clearTimeout(timer.current);
    },
    [],
  );
  return (
    <span className="ml-auto inline-flex items-center gap-1.5">
      <output className="text-aui-2xs text-aui-muted">
        {state === "copied" ? done : state === "failed" ? "Couldn't copy" : ""}
      </output>
      <button
        type="button"
        title={label}
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(text);
            setState("copied");
          } catch {
            setState("failed");
          }
          if (timer.current) clearTimeout(timer.current);
          timer.current = setTimeout(() => setState("idle"), 1600);
        }}
        className="inline-flex min-h-8 min-w-8 items-center justify-center gap-1.5 rounded-aui-sm px-2 text-aui-xs text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
      >
        {state === "copied" ? <CheckIcon size={14} /> : <CopyIcon size={14} />}
        {/* On a phone the icon alone, so the header keeps one row; the words stay its name. */}
        <span className="sr-only sm:not-sr-only">{label}</span>
      </button>
    </span>
  );
}

type Finding = PrimitiveProps["Review"]["groups"][number]["findings"][number];
type Evidence = NonNullable<Finding["evidence"]>[number];
type CodeRef = NonNullable<Evidence["source"]["code"]>;

/** Lines of a file at a commit, as the host reads them: numbered from `first`. */
export interface SourceExcerpt {
  first: number;
  start: number;
  end: number;
  lines: string[];
  url: string;
}

/**
 * How the host reads the lines a review's evidence cites. Reading belongs to
 * the host (it calls its API); without one, evidence is a link to GitHub.
 */
export type SourceLoader = (ref: CodeRef) => Promise<SourceExcerpt>;
export const SourceContext = createContext<SourceLoader | null>(null);

const tokenClass: Record<TokenKind, string> = {
  plain: "",
  comment: "text-aui-muted italic",
  string: "text-aui-ok",
  number: "text-aui-warn",
  keyword: "text-aui-accent font-medium",
};

/** The cited lines in place: numbered, the cited ones marked, with a link to GitHub. */
function CodeExcerpt({
  id,
  code,
  load,
  labels,
}: {
  id: string;
  code: CodeRef;
  load: SourceLoader;
  labels: NonNullable<PrimitiveProps["Review"]["labels"]["source"]>;
}) {
  const [state, setState] = useState<
    { kind: "loading" } | { kind: "ready"; excerpt: SourceExcerpt } | { kind: "failed" }
  >({ kind: "loading" });
  // The card is drawn again as a turn changes; the lines are read once per place.
  const { repo, sha, path, start, end } = code;
  useEffect(() => {
    let live = true;
    load({ repo, sha, path, start, end }).then(
      (excerpt) => live && setState({ kind: "ready", excerpt }),
      () => live && setState({ kind: "failed" }),
    );
    return () => {
      live = false;
    };
  }, [load, repo, sha, path, start, end]);
  const github = `https://github.com/${code.repo}/blob/${code.sha}/${code.path}#L${code.start}${code.end !== code.start ? `-L${code.end}` : ""}`;
  return (
    <figure
      id={id}
      data-aui="source-excerpt"
      className="not-prose my-0 min-w-0 overflow-hidden rounded-aui border border-aui-border bg-aui-code"
    >
      <figcaption className="flex min-h-8 min-w-0 items-center gap-2 border-aui-border border-b bg-aui-surface pr-1 pl-3 text-aui-2xs">
        <span className="min-w-0 flex-1 truncate font-aui-mono text-aui-fg" title={code.path}>
          {code.path}
        </span>
        <a
          href={state.kind === "ready" ? state.excerpt.url : github}
          target="_blank"
          rel="noreferrer"
          className={`shrink-0 gap-1 px-1.5 text-aui-muted ${link}`}
        >
          {labels.open}
          <ExternalLinkIcon size={11} />
        </a>
      </figcaption>
      {state.kind === "loading" ? (
        <p className="px-3 py-2 text-aui-2xs text-aui-muted">{labels.loading}</p>
      ) : state.kind === "failed" ? (
        <output className="block px-3 py-2 text-aui-2xs text-aui-muted">{labels.failed}</output>
      ) : (
        <div className="max-h-80 overflow-auto">
          <table className="w-full border-collapse font-aui-mono text-aui-2xs leading-5">
            <tbody>
              {highlight(code.path, state.excerpt.lines).map((tokens, i) => {
                const n = state.excerpt.first + i;
                const cited = n >= state.excerpt.start && n <= state.excerpt.end;
                return (
                  <tr
                    key={n}
                    data-cited={cited || undefined}
                    className={cited ? "bg-aui-accent/10" : undefined}
                  >
                    <td
                      className={`select-none border-aui-border border-r px-2 text-right align-top tabular-nums ${cited ? "text-aui-fg" : "text-aui-muted"}`}
                    >
                      {n}
                    </td>
                    <td className="whitespace-pre px-3 align-top text-aui-fg">
                      {tokens.map((t, j) => (
                        // biome-ignore lint/suspicious/noArrayIndexKey: tokens of a fixed line
                        <span key={j} className={tokenClass[t.kind]}>
                          {t.text}
                        </span>
                      ))}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </figure>
  );
}

/**
 * One piece of evidence: what was observed and where. Lines at a commit open
 * in place when the host can read them; another link goes to its page; a
 * command reads as code.
 */
function EvidenceItem({
  evidence: e,
  labels,
}: {
  evidence: Evidence;
  labels: PrimitiveProps["Review"]["labels"];
}) {
  const load = useContext(SourceContext);
  const onAction = useContext(ActionContext);
  const [open, setOpen] = useState(false);
  const excerptId = useId();
  const code = e.source.code;
  const inPlace = code && load && labels.source;
  return (
    <>
      <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <span className="min-w-0 break-words">
          <Words text={e.observation} />
        </span>
        {e.source.action ? (
          // A link in the line it belongs to, so a finding has one button: what to ask next.
          <button
            type="button"
            onClick={() => e.source.action && onAction(e.source.action)}
            className={`${link} text-aui-fg`}
          >
            {e.source.label}
          </button>
        ) : inPlace ? (
          <button
            type="button"
            aria-expanded={open}
            aria-controls={open ? excerptId : undefined}
            aria-label={`${labels.source?.show} ${e.source.label}`}
            title={e.source.url}
            onClick={() => setOpen((o) => !o)}
            className="inline-flex min-h-6 min-w-0 max-w-full items-center gap-1 rounded-aui-sm border border-aui-border bg-aui-code px-1.5 font-aui-mono text-aui-2xs text-aui-fg hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
          >
            <ChevronRightIcon
              size={11}
              className={`shrink-0 text-aui-muted ${open ? "rotate-90" : ""}`}
            />
            <span className="min-w-0 truncate">{e.source.label}</span>
          </button>
        ) : e.source.url ? (
          <a
            href={e.source.url}
            target="_blank"
            rel="noreferrer"
            title={e.source.url}
            className={`min-w-0 max-w-full gap-1 font-aui-mono text-aui-2xs text-aui-fg ${link}`}
          >
            <span className="min-w-0 truncate">{e.source.label}</span>
            <ExternalLinkIcon size={11} className="shrink-0 text-aui-muted" />
          </a>
        ) : (
          <code className="min-w-0 break-all rounded-aui-sm bg-aui-code px-1 font-aui-mono text-aui-2xs text-aui-fg">
            {e.source.label}
          </code>
        )}
      </span>
      {inPlace && open && labels.source && (
        <CodeExcerpt id={excerptId} code={code} load={load} labels={labels.source} />
      )}
    </>
  );
}

function FindingItem({
  finding,
  tone,
  labels,
}: {
  finding: Finding;
  tone: Tone;
  labels: PrimitiveProps["Review"]["labels"];
}) {
  const titleId = useId();
  return (
    <li
      aria-labelledby={titleId}
      className="mx-3.5 flex min-w-0 flex-col gap-1.5 border-aui-border border-t py-3"
    >
      <p
        id={titleId}
        className="flex min-w-0 items-start gap-2 font-medium text-aui-fg text-aui-sm"
      >
        <span aria-hidden className={`mt-0.5 shrink-0 ${toneText[tone]}`}>
          <ToneIcon tone={tone} />
        </span>
        <span className="min-w-0 break-words">
          <Words text={finding.title} />
        </span>
      </p>
      {finding.foundBy && <p className="pl-6 text-aui-muted text-aui-xs">{finding.foundBy}</p>}
      <div className="flex min-w-0 flex-col gap-2 pl-6 text-aui-sm">
        {finding.body !== undefined && finding.location && <Place location={finding.location} />}
        {finding.body !== undefined ? (
          <>
            {finding.body.trim() && (
              <div className="flex max-w-[72ch] flex-col gap-2 break-words text-aui-fg/90 leading-relaxed [&_code]:font-aui-mono [&_code]:text-[max(0.85em,var(--text-aui-2xs))] [&_ol]:list-decimal [&_ol]:pl-5 [&_ul]:list-disc [&_ul]:pl-5">
                <BodyWords text={finding.body} />
              </div>
            )}
            {finding.suggestion && (
              <p className="max-w-[72ch] break-words text-aui-fg/90 leading-relaxed [&_code]:font-aui-mono [&_code]:text-[max(0.85em,var(--text-aui-2xs))]">
                <span className="font-medium text-aui-fg">{labels.suggestion}: </span>
                <Words text={finding.suggestion} />
              </p>
            )}
          </>
        ) : (
          finding.suggestion && (
            <p className="max-w-[72ch] break-words text-aui-fg/90 leading-relaxed [&_code]:font-aui-mono [&_code]:text-[max(0.85em,var(--text-aui-2xs))]">
              <span className="sr-only">{labels.suggestion}: </span>
              <Words text={finding.suggestion} />
            </p>
          )
        )}
        {finding.body === undefined &&
          finding.location &&
          (finding.location.url ? (
            <a href={finding.location.url} target="_blank" rel="noreferrer" className={link}>
              {finding.location.label}
            </a>
          ) : (
            <span className="font-aui-mono text-aui-xs">{finding.location.label}</span>
          ))}
        {finding.change !== undefined && (
          <pre className="overflow-x-auto rounded-aui bg-aui-code p-3 text-aui-xs">
            <code>{finding.change}</code>
          </pre>
        )}
        {!!finding.evidence?.length && (
          <ul aria-label={labels.evidence} className="flex min-w-0 flex-col gap-1.5">
            {finding.evidence.map((e, i) => (
              <li
                // Evidence has no id of its own; its place in the list is stable.
                // biome-ignore lint/suspicious/noArrayIndexKey: see above
                key={i}
                className="flex min-w-0 flex-col gap-1.5 text-aui-muted text-aui-xs [&_code]:font-aui-mono"
              >
                <EvidenceItem evidence={e} labels={labels} />
              </li>
            ))}
          </ul>
        )}
        {finding.feedback && <Feedback {...finding.feedback} />}
        {finding.followUp ? (
          <div className="flex">
            <DenseContext.Provider value>
              <Button
                label={finding.followUp.label}
                action={finding.followUp.action}
                accessibilityLabel={finding.followUp.accessibilityLabel}
              />
            </DenseContext.Provider>
          </div>
        ) : (
          finding.prompt && (
            <p className="text-aui-2xs text-aui-muted">
              {labels.followUpPrompt}: <code className="font-aui-mono">{finding.prompt}</code>
            </p>
          )
        )}
      </div>
    </li>
  );
}

/**
 * Where a finding is, as a reference: a file mark and `path:line`, opening
 * the line in the pull request's changed files when the review has one.
 */
function Place({ location }: { location: NonNullable<Finding["location"]> }) {
  const body = (
    <>
      <FileIcon size={12} className="shrink-0 text-aui-muted" />
      <span className="min-w-0 truncate">{location.label}</span>
    </>
  );
  const chip =
    "inline-flex min-h-6 min-w-0 max-w-full items-center gap-1.5 self-start rounded-aui-sm border border-aui-border px-1.5 font-aui-mono text-aui-2xs text-aui-fg";
  return location.url ? (
    <a
      href={location.url}
      target="_blank"
      rel="noreferrer"
      title={location.url}
      data-slot="review-place"
      className={`${chip} hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent`}
    >
      {body}
      <ExternalLinkIcon size={11} className="shrink-0 text-aui-muted" />
    </a>
  ) : (
    <span data-slot="review-place" className={chip}>
      {body}
    </span>
  );
}

/**
 * A structured review as one card: what was reviewed, the point, the counts,
 * the findings by severity with their evidence, then notes and related links.
 * A review still arriving shows what it has and holds still.
 */
export function Review(p: PrimitiveProps["Review"]) {
  const titleId = useId();
  const [expanded, setExpanded] = useState(false);
  const compact = !!p.pullRequest && !p.pending && p.groups.length > 0;
  const total = p.groups.reduce((n, g) => n + g.findings.length, 0);
  // What was found, not what was not: a zero says nothing the others do not.
  const counted = p.counts.filter((c) => c.count > 0);
  return (
    <section
      data-aui="review"
      data-pending={p.pending || undefined}
      aria-labelledby={titleId}
      className="flex min-w-0 flex-col overflow-hidden rounded-aui-lg border border-aui-border bg-aui-surface"
    >
      <header className="flex min-w-0 items-center gap-2 pt-2 pr-1.5 pl-3.5">
        <ListChecksIcon size={16} className="shrink-0 text-aui-muted" />
        <h3 id={titleId} className="min-w-0 break-words font-semibold text-aui-fg text-aui-sm">
          {p.title}
        </h3>
        {p.verdict && (
          <span
            data-slot="review-verdict"
            className={`inline-flex h-5 shrink-0 items-center rounded-full px-2 font-medium text-aui-2xs ${tonePill[p.verdict.tone]}`}
          >
            {p.verdict.label}
          </span>
        )}
        <span className="ml-auto flex min-h-8 shrink-0 items-center gap-1">
          {p.openReview && (
            <DenseContext.Provider value>
              <Button {...p.openReview} />
            </DenseContext.Provider>
          )}
          {p.copyMarkdown && !p.pending && <CopyMarkdown {...p.copyMarkdown} />}
        </span>
      </header>
      <div className="flex min-w-0 flex-col gap-2 pr-3.5 pb-3 pl-[2.375rem]">
        {p.pending && p.pendingLabel && (
          <p className="text-aui-muted text-aui-xs">{p.pendingLabel}</p>
        )}
        {p.summary && (
          <p className="max-w-[72ch] break-words text-aui-fg text-aui-sm leading-relaxed [&_code]:font-aui-mono [&_code]:text-[max(0.85em,var(--text-aui-2xs))]">
            <Words text={p.summary} />
          </p>
        )}
        {(counted.length > 0 || p.pullRequest || p.commit) && (
          <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-aui-muted text-aui-xs">
            {counted.length > 0 && (
              <ul
                aria-label={p.labels.severity}
                className="flex flex-wrap items-center gap-x-4 gap-y-1"
              >
                {counted.map((c) => (
                  <li
                    key={c.id}
                    className="inline-flex items-center gap-1.5 text-aui-fg tabular-nums"
                  >
                    <span aria-hidden className={`size-2 rounded-full ${toneDot[c.tone]}`} />
                    {c.label}
                  </li>
                ))}
              </ul>
            )}
            {p.pullRequest && (
              <a
                href={p.pullRequest.url}
                target="_blank"
                rel="noreferrer"
                className={`min-w-0 truncate ${link}`}
              >
                {p.pullRequest.label}
              </a>
            )}
            {p.commit &&
              (p.commit.url ? (
                <a
                  href={p.commit.url}
                  target="_blank"
                  rel="noreferrer"
                  className={`tabular-nums ${link}`}
                >
                  {p.commit.label}
                </a>
              ) : (
                <span className="tabular-nums">{p.commit.label}</span>
              ))}
          </div>
        )}
        {!p.pending && p.groups.length === 0 && (
          <p className="text-aui-muted text-aui-xs">{p.labels.noFindings}</p>
        )}
      </div>
      {compact && (
        <button
          type="button"
          aria-expanded={expanded}
          onClick={() => setExpanded((v) => !v)}
          className="flex min-h-10 items-center gap-2 border-t border-aui-border px-3.5 text-aui-sm hover:bg-aui-hover"
        >
          <ChevronRightIcon size={14} className={expanded ? "rotate-90" : ""} />
          {total} {total === 1 ? "finding" : "findings"}
        </button>
      )}
      {(!compact || expanded) &&
        p.groups.map((g) => (
          <section key={g.id} aria-label={g.label} className="flex min-w-0 flex-col">
            {/* With one kind of finding, its count and its shapes have said it. */}
            <h4
              className={
                p.groups.length === 1
                  ? "sr-only"
                  : "flex items-center gap-2 border-aui-border border-t px-3.5 pt-3 font-medium text-aui-muted text-aui-xs"
              }
            >
              {g.label}
              <span className="tabular-nums">{g.findings.length}</span>
            </h4>
            <ol className="flex min-w-0 flex-col">
              {g.findings.map((f, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: findings have no id; the report is fixed once parsed
                <FindingItem key={i} finding={f} tone={g.tone} labels={p.labels} />
              ))}
            </ol>
          </section>
        ))}
      {p.comments && p.comments.items.length > 0 && (
        <section
          aria-label={p.comments.label}
          className="mx-3.5 flex min-w-0 flex-col gap-1.5 border-aui-border border-t py-3"
        >
          <h4 className="font-medium text-aui-2xs text-aui-muted">{p.comments.label}</h4>
          <ul className="flex list-disc flex-col gap-1 pl-4 text-aui-muted text-aui-xs marker:text-aui-border [&_code]:font-aui-mono">
            {p.comments.items.map((c) => (
              <li key={c} className="break-words">
                <Words text={c} />
              </li>
            ))}
          </ul>
        </section>
      )}
      {p.related && p.related.items.length > 0 && (
        <nav
          aria-label={p.related.label}
          className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 border-aui-border border-t px-3.5 py-2.5 text-aui-xs"
        >
          <span className="font-medium text-aui-2xs text-aui-muted">{p.related.label}</span>
          {p.related.items.map((l) => (
            <a
              key={l.url}
              href={l.url}
              target="_blank"
              rel="noreferrer"
              className={`min-w-0 break-words text-aui-muted ${link}`}
            >
              {l.title}
            </a>
          ))}
        </nav>
      )}
    </section>
  );
}
