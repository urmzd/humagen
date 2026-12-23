import { importDrift, importFacts } from "@humagen/adapter/imported";
import { defaultCopy } from "@humagen/components";
import { Inspector } from "@humagen/web";
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { api, coworking, type Thread } from "./api.ts";
import { agentShown } from "./branding.ts";
import { Reference } from "./cards.tsx";
import { href } from "./route.ts";
import { AgentMark, field, Label, Problem, primary, textAction } from "./ui.tsx";

const words = defaultCopy.forking;
const sided = defaultCopy.sideThread;
const imported = defaultCopy.continueImport;

/** One passive turn of a conversation's carried-over history, as a fork and a continuation show it. */
interface ContextTurn {
  key: string;
  /** A person's turn sits on the right, as the reader's own messages do. */
  person: boolean;
  mark?: ReactNode;
  label: string;
  at?: string;
  text: string;
  cut?: boolean;
}

/** The read-only turns a conversation carries from where it came from. */
function ContextTurns({ turns }: { turns: ContextTurn[] }) {
  return (
    <ol className="divide-aui-border divide-y">
      {turns.map((turn) => (
        <li
          key={turn.key}
          className={`min-w-0 py-3 ${turn.person ? "ml-auto w-fit max-w-[85%] rounded-aui-lg bg-aui-hover px-3" : ""}`}
        >
          <div className="flex flex-wrap items-center gap-2 text-aui-xs text-aui-muted">
            {turn.mark}
            <span>{turn.label}</span>
            {turn.at && <time dateTime={turn.at}>{when(turn.at)}</time>}
            {turn.cut && <span>{imported.turnCut}</span>}
          </div>
          <p className="mt-2 whitespace-pre-wrap break-words pr-1 text-aui-sm">{turn.text}</p>
        </li>
      ))}
    </ol>
  );
}

export function ForkContext({ thread }: { thread: Thread }) {
  if (!thread.fork) return null;
  const side = !!thread.session?.side;
  const cut = thread.fork.cut ?? 0;
  return (
    <section className="flex min-w-0 flex-col gap-1">
      {/* One line: what this is, and the way back to where it came from. */}
      <div className="flex min-w-0 items-center justify-between gap-4 pr-1">
        <h3 className="min-w-0 truncate text-aui-sm font-medium">
          {side ? sided.only : thread.read_only ? words.archive : words.context}
        </h3>
        <a
          className={`${textAction} inline-flex min-h-6 shrink-0 items-center`}
          href={href({ page: "conversation", id: thread.fork.source_thread })}
        >
          {side ? sided.from : words.parent}
        </a>
      </div>
      <p className="text-aui-xs text-aui-muted">
        {side ? sided.seeded : "Saved context through the selected message. Replies continue here."}
        {side && cut > 0 && ` ${sided.cut(cut)}`}
      </p>
      <ContextTurns
        turns={thread.fork.context.map((turn, index) => ({
          key: `${index}:${turn.at}`,
          person: turn.kind === "person",
          mark: turn.kind === "agent" ? <AgentMark name={turn.by} size={14} /> : undefined,
          label: turn.name || (turn.kind === "agent" ? agentShown(turn.by) : turn.by),
          at: turn.at,
          text: turn.text,
        }))}
      />
    </section>
  );
}

/** An instant as a reader's short local date and time. */
const when = (iso: string) =>
  new Date(iso).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });

/**
 * Where a conversation continued from an imported one came from: the source
 * and the document, what was carried over of it and what was not, when it
 * ran in its tool, and whether the document has changed since. Its turns are
 * the fork's read-only rendering, each named as imported from the tool.
 */
export function ImportContext({ thread, autoFocus }: { thread: Thread; autoFocus?: boolean }) {
  const origin = thread.import;
  const heading = useRef<HTMLHeadingElement>(null);
  const headingId = useId();
  const [drift, setDrift] = useState<"same" | "changed" | "gone" | null>(null);
  const source = origin?.source;
  const document = origin?.document;
  const digest = origin?.document_digest;
  useEffect(() => {
    if (!source || !document || !digest) return;
    let live = true;
    setDrift(null);
    api
      .documents(source)
      .then((listed) => {
        if (live) setDrift(importDrift({ document, document_digest: digest }, listed));
      })
      // A listing that cannot be read says nothing either way.
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [source, document, digest]);
  useEffect(() => {
    if (autoFocus && origin) heading.current?.focus();
  }, [autoFocus, origin]);
  if (!origin) return null;
  const tool = origin.tool ? imported.tools[origin.tool] : undefined;
  const facts = importFacts(origin);
  const sourcePage = href({ page: "context", source: origin.source });
  const fact = "min-w-0";
  return (
    <section aria-labelledby={headingId} className="flex min-w-0 flex-col gap-3">
      <h3
        id={headingId}
        ref={heading}
        tabIndex={-1}
        className="text-aui-sm font-medium outline-none focus-visible:outline-2 focus-visible:outline-aui-accent"
      >
        {tool ? imported.heading(tool) : imported.headingUnknown}
      </h3>
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        <Reference kind="corpus" label={origin.source} href={sourcePage} />
        <Reference kind="file" label={origin.title} href={sourcePage} title={origin.uri} />
      </div>
      <ul
        aria-label={imported.facts}
        className="flex flex-wrap gap-x-4 gap-y-1 text-aui-xs text-aui-muted tabular-nums"
      >
        <li className={fact}>{imported.sent(facts.sent, facts.kept)}</li>
        {facts.known ? (
          <li className={fact}>{imported.mainPath}</li>
        ) : (
          <>
            <li className={fact}>{imported.oneBlock}</li>
            <li className={fact}>{imported.speakersUnknown}</li>
          </>
        )}
        {facts.shortened > 0 && <li className={fact}>{imported.shortened(facts.shortened)}</li>}
        {facts.branches !== undefined && facts.branches > 0 && (
          <li className={fact}>{imported.branches(facts.branches)}</li>
        )}
        {facts.files !== undefined && facts.files > 0 && (
          <li className={fact}>{imported.files(facts.files)}</li>
        )}
        {facts.importLeftOut === undefined ? (
          <li className={fact}>{imported.importUnknown}</li>
        ) : (
          facts.importLeftOut > 0 && (
            <li className={fact}>{imported.importLeftOut(facts.importLeftOut)}</li>
          )
        )}
        {facts.importShortened !== undefined && facts.importShortened > 0 && (
          <li className={fact}>{imported.importShortened(facts.importShortened)}</li>
        )}
      </ul>
      <p className="flex flex-wrap gap-x-4 gap-y-1 text-aui-xs text-aui-muted">
        {origin.started_at && (
          <span>
            {imported.started} <time dateTime={origin.started_at}>{when(origin.started_at)}</time>
          </span>
        )}
        {origin.ended_at && (
          <span>
            {imported.ended} <time dateTime={origin.ended_at}>{when(origin.ended_at)}</time>
          </span>
        )}
        <span title={origin.document_digest}>
          {imported.revision(origin.document_digest.slice(0, 12))}
        </span>
      </p>
      {drift === "changed" && <p className="text-aui-sm text-aui-fg">{imported.changedSince}</p>}
      {drift === "gone" && <p className="text-aui-sm text-aui-fg">{imported.goneSince}</p>}
      <ContextTurns
        turns={origin.context.map((turn, index) => ({
          key: `${index}:${turn.at ?? ""}`,
          person: turn.speaker === "user",
          label: tool
            ? imported.speaker(imported.speakers[turn.speaker], tool)
            : imported.speakers[turn.speaker],
          at: turn.at,
          text: turn.text,
          cut: turn.cut,
        }))}
      />
    </section>
  );
}

/** What a branch gives back to where it came from, in words its owner wrote or reviewed. */
export function BringBackForm({
  thread,
  run,
  text: initial,
  onPosted,
}: {
  thread: Thread;
  run: string;
  text: string;
  onPosted: () => void;
}) {
  const side = !!thread.session?.side;
  // Publication starts blank. The owner decides what leaves the private thread.
  const [text, setText] = useState(side ? "" : initial);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  return (
    <form
      className="flex min-w-0 flex-col gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        setSaving(true);
        setProblem(null);
        coworking
          .bringBack(thread.id, { run, text })
          .then(onPosted)
          .catch((error: unknown) =>
            setProblem(error instanceof Error ? error.message : words.bringFailed),
          )
          .finally(() => setSaving(false));
      }}
    >
      <p className="text-aui-sm text-aui-muted">{side ? sided.postHint : words.bringHint}</p>
      <Label text={words.result}>
        <textarea
          className={`${field} min-h-64`}
          value={text}
          maxLength={7600}
          onChange={(event) => setText(event.target.value)}
        />
      </Label>
      <Problem message={problem} />
      <button type="submit" className={primary} disabled={saving || !text.trim()}>
        {side ? sided.postBack : words.bringBack}
      </button>
    </form>
  );
}

export function BringBackResult({
  onClose,
  open = true,
  ...form
}: {
  open?: boolean;
  thread: Thread;
  run: string;
  text: string;
  onClose: () => void;
  onPosted: () => void;
}) {
  return (
    <Inspector
      open={open}
      title={form.thread.session?.side ? sided.postBack : words.bringBack}
      onClose={onClose}
    >
      <BringBackForm {...form} />
    </Inspector>
  );
}
