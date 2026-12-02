import { defaultCopy } from "@humagen/components";
import { CheckIcon } from "@humagen/render-web";
import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import type {
  AgentSession,
  WhoAnswers,
  WhoAnswersMode,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError, call, type ThreadPage } from "./api.ts";
import { sessionPage } from "./sessionAdapter.ts";
import { AgentMark, MenuSeparator, Popover } from "./ui.tsx";

/** Who answers the conversation's untagged messages; "" is its default. */
const setWhoAnswers = (id: string, mode: WhoAnswersMode | "") =>
  call<{ who_answers?: WhoAnswersMode }>(
    "PUT",
    `/api/threads/${encodeURIComponent(id)}/who-answers`,
    {
      mode,
    },
  );

/** Hands a session to another agent from now on, recorded in its transcript. */
const handOffSession = (id: string, agent: string) =>
  call<AgentSession>("POST", `/api/sessions/${encodeURIComponent(id)}/handoff`, { agent }).then(
    sessionPage,
  );

/** Quiet text under the composer: no box, no fill, as every control there (AGENTS.md). */
const face =
  "inline-flex min-h-6 pointer-coarse:min-h-11 min-w-0 max-w-full items-center rounded-aui text-aui-xs text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-expanded:text-aui-fg";

const row =
  "flex min-h-11 w-full items-start gap-2.5 rounded-aui px-2.5 py-2 text-left outline-none hover:bg-aui-hover focus-visible:bg-aui-hover";

/**
 * Who answers a session's messages that tag no agent, as quiet text under the
 * composer (DES-093): "@lead answers", "Agents decide" or "Only when named".
 * It opens a menu of the three under a one-line question, each saying in one
 * line what happens; the default says it is one. Under them, a one-message
 * escape posts the next message only, and the text says so until it is sent;
 * and the session can be handed to another agent from then on, which the
 * transcript records. A tag always wins over all of it.
 */
export function WhoAnswersControl({
  thread,
  agent,
  who,
  agents,
  postOnly,
  onPostOnly,
  onHandedOff,
  canHandOff,
  canDecide,
}: {
  /** The reader may let the agents decide, which may start several runs a message: whoever started the session, or an owner of its project. */
  canDecide: boolean;
  thread: { id: string };
  /** The agent that answers the session now. */
  agent: string;
  /** Who answers, as the session was read. */
  who: WhoAnswers;
  /** The agents that may answer where the session is filed, to hand it to. */
  agents: { name: string }[] | null;
  /** The next message is posted only. */
  postOnly: boolean;
  onPostOnly: (on: boolean) => void;
  /** The session as it reads once handed off. */
  onHandedOff?: (page: ThreadPage) => void;
  /** The reader may hand the session off: whoever started it, or an owner of its project. */
  canHandOff: boolean;
}) {
  const words = defaultCopy.whoAnswers;
  const [mode, setMode] = useState<WhoAnswersMode>(who.mode);
  const [chosen, setChosen] = useState(who.chosen);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    setMode(who.mode);
    setChosen(who.chosen);
  }, [who.mode, who.chosen]);
  const said =
    mode === "agent" ? words.agent(agent) : mode === "decide" ? words.decide : words.named;
  const choose = (next: WhoAnswersMode) => {
    setProblem("");
    if (next === mode && chosen) return;
    // Only a named agent answers: a message posted only would change nothing.
    if (next === "named" && postOnly) onPostOnly(false);
    const was = { mode, chosen };
    setMode(next);
    setChosen(true);
    setWhoAnswers(thread.id, next).then(
      (t) => {
        if (t.who_answers) setMode(t.who_answers);
      },
      (e) => {
        setMode(was.mode);
        setChosen(was.chosen);
        setProblem(e instanceof ApiError && e.status === 403 ? e.message : words.failed);
      },
    );
  };
  const handOff = (to: string) => {
    setProblem("");
    setBusy(true);
    handOffSession(thread.id, to).then(
      (page) => {
        setBusy(false);
        onHandedOff?.(page);
      },
      (e) => {
        setBusy(false);
        setProblem(e instanceof ApiError && e.status < 500 ? e.message : words.handOffFailed);
      },
    );
  };
  const others = (agents ?? []).filter((a) => a.name !== agent);
  // The handoff list scrolls: while more agents are below, its foot fades.
  const list = useRef<HTMLDivElement>(null);
  const [more, setMore] = useState(false);
  const measure = () => setMore(!!list.current && fadesBelow(list.current));
  const options: { mode: WhoAnswersMode; name: string; hint: string }[] = [
    { mode: "agent", name: words.agentRow(agent), hint: words.agentHint },
    {
      mode: "decide",
      name: words.decideRow,
      hint: who.router ? words.decideHint : `${words.decideHint} ${words.decideSearch}`,
    },
    { mode: "named", name: words.namedRow, hint: words.namedHint },
  ];
  // Arrow keys, Home and End move through the rows; Escape or Tab closes the
  // menu and puts focus back on the control, as in every menu here.
  const keys = (close: () => void) => (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      e.stopPropagation();
      close();
      return;
    }
    const rows = [
      ...e.currentTarget.querySelectorAll<HTMLButtonElement>(
        '[role="menuitemradio"],[role="menuitemcheckbox"],[role="menuitem"]',
      ),
    ];
    const at = rows.indexOf(document.activeElement as HTMLButtonElement);
    const to =
      e.key === "ArrowDown"
        ? (at + 1) % rows.length
        : e.key === "ArrowUp"
          ? (at - 1 + rows.length) % rows.length
          : e.key === "Home"
            ? 0
            : e.key === "End"
              ? rows.length - 1
              : -1;
    if (to < 0) return;
    e.preventDefault();
    rows[to]?.focus();
  };
  return (
    <span className="inline-flex min-w-0 items-center gap-1" data-who-answers={mode}>
      <Popover
        popup="menu"
        up
        label={`${words.label}: ${postOnly ? words.postOnlyOn : said}`}
        className={face}
        button={<span className="truncate">{postOnly ? words.postOnlyOn : said}</span>}
      >
        {(close) => (
          <div
            role="menu"
            aria-label={words.label}
            onKeyDown={keys(close)}
            className="flex flex-col"
          >
            <p aria-hidden className="px-2.5 pt-1 pb-1.5 text-aui-xs text-aui-muted">
              {words.question}
            </p>
            {options.map((o) => {
              const on = o.mode === mode;
              const barred = o.mode === "decide" && !canDecide && !on;
              return (
                <button
                  key={o.mode}
                  type="button"
                  role="menuitemradio"
                  aria-checked={on}
                  aria-disabled={barred || undefined}
                  // biome-ignore lint/a11y/noAutofocus: an opened menu takes focus on its current row.
                  autoFocus={on}
                  data-who-option={o.mode}
                  onClick={() => {
                    if (barred) return;
                    close();
                    choose(o.mode);
                  }}
                  className={`${row} ${barred ? "cursor-default opacity-60 hover:bg-transparent" : ""}`}
                >
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="text-aui-sm text-aui-fg">{o.name}</span>
                    <span className="text-aui-xs text-aui-muted">{o.hint}</span>
                    {barred && (
                      <span className="text-aui-xs text-aui-muted">{words.decideNotYours}</span>
                    )}
                    {o.mode === who.default && (
                      <span className="text-aui-xs text-aui-muted">{words.byDefault}</span>
                    )}
                  </span>
                  <CheckIcon
                    size={16}
                    aria-hidden
                    className={`mt-0.5 shrink-0 text-aui-fg ${on ? "" : "invisible"}`}
                  />
                </button>
              );
            })}
            {mode !== "named" && (
              <>
                <MenuSeparator />
                <button
                  type="button"
                  role="menuitemcheckbox"
                  aria-checked={postOnly}
                  data-who-post-only=""
                  onClick={() => {
                    close();
                    onPostOnly(!postOnly);
                  }}
                  className={row}
                >
                  <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                    <span className="text-aui-sm text-aui-fg">{words.postOnly}</span>
                    <span className="text-aui-xs text-aui-muted">{words.postOnlyHint}</span>
                  </span>
                  <CheckIcon
                    size={16}
                    aria-hidden
                    className={`mt-0.5 shrink-0 text-aui-fg ${postOnly ? "" : "invisible"}`}
                  />
                </button>
              </>
            )}
            {canHandOff && (
              <>
                <MenuSeparator />
                <p className="px-2.5 pt-1 pb-1 text-aui-xs text-aui-muted">{words.handOff}</p>
                {others.length === 0 ? (
                  <p className="px-2.5 pb-1.5 text-aui-xs text-aui-muted">{words.handOffNone}</p>
                ) : (
                  <div
                    ref={(el) => {
                      list.current = el;
                      if (el) queueMicrotask(measure);
                    }}
                    onScroll={measure}
                    data-hand-list=""
                    data-more={more || undefined}
                    className={`flex max-h-56 flex-col overflow-y-auto [scrollbar-width:thin] ${more ? "[mask-image:linear-gradient(to_bottom,black_75%,transparent)]" : ""}`}
                  >
                    {others.map((a) => (
                      <button
                        key={a.name}
                        type="button"
                        role="menuitem"
                        disabled={busy}
                        data-hand-to={a.name}
                        onClick={() => {
                          close();
                          handOff(a.name);
                        }}
                        className={`${row} items-center`}
                      >
                        <AgentMark name={a.name} size={16} />
                        <span className="min-w-0 flex-1 truncate text-aui-sm text-aui-fg">
                          {words.handOffTo(a.name)}
                        </span>
                      </button>
                    ))}
                  </div>
                )}
              </>
            )}
          </div>
        )}
      </Popover>
      {problem && (
        <span role="alert" className="text-aui-2xs text-aui-bad">
          {problem}
        </span>
      )}
    </span>
  );
}

/**
 * A handoff in the transcript: one quiet line across the column, the person
 * who handed the session and the agent it went to, as an event, not a message.
 */
export function HandoffEvent({
  id,
  who,
  from,
  to,
}: {
  id: string;
  who: string;
  from: string;
  to: string;
}) {
  return (
    <div
      id={`message-${id}`}
      data-turn-id={id}
      data-handoff={to}
      role="note"
      className="flex items-center justify-center gap-2 py-1 text-aui-xs text-aui-muted"
    >
      <AgentMark name={to} size={16} />
      <span>{defaultCopy.whoAnswers.handedOff(who, from, to)}</span>
    </div>
  );
}

/**
 * A change of who answers in the transcript: one quiet line, as a handoff is,
 * naming the person who made it and the mode it is now.
 */
export function WhoAnswersEvent({
  id,
  who,
  to,
}: {
  id: string;
  who: string;
  from: string;
  to: string;
}) {
  return (
    <div
      id={`message-${id}`}
      data-turn-id={id}
      data-who-answers-change={to}
      role="note"
      className="flex items-center justify-center gap-2 py-1 text-aui-xs text-aui-muted"
    >
      <span>{defaultCopy.whoAnswers.changed(who, to)}</span>
    </div>
  );
}

/** What a message nothing answered, because it named no agent where one must be named, says under it. */
export function unansweredLine(m: { unanswered?: string }): string {
  return m.unanswered === "named" ? defaultCopy.whoAnswers.unanswered : "";
}

/**
 * The pick a message is sent with while Post Only is on: posted only, unless
 * it asks for a child session, which it keeps, and Post Only stays on for
 * the next message (`used` is false).
 */
export function postOnlyPick<P extends { agent?: string; fresh?: boolean; label?: string }>(
  postOnly: boolean,
  pick: P | undefined,
): { pick: P | { post_only: true } | undefined; used: boolean } {
  if (!postOnly || pick?.agent) return { pick, used: false };
  return { pick: { post_only: true }, used: true };
}

/** Whether a list that scrolls has more below what shows. */
export function fadesBelow(el: { scrollHeight: number; scrollTop: number; clientHeight: number }) {
  return el.scrollHeight - el.scrollTop - el.clientHeight > 4;
}
