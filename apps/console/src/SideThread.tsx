import { defaultCopy } from "@humagen/components";
import { type FormEvent, type ReactNode, useEffect, useId, useRef, useState } from "react";
import type { AgentSession } from "../../../packages/client/src/generated/types.ts";
import { ApiError, api, call, coworking, type Thread, type ThreadPage } from "./api.ts";
import { agentShown } from "./branding.ts";
import { ConversationAccess } from "./ConversationAccess.tsx";
import { BringBackForm } from "./ForkConversation.tsx";
import { type TurnSource, useMyWork } from "./myWork.tsx";
import { href } from "./route.ts";
import { sessionPage } from "./sessionAdapter.ts";
import { button, Empty, field, Problem, primary, SkeletonRows, textAction } from "./ui.tsx";

const words = defaultCopy.sideThread;

/** What the reader wrote in a side thread they have not started, by the turn it goes on from. */
const drafts = new Map<string, string>();
/** A side thread as its first message answered it, drawn at once instead of read again. */
const started = new Map<string, ThreadPage>();

/** What a side thread goes on from: a turn of the session on the page, or of an agent's own. */
function useSource(turn: string | undefined, session: string): TurnSource | undefined | null {
  const { source } = useMyWork();
  const here = turn ? source(turn) : undefined;
  const [work, setWork] = useState<TurnSource | null>();
  const known = !!here;
  useEffect(() => {
    if (!turn || known) return;
    let live = true;
    api.run(turn).then(
      (run) =>
        live &&
        setWork({
          by: "answer",
          name: run.agent,
          text: run.answer ?? "",
          session: run.thread ?? session,
        }),
      () => live && setWork(null),
    );
    return () => {
      live = false;
    };
  }, [turn, known, session]);
  return here ?? work;
}

/** "From Humagen's answer", as heads a side thread. */
function sourceLine(source: TurnSource | undefined | null, session: string): string {
  if (!source) return words.fromSession;
  if (source.by === "message")
    return source.name ? words.fromMessage(source.name) : words.fromYours;
  const agent = agentShown(source.name ?? "");
  return source.session === session ? words.fromAnswer(agent) : words.fromWork(agent);
}

function Heading({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1 border-b border-aui-border px-4 py-3">
      <h3 className="font-medium">{title}</h3>
      {children}
    </div>
  );
}

/**
 * A side thread before its first message: what it goes on from, and a box.
 * Nothing is made until the reader asks something.
 */
export function SideThreadDraft({
  turn,
  thread,
  onOpened,
}: {
  turn: string;
  /** The session on the page. */
  thread: string;
  onOpened: (id: string) => void;
}) {
  const { agent } = useMyWork();
  const source = useSource(turn, thread);
  const [text, setText] = useState(() => drafts.get(turn) ?? "");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const box = useRef<HTMLTextAreaElement>(null);
  const label = useId();
  useEffect(() => box.current?.focus(), []);
  if (source === undefined) return <SkeletonRows count={3} />;
  if (source === null)
    return (
      <div className="p-4">
        <Empty inline title={words.missing} />
      </div>
    );
  // In an agent's own work, a side thread is with that agent.
  const elsewhere = source.session !== thread;
  const who = agentShown(elsewhere ? (source.name ?? agent) : agent);
  const submit = (event?: FormEvent) => {
    event?.preventDefault();
    if (saving || !text.trim()) return;
    setSaving(true);
    setProblem(null);
    call<AgentSession>("POST", `/api/v1/sessions/${encodeURIComponent(source.session)}/side`, {
      through: turn,
      text,
    })
      .then((opened) => {
        drafts.delete(turn);
        started.set(opened.id, sessionPage(opened));
        onOpened(opened.id);
      })
      .catch((error: unknown) => {
        setProblem(error instanceof Error ? error.message : words.failed);
        setSaving(false);
      });
  };
  return (
    <div className="flex min-h-0 flex-1 flex-col" data-side-thread-draft={turn}>
      <Heading title={sourceLine(source, thread)}>
        <p className="line-clamp-3 whitespace-pre-wrap break-words text-aui-sm text-aui-muted">
          {source.text}
        </p>
      </Heading>
      <div className="aui-scroll min-h-0 flex-1 overflow-y-auto p-4">
        <p className="text-aui-sm text-aui-muted">{words.hint(who)}</p>
      </div>
      <form onSubmit={submit} className="flex flex-col gap-2 border-t border-aui-border px-4 py-3">
        <label htmlFor={label} className="font-medium text-aui-sm">
          {words.message(who)}
        </label>
        <textarea
          id={label}
          ref={box}
          className={`${field} min-h-20`}
          value={text}
          maxLength={8000}
          onChange={(event) => {
            setText(event.target.value);
            drafts.set(turn, event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
            event.preventDefault();
            submit();
          }}
        />
        <Problem message={problem} />
        <button type="submit" className={`${primary} self-end`} disabled={saving || !text.trim()}>
          {words.start}
        </button>
      </form>
    </div>
  );
}

/** An open side thread, beside the session it came from. */
export function SideThreadView({
  id,
  onAnother,
  onMissing,
}: {
  id: string;
  /** Opens a new one from the same turn. */
  onAnother: (turn: string) => void;
  onMissing: () => void;
}) {
  const work = useMyWork();
  const [page, setPage] = useState<ThreadPage | undefined>(() => started.get(id));
  const [thread, setThread] = useState<Thread>();
  const [problem, setProblem] = useState<string | null>(null);
  const [view, setView] = useState<"people" | { share: string }>();
  const [shared, setShared] = useState(false);
  useEffect(() => {
    if (started.delete(id)) return;
    let live = true;
    coworking.thread(id).then(
      (p) => live && setPage(p),
      (error) =>
        live &&
        setProblem(
          error instanceof ApiError && error.status !== 404 ? error.message : words.missing,
        ),
    );
    return () => {
      live = false;
    };
  }, [id]);
  const at = thread ?? page?.thread;
  const turn = at?.fork?.through;
  const from = at?.session?.parent ?? "";
  const source = useSource(turn, from);
  if (problem)
    return (
      <div className="p-4">
        <Empty
          inline
          title={problem}
          action={
            <button type="button" className={button} onClick={onMissing}>
              {defaultCopy.computers.dismiss}
            </button>
          }
        />
      </div>
    );
  if (!page || !at) return <SkeletonRows count={4} />;
  const readers = at.participants
    .filter((p) => p.kind === "person" && p.name !== at.created_by && !p.owner)
    .map((p) => p.name);
  const here = source && work.source(turn ?? "") ? source.session : "";
  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col" data-side-thread={id}>
      <Heading title={sourceLine(source, here)}>
        <p className="text-aui-sm text-aui-muted">
          {readers.length ? words.readers(readers) : words.alone}
        </p>
        <div className="flex flex-wrap items-center gap-x-2 max-sm:pl-0.5">
          {view ? (
            <button type="button" className={textAction} onClick={() => setView(undefined)}>
              {words.back}
            </button>
          ) : (
            <>
              <button type="button" className={textAction} onClick={() => setView("people")}>
                {words.people}
              </button>
              {turn && (
                <button type="button" className={textAction} onClick={() => onAnother(turn)}>
                  {words.another}
                </button>
              )}
              <a className={textAction} href={href({ page: "conversation", id })}>
                {words.page}
              </a>
            </>
          )}
        </div>
        {shared && (
          <p role="status" className="text-aui-sm">
            {words.shared}
          </p>
        )}
      </Heading>
      {view && (
        <div className="aui-scroll min-h-0 flex-1 overflow-y-auto p-4">
          {view === "people" ? (
            <ConversationAccess thread={at} onChanged={setThread} />
          ) : (
            <BringBackForm
              thread={at}
              run={view.share}
              text=""
              onPosted={() => {
                setView(undefined);
                setShared(true);
              }}
            />
          )}
        </div>
      )}
      {/* Kept while another view is over it, so what is typed in it stays. */}
      <div className={view ? "hidden" : "flex min-h-0 min-w-0 flex-1 flex-col"}>
        {work.room?.(page, (run) => {
          setShared(false);
          setView({ share: run });
        })}
      </div>
    </div>
  );
}
