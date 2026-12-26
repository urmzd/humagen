import {
  AnswerText,
  type Copy,
  callOpen,
  DirectDecisionControls,
  defaultCopy,
  leftUnfinished,
  linkCitations,
  OpenInterrupts,
  reviewMarkdown,
  type TurnCapabilities,
  TurnView,
} from "@humagen/components";
import {
  ActionId,
  type ConnectionNeed,
  foldWork,
  formatTokens,
  formatUsd,
  graphOfResult,
  heldTry,
  type Interrupt,
  readLegacyReview,
  type Task,
  type Turn,
  toolFailed,
  type Usage,
  type Work,
} from "@humagen/core";
import {
  ActionContext,
  ActionsExtraContext,
  AtSignIcon,
  FeedbackPromptContext,
  GitHubIcon,
  GitHubRefKindsContext,
  GitHubRefWordsContext,
  githubRefKinds,
  type ItemActions,
  ItemActionsContext,
  ItemStopControl,
  type ItemStops,
  ItemStopsContext,
  OpenMark,
  Rating,
  RedirectIcon,
  RefreshIcon,
  RequestBubble,
  Shimmer,
  ShimmerVerb,
  SummaryMark,
  SuppressContext,
  THINKING_VERBS,
  TurnMetaContext,
  UsersIcon,
  useVerbSequence,
} from "@humagen/renderweb";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@humagen/renderweb/ui/dropdown-menu";
import {
  type ComponentType,
  type CSSProperties,
  createContext,
  Fragment,
  type ReactNode,
  useContext,
  useMemo,
  useRef,
  useState,
} from "react";
import { AgentChangeCards } from "./AgentChangeCard.tsx";
import { AgentInitials, AgentOrb, type OrbState, turnOrbState } from "./AgentOrb";
import { StopBanner } from "./Alerts";
import { MessageActionRow } from "./MessageActionRow";
import type { MoreChoice, MoreOffers } from "./MoreMenu";
import { Reasoning } from "./Reasoning";
import { calloutButton, StatusCallout, TurnCallout, turnCalloutState } from "./StatusCallout";
import { ToolSteps, toolView } from "./ToolViews";
import { TurnChanges } from "./TurnChanges";
import {
  type Block,
  Elapsed,
  failureLine,
  interleave,
  StepGroup,
  TryEndedContext,
} from "./WorkSteps";

function seconds(ms?: number) {
  if (ms === undefined) return null;
  const s = Math.round(ms / 1000);
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
}

/** Agent mark: its mascot, or the host's avatar, with a small orb while it works. */
export function AgentAvatar({ agent, state = "idle" }: { agent: Turn["agent"]; state?: OrbState }) {
  if (!agent.avatarUrl) return <AgentInitials name={agent.name} state={state} />;
  const live = state !== "idle" && state !== "done";
  return (
    <span aria-hidden className="relative flex size-7 shrink-0 items-center justify-center">
      <img src={agent.avatarUrl} alt="" className="size-7 rounded-full object-cover" />
      {live && (
        <AgentOrb state={state} size="xs" label="" className="absolute -right-0.5 -bottom-0.5" />
      )}
    </span>
  );
}

/** The words of every item's Stop, from the copy. */
export function stopWords(copy: Copy) {
  const d = copy.dock;
  return {
    stop: d.stop,
    stopping: d.stopping,
    stopped: d.stopped,
    stopLabel: d.stopLabel,
    stoppingLabel: d.stoppingLabel,
    stoppedLabel: d.stoppedLabel,
  };
}

/** How a host stops the run behind a mark. `pending` while the ledger has not recorded the end. */
export interface MarkStop {
  onStop: () => void;
  pending?: boolean;
  /** Why the last request did not take, said under the message. */
  problem?: string;
}

/**
 * When a message was sent, at the right end of its name's line, where a list
 * has its times too. A pointer shows it over the message. A touch screen
 * always does, unless the message right above has said the same time.
 */
export function NameTime({ above, children }: { above?: boolean; children: ReactNode }) {
  return (
    <span
      data-aui="message-time"
      className={`ml-auto shrink-0 pl-2 text-aui-2xs text-aui-muted opacity-0 transition-opacity group-hover/message:opacity-100 group-focus-within/message:opacity-100 motion-reduce:transition-none ${above ? "" : "pointer-coarse:opacity-100"}`}
    >
      {children}
    </span>
  );
}

const ENDED: readonly OrbState[] = ["done", "error", "stopped"];

/** Whether a mark can be stopped: the reader may, and what it stands for has not ended. */
const stoppable = (state: OrbState, stop: MarkStop | undefined): stop is MarkStop =>
  !!stop && (!ENDED.includes(state) || !!stop.pending);

/**
 * The mark of an agent that has not finished, as the way to stop it (DES-184).
 * A ring stands around it for as long as it can be stopped: the agent's own
 * color while it works, amber while it waits on a person, when the composer
 * offers no Stop. The ring never moves, and is gone once the run has ended.
 * Hover or keyboard focus turns the mark into a stop square. A touch shows
 * the square first and stops on the second tap. Drawn at 28px, or 24px where
 * the mark is a line's shape (`small`, which takes the 18px of the mark
 * alone), it takes 44 by 44px of a touch screen with the invisible margin
 * every control has there (DES-040); the name beside it leaves that clear.
 */
export function StoppableMark({
  agent,
  state,
  stop,
  small,
  children,
  copy = defaultCopy,
}: {
  copy?: Copy;
  agent: string;
  state: OrbState;
  /** Absent where the reader may not stop it, and once it has ended. */
  stop?: MarkStop;
  /** Around the 18px mark that starts a line. */
  small?: boolean;
  children: ReactNode;
}) {
  const [armed, setArmed] = useState(false);
  const touch = useRef(false);
  if (!stoppable(state, stop)) return <>{children}</>;
  const label = stop.pending
    ? copy.conversation.stoppingAgent(agent)
    : copy.conversation.stopAgent(agent);
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      disabled={stop.pending}
      data-armed={armed || undefined}
      onPointerDown={(e) => {
        touch.current = e.pointerType === "touch";
      }}
      onBlur={() => setArmed(false)}
      onClick={(e) => {
        // On a line that opens, stopping must not also open it.
        e.preventDefault();
        if (touch.current && !armed) return setArmed(true);
        setArmed(false);
        stop.onStop();
      }}
      className={`group/stop relative inline-flex shrink-0 items-center justify-center rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-aui-accent disabled:cursor-progress ${small ? "-m-[3px] size-6" : "size-7"}`}
    >
      <span
        aria-hidden
        data-aui="stop-ring"
        className={`pointer-events-none absolute rounded-full border-[1.5px] transition-colors duration-(--aui-dur) motion-reduce:transition-none ${small ? "inset-0" : "-inset-[3px]"} ${stop.pending ? "border-aui-border" : state === "waiting" ? "border-aui-warn" : "border-aui-accent/60 group-hover/stop:border-aui-accent"}`}
      />
      <span
        className={`flex items-center justify-center ${stop.pending ? "opacity-50" : "group-hover/stop:opacity-0 group-focus-visible/stop:opacity-0 group-data-[armed]/stop:opacity-0"}`}
      >
        {children}
      </span>
      {!stop.pending && (
        <span
          aria-hidden
          className="absolute inset-0 flex items-center justify-center rounded-full bg-aui-hover opacity-0 group-hover/stop:opacity-100 group-focus-visible/stop:opacity-100 group-data-[armed]/stop:opacity-100"
        >
          <span className={`rounded-[2px] bg-aui-fg ${small ? "size-2" : "size-2.5"}`} />
        </span>
      )}
    </button>
  );
}

// A finished turn needs no word: a still mark and its answer say it. Waiting on
// a person is the one amber the sidebar uses, never the agent's own color.
const dot: Record<Exclude<Turn["status"], "done">, string> = {
  queued: "bg-aui-muted",
  working: "bg-aui-accent",
  waiting: "bg-aui-warn",
  failed: "bg-aui-bad",
  stopped: "bg-aui-muted",
};

/** What the agent is doing right now, as a verb: the running task, else a thinking sequence. */
/** What a turn at work is doing now, in a few words that turn while it only thinks; null once it is not working. */
export function useTurnActivity(turn: Turn): string | null {
  // A run followed quietly shows its status, not motion.
  const busy = (turn.status === "working" || turn.status === "queued") && !turn.detached;
  const nothingYet = !turn.text && turn.tasks.length === 0;
  const verb = useVerbSequence(busy && nothingYet, THINKING_VERBS);
  if (!busy) return null;
  const running = [...turn.tasks].reverse().find((t) => t.status === "in_progress");
  if (running) return running.title;
  if (turn.status === "queued") return "Starting…";
  if (turn.text) return "Writing…";
  return verb;
}

/** When a message was sent and what an answer used, last in its menu. Nothing for what is not known. */
export function MessageFacts({
  at,
  usage,
  copy = defaultCopy,
}: {
  at?: string;
  usage?: Usage;
  copy?: Copy;
}) {
  const w = copy.conversation.facts;
  const count = (n?: number) => (n === undefined ? undefined : formatTokens(n));
  const sent = at ? new Date(at) : undefined;
  const rows: [string, string | undefined][] = [
    [w.sent, sent && Number.isFinite(sent.getTime()) ? sentTime.format(sent) : undefined],
    [w.model, usage?.model],
    // Unpriced models omit cost rather than show $0.00.
    [w.cost, usage?.costUsd === undefined ? undefined : formatUsd(usage.costUsd)],
    [w.took, seconds(usage?.latencyMs) ?? undefined],
    [
      w.tokens,
      usage &&
        copy.conversation.tokens(
          count(usage.inputTokens),
          count(usage.outputTokens),
          usage.cacheReadTokens ? count(usage.cacheReadTokens) : undefined,
        ),
    ],
  ];
  return (
    <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
      {rows.map(([k, v]) =>
        v ? (
          <div key={k} className="contents">
            <dt>{k}</dt>
            <dd className="m-0 min-w-0 truncate text-right text-aui-fg tabular-nums">{v}</dd>
          </div>
        ) : null,
      )}
    </dl>
  );
}

const sentTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });

/**
 * What an agent asked another, as its own words in the conversation: the
 * agent it turned to, tagged, and the whole of what it gave it. A long ask
 * shows its first lines and opens to the rest.
 */
function CallAsk({ task, copy }: { task: Task; copy: Copy }) {
  const [open, setOpen] = useState(false);
  const name = useContext(AgentNameContext)(task.subagent?.name ?? task.title);
  const asked = callPrompt(task) || callTitle(task);
  const long = asked.length > 320 || asked.split("\n").length > 4;
  return (
    <div data-aui="call-ask" className="flex min-w-0 flex-col items-start gap-1">
      <p
        className={`min-w-0 whitespace-pre-wrap break-words text-aui-base text-aui-fg ${long && !open ? "line-clamp-4" : ""}`}
      >
        <span className="font-medium text-aui-accent">@{name}</span>
        {asked ? ` ${asked}` : ""}
      </p>
      {long && (
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="min-h-6 rounded-aui text-aui-muted text-aui-xs hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
        >
          {open ? copy.conversation.askLess : copy.conversation.askMore}
        </button>
      )}
    </div>
  );
}

/** Who speaks next, where other agents spoke in between: the agent's mark and name, as on its first words. */
function Speaker({ agent }: { agent: Turn["agent"] }) {
  return (
    <p
      data-aui="speaker"
      className="aui-voice flex min-h-7 min-w-0 items-center gap-x-2 text-aui-sm"
    >
      <AgentAvatar agent={agent} />
      <span className="max-w-full break-words font-semibold text-aui-fg">
        {useContext(AgentNameContext)(agent.name)}
      </span>
    </p>
  );
}

/** What a call gave the other agent: the prompt in its arguments, else the arguments. */
export function callPrompt(task: Task): string {
  const raw = task.input?.trim() ?? "";
  if (!raw) return "";
  try {
    const args = JSON.parse(raw) as Record<string, unknown>;
    for (const key of [
      "brief",
      "task",
      "prompt",
      "message",
      "input",
      "text",
      "query",
      "instructions",
    ]) {
      const v = args[key];
      if (typeof v === "string" && v.trim()) return v.trim();
    }
    // A call in chat form: the text of its messages, in order.
    if (Array.isArray(args.messages)) {
      const said = (args.messages as { content?: unknown }[])
        .flatMap((m) =>
          typeof m.content === "string"
            ? [m.content]
            : Array.isArray(m.content)
              ? (m.content as { text?: unknown }[]).flatMap((c) =>
                  typeof c.text === "string" ? [c.text] : [],
                )
              : [],
        )
        .join("\n")
        .trim();
      if (said) return said;
    }
  } catch {
    // Not JSON: the arguments are the prompt.
  }
  return raw;
}

/** One line for a call: the title the caller gave it, else the first line of what it asked. */
export function callTitle(task: Task): string {
  try {
    const args = JSON.parse(task.input?.trim() || "{}") as Record<string, unknown>;
    if (typeof args.title === "string" && args.title.trim()) return args.title.trim();
  } catch {
    // Not JSON: the arguments are the prompt.
  }
  return callPrompt(task).split("\n", 1)[0] ?? "";
}

/**
 * A called agent's own thread, drawn where the call happened: what that agent
 * said and did, in its own order, under its own line. A run is several
 * threads, the caller's and each agent's it called, and a host that holds
 * them gives each call its thread here. Null, or a call with no thread yet,
 * leaves the call as one line.
 */
export const CallThreadContext = createContext<((task: Task) => ReactNode) | null>(null);
/** A compact call stays under the current speaker. Returning null preserves the full thread. */
export const InlineCallContext = createContext<((task: Task) => ReactNode) | null>(null);

/**
 * Inside a try held between tries, which has ended, and so has all it holds.
 * Only `HeldTry` with a place sets it. A turn whose run ended does not end
 * the threads of the agents it called: each is a run of its own, and a
 * delegated one works on after its caller, so its own status says.
 */
const HeldTryContext = createContext(false);

/**
 * The name people see for an agent, from the name it is known by: a host
 * that knows its agents' display names gives them here ("security-reviewer"
 * is shown "Security Reviewer"). The mark is still drawn from the name the
 * agent is known by, so a shown name never changes its face. Without a host,
 * an agent is shown by that name.
 */
export const AgentNameContext = createContext<(name: string) => string>((name) => name);

/**
 * A call this turn made to another agent, as one item where it happened:
 * the agent's mark, its name, where it stands and one line of what it was
 * asked. Its name shimmers while it works. The item opens the run it
 * started, with every step that run took (`ActionId.openRun`). A call that
 * started no run opens in place, to what it was asked and what came back.
 */
function AgentCall({
  task,
  caller,
  turnId,
  copy,
}: {
  task: Task;
  caller: string;
  turnId: string;
  copy: Copy;
}) {
  const onAction = useContext(ActionContext);
  const stops = useContext(ItemStopsContext);
  const turn = useContext(TurnMetaContext);
  const nameOf = useContext(AgentNameContext);
  const sub = task.subagent as NonNullable<Task["subagent"]>;
  const found = stops && turn ? stops.of({ kind: "subagent", turn, task }) : null;
  const stopped = Boolean(found?.stopped);
  // A call a try or turn that has ended left unfinished is not running, has
  // no result, and has no Stop. A call that handed work over is not left so
  // by its caller's ending: its run goes on, as its own thread says. Only a
  // held try ends everything it holds (HeldTryContext).
  const ended = useContext(TryEndedContext);
  const held = useContext(HeldTryContext);
  const unfinished = held ? ended && callOpen(task) : leftUnfinished(task, ended);
  const stop = unfinished && !stopped ? null : found;
  const live = task.status === "in_progress" && !stopped && !unfinished;
  const [open, setOpen] = useState(false);
  const retryCalls = useContext(RetryCallContext);
  // Asking again is in flight, or was accepted; a refusal makes Retry usable again.
  const [retry, setRetry] = useState<"idle" | "pending" | "sent">("idle");
  const failed = task.status === "error" && !stopped;
  const reason = failed ? (failureLine(task.output) ?? sub.summary) : undefined;
  const prompt = callPrompt(task);
  const call = prompt
    ? { turnId, agent: sub.name, text: prompt, ...(task.output ? { error: task.output } : {}) }
    : undefined;
  const canRetry = !!call && !!retryCalls && (retryCalls.allows?.(call) ?? true);
  const title = callTitle(task);
  const answer = task.status === "complete" ? task.output?.trim() : undefined;
  // A call someone stopped reads as stopped, calmly, not as a failure.
  const word = stopped
    ? undefined
    : unfinished
      ? copy.conversation.toolLine.noResult
      : copy.conversation.callStatus[task.status];
  const ms = sub.durationMs ?? task.durationMs;
  const tint =
    sub.hue === undefined
      ? {}
      : { "data-accent": "agent", style: { "--aui-accent-h": sub.hue } as CSSProperties };
  const runId = sub.runId;
  return (
    <div
      data-aui="agent-call"
      data-status={stopped ? "stopped" : task.status}
      className="min-w-0"
      {...tint}
    >
      <div
        className={`flex min-w-0 items-center gap-1 rounded-aui border border-aui-border ${stop && stops ? "pr-1" : ""}`}
      >
        <button
          type="button"
          {...(runId ? { "aria-haspopup": "dialog" as const } : { "aria-expanded": open })}
          onClick={() =>
            runId
              ? onAction({ id: ActionId.openRun, payload: { turnId, target: runId } })
              : setOpen(!open)
          }
          className="group/call flex min-w-0 flex-1 pointer-coarse:min-h-11 items-center gap-2 rounded-aui px-2.5 py-1.5 text-left text-aui-sm transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
        >
          <span className="sr-only">{copy.conversation.callAsked(caller)} </span>
          <AgentInitials name={sub.name} size={18} />
          <span className="shrink-0 font-medium text-aui-fg">
            {live ? <Shimmer>{nameOf(sub.name)}</Shimmer> : nameOf(sub.name)}
          </span>
          {word && (
            <span
              className={`shrink-0 text-aui-xs ${unfinished ? "text-aui-muted" : task.status === "error" || task.status === "denied" ? "text-aui-bad" : task.status === "waiting" ? "text-aui-warn" : "text-aui-accent"}`}
            >
              {word}
            </span>
          )}
          <span className="min-w-0 flex-1 truncate text-aui-xs text-aui-muted">{title}</span>
          {live && task.startedAt && (
            <span className="text-aui-2xs">
              <Elapsed since={task.startedAt} copy={copy} />
            </span>
          )}
          {!live && ms !== undefined && ms > 0 && (
            <span className="shrink-0 text-aui-2xs text-aui-muted tabular-nums">{seconds(ms)}</span>
          )}
          {!runId && <OpenMark open={open} />}
        </button>
        {stop && stops && <ItemStopControl stop={stop} words={stops.words} />}
      </div>
      {reason && (
        <div
          data-testid="call-failure"
          className="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1 px-2.5 pt-1.5 text-aui-xs"
        >
          <span className="min-w-0 flex-1 basis-60 text-aui-bad [overflow-wrap:anywhere]">
            {reason}
          </span>
          <span className="flex shrink-0 items-center gap-1">
            {canRetry && retryCalls && call && (
              <button
                type="button"
                disabled={retry !== "idle"}
                onClick={() => {
                  setRetry("pending");
                  retryCalls.ask(call).then(
                    () => setRetry("sent"),
                    () => setRetry("idle"),
                  );
                }}
                className={`${callAction} gap-1 text-aui-fg`}
              >
                <RefreshIcon size={12} aria-hidden />
                {retry === "idle"
                  ? copy.conversation.callFailure.retry
                  : retry === "pending"
                    ? copy.conversation.callFailure.retrying
                    : copy.conversation.callFailure.retried}
                <span className="sr-only"> {nameOf(sub.name)}</span>
              </button>
            )}
          </span>
        </div>
      )}
      {!runId && open && (
        <div className="flex min-w-0 flex-col gap-2 px-2.5 pt-2 pb-1">
          {prompt && (
            <p className="w-fit max-w-full whitespace-pre-wrap rounded-aui bg-aui-hover px-3 py-1.5 text-aui-sm text-aui-fg">
              {prompt}
            </p>
          )}
          {answer && <p className="whitespace-pre-wrap text-aui-sm text-aui-fg">{answer}</p>}
          {task.status === "error" && task.output ? (
            <pre className="m-0 max-h-64 overflow-auto whitespace-pre-wrap rounded-aui-sm bg-aui-hover px-2.5 py-1.5 font-mono text-aui-2xs text-aui-fg/85">
              {task.output}
            </pre>
          ) : (
            !answer && sub.summary && <p className="text-aui-xs text-aui-muted">{sub.summary}</p>
          )}
        </div>
      )}
    </div>
  );
}

const callAction =
  "inline-flex min-h-6 pointer-coarse:min-h-11 items-center rounded-aui-sm px-1.5 text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-60";

/** One delegated call to ask again: the turn it was made from, the agent, what it was asked, and why it failed. */
export interface RetryCall {
  turnId: string;
  agent: string;
  text: string;
  error?: string;
}

/**
 * How a host asks an agent again what a delegated call that failed asked it,
 * as the conversation's next message. `ask` settles when the host has posted,
 * or refused: a refusal leaves Retry ready to press again, and the host says
 * why. `allows` leaves Retry off a call the host could not post (one too long
 * for a message) and one that would only fail the same way. Without a host, or where a host provides `null` (another
 * person's answer), a failed call offers no Retry.
 */
export interface RetryCalls {
  ask: (call: RetryCall) => Promise<void>;
  allows?: (call: RetryCall) => boolean;
}

export const RetryCallContext = createContext<RetryCalls | null>(null);

/**
 * A connection the run needed and the person has not made, as a card under
 * the answer: what is missing, and Connect, which opens that connection.
 */
export const ConnectLinkContext = createContext<(provider: string) => string>(
  (provider) => `/settings/plugins/${encodeURIComponent(provider)}`,
);

/**
 * Work that went on without a connection it wanted: an amber callout each,
 * what was missing and Connect, which opens that connection.
 */
function ConnectCards({ needs, copy }: { needs: ConnectionNeed[]; copy: Copy }) {
  const link = useContext(ConnectLinkContext);
  const w = copy.conversation.connect;
  return (
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {needs.map((n) => (
        <li key={n.provider} data-testid="connect-card" data-provider={n.provider}>
          <StatusCallout
            tone="warn"
            mark={n.provider === "github" ? <GitHubIcon size={16} /> : <PlugIcon />}
            lead={w.title(n.name)}
            facts={[w.body(n.name)]}
            aside={
              <a href={link(n.provider)} className={calloutButton}>
                {w.action(n.name)}
              </a>
            }
          />
        </li>
      ))}
    </ul>
  );
}

function PlugIcon() {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width={14}
      height={14}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.75}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <path d="M9 2v6M15 2v6M6 8h12v4a6 6 0 0 1-12 0zM12 18v4" />
    </svg>
  );
}

/** The adapter's notice under an answer given at the agent's step limit. */
const STEP_LIMIT = "step-limit";

/** Copy and the rating. Everything else is in the row's one menu. */
function MessageActions({
  turn,
  copy,
  rate,
  regenerate,
  offers,
  marks,
  sentAt,
  onAsk,
  onRedirect,
}: {
  offers?: MoreOffers;
  marks?: ReactNode;
  sentAt?: string;
  onAsk?: () => void;
  onRedirect?: () => void;
  turn: Turn;
  copy: Copy;
  rate: boolean;
  regenerate: boolean;
}) {
  const onAction = useContext(ActionContext);
  const itemActions = useContext(ItemActionsContext);
  // A review copies as the Markdown its card offers, not as the JSON it came as.
  const review = readLegacyReview(turn.text);
  const text =
    review.kind === "review"
      ? reviewMarkdown(review.report, copy)
      : turn.text.replace(/\[\[[^\]]+\]\]/g, "").trim();
  const hostCopy = text ? (itemActions?.({ kind: "answer", turn }) ?? null) : null;
  const w = copy.conversation;
  const choices: MoreChoice[] = [
    ...(offers?.choices ?? []),
    ...(onAsk
      ? [{ label: w.askAgent(turn.agent.name), icon: <AtSignIcon size={16} />, onSelect: onAsk }]
      : []),
    ...(turn.outcome && onRedirect
      ? [{ label: w.redirect, icon: <RedirectIcon size={16} />, onSelect: onRedirect }]
      : []),
    ...(regenerate
      ? [
          {
            label: w.regenerate,
            icon: <RefreshIcon size={16} />,
            onSelect: () =>
              onAction({ id: ActionId.retry, payload: { turnId: turn.id, target: "regenerate" } }),
          },
        ]
      : []),
  ];
  return (
    <MessageActionRow
      text={text}
      copy={copy}
      copyLabel={w.copyAnswer}
      copyControl={hostCopy}
      marks={marks}
      offers={{
        // The row's own thumbs say Helpful, so its menu does not offer a second one.
        emojis: rate ? offers?.emojis?.filter((e) => e.emoji !== "👍") : offers?.emojis,
        choices,
        // A failure's own menu has its facts.
        foot:
          offers?.foot ??
          (!turn.failure && (sentAt || turn.usage) ? (
            <MessageFacts at={sentAt} usage={turn.usage} copy={copy} />
          ) : undefined),
      }}
    >
      {rate && (
        <Rating
          up={{ id: ActionId.feedback, payload: { turnId: turn.id, target: "up" } }}
          down={{ id: ActionId.feedback, payload: { turnId: turn.id, target: "down" } }}
          selected={turn.feedback}
          labels={{ up: copy.helpful, down: copy.notHelpful }}
          prompt={copy.feedbackPrompt}
        />
      )}
    </MessageActionRow>
  );
}

/**
 * An agent's name. Pressing it opens what can be done with that agent: ask it
 * again here, or talk to it on its own. With nothing to do it is plain text.
 */
function AgentName({ who, choices, copy }: { who: string; choices: MoreChoice[]; copy: Copy }) {
  if (!choices.length)
    return <span className="max-w-full break-words font-semibold text-aui-fg">{who}</span>;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        {/* At least 44px wide on a touch screen, so its invisible margin
            does not reach over the mark's Stop beside it (DES-040). */}
        <button
          type="button"
          data-agent-menu=""
          className="min-h-6 max-w-full break-words rounded-aui text-left font-semibold text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-w-11"
          title={copy.conversation.agentMenu(who)}
        >
          {who}
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" collisionPadding={12}>
        {choices.map((c) => (
          <DropdownMenuItem key={c.label} disabled={c.disabled} onSelect={c.onSelect}>
            {c.icon && (
              <span aria-hidden className="flex w-4 justify-center text-aui-muted">
                {c.icon}
              </span>
            )}
            {c.label}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * One agent turn in a web chat: the activity orb, name and live status in the
 * header, the reasoning trace, then the shared TurnView. Render inside a WebSurface.
 *
 * The header replaces the "Name: Status" context line TurnView emits for the
 * web, so the status is said once. Slack shows status as a reaction instead.
 * Finished turns get a compact action row (copy, regenerate, rate, usage).
 */
export function AgentMessage({
  turn,
  copy = defaultCopy,
  itemActions,
  feedbackPrompt = true,
  capabilities,
  onAskAgent,
  timestamp,
  timeAbove,
  sentAt,
  offers,
  marks,
  agentChoices,
  onRedirect,
  stop,
  itemStops,
  disclaimer = true,
  activity: sayActivity = true,
  coordinator = false,
  DelegateMark = AgentInitials,
  embedded = false,
  task,
  decisionAllowed,
  decisionProblem,
  hasExternalDecision = false,
}: {
  turn: Turn;
  /**
   * Each running item's own Stop, at the top of its row: a call to another
   * agent, a step, background work a step started. The agent's own Stop is
   * `stop`. Leave it out to inherit one from an `ItemStopsContext` further up.
   */
  itemStops?: ItemStops;
  /**
   * Say what the agent is doing beside its name while it works. A host that
   * says it in its prompt, for every thread at work, turns it off.
   */
  activity?: boolean;
  /** Stop the run from its mark while it works. Leave out where it cannot be stopped. */
  stop?: MarkStop;
  /**
   * Say the AI disclaimer under the answer. A host that says it once, under
   * its prompt bar, turns it off.
   */
  disclaimer?: boolean;
  copy?: Copy;
  /**
   * The host's own controls for each item this turn draws: every tool call,
   * every step another agent did, and the answer. Use it for a "Copy as" menu.
   * What it returns for the answer replaces the built-in Copy answer button;
   * return null there to keep the built-in one.
   * Leave it out to inherit one from an `ItemActionsContext` further up.
   */
  itemActions?: ItemActions;
  /**
   * Ask for an optional comment after a rating. On by default. The rating is
   * always sent on the click; turning this off only skips the question.
   */
  feedbackPrompt?: boolean;
  /**
   * What the host can act on. `feedback: false` hides the rating; `report: false` Report Issue;
   * `regenerate: false` Regenerate.
   */
  capabilities?: TurnCapabilities;
  /** When it was sent, at the end of the agent's name. A coordinator has no name there: its menu says it. */
  timestamp?: ReactNode;
  /** The message right above says the same time, so on a touch screen this one waits for a tap. */
  timeAbove?: boolean;
  /** The same moment as an instant, for the message's menu. */
  sentAt?: string;
  /** What the message's one menu holds besides what every answer has. */
  offers?: MoreOffers;
  /** What is true of the message already: reactions given, the reader's side thread from it. */
  marks?: ReactNode;
  /** What else can be done with the agent, under its name, such as a side thread with it. */
  agentChoices?: MoreChoice[];
  onRedirect?: () => void;
  onAskAgent?: () => void;
  /**
   * The stream alone, inside something that already names the agent and says
   * its state: a called agent's thread in another answer. No header, no
   * action row, and it is not a message of the conversation (the wave and
   * the keys that step through messages pass it by).
   */
  embedded?: boolean;
  /** The console’s default coordinator speaks directly in the conversation. */
  coordinator?: boolean;
  /** Use the host's per-agent colors in the delegation summary. */
  DelegateMark?: ComponentType<{ name: string; size: number }>;
  /**
   * What the agent was asked, in a few words, beside its name: an agent
   * another agent called says what it was called for.
   */
  task?: ReactNode;
  decisionAllowed?: (interrupt: Interrupt) => boolean;
  decisionProblem?: { question: string; message: ReactNode };
  hasExternalDecision?: boolean;
}) {
  const directDecisions = useContext(DirectDecisionControls);
  const extraActions = useContext(ActionsExtraContext);
  const final = turn.status === "done";
  const settledTurn = final || turn.status === "failed" || turn.status === "stopped";
  // A turn whose run has ended (done, failed or stopped) has ended its last
  // try too, and so has a called agent's thread in a held try. Its caller's
  // ending alone does not end it (HeldTryContext).
  const ended = useContext(HeldTryContext) || settledTurn;
  const pending = directDecisions
    ? turn.interrupts.filter((i) =>
        i.type === "approval" ? i.decision.kind === "pending" : i.answer.kind === "pending",
      )
    : [];
  const decisions = settledTurn
    ? []
    : pending.filter(
        (i) => (i.type === "approval" || !i.forOthers) && (decisionAllowed?.(i) ?? true),
      );
  const hasDecision = directDecisions && (decisions.length > 0 || hasExternalDecision);
  // A terminal event can reach the conversation before its last question closes.
  const hidden = settledTurn ? pending : decisions;
  const hiddenIds = new Set(hidden.map((i) => i.id));
  const problemByDecision =
    !settledTurn && decisionProblem && hiddenIds.has(decisionProblem.question);
  const keepTask = (t: Task) => !hiddenIds.has(t.questionId ?? t.interruptId ?? "");
  // Between tries, until the try under way speaks, the answer is still the
  // last failed try's: drawn where it was, quiet, and named as that try's.
  const held = heldTry(turn);
  const content = held?.turn ?? turn;
  const inlineTurn = hidden.length
    ? { ...content, interrupts: content.interrupts.filter((i) => !hiddenIds.has(i.id)) }
    : content;
  const inherited = useContext(ItemActionsContext);
  const inheritedStops = useContext(ItemStopsContext);
  const stops = itemStops ?? inheritedStops;
  const nameOf = useContext(AgentNameContext);
  const who = nameOf(turn.agent.name);
  const agentMenu: MoreChoice[] = [
    ...(agentChoices ?? []),
    ...(onAskAgent
      ? [
          {
            label: copy.conversation.askAgent(who),
            icon: <AtSignIcon size={16} />,
            onSelect: onAskAgent,
          },
        ]
      : []),
  ];
  const statusLine = `**${turn.agent.name}**: ${copy.status[turn.status]}`;
  const suppressed = useMemo(() => {
    const set = new Set([statusLine]);
    if (!disclaimer) set.add(turn.disclaimer ?? copy.disclaimer(turn.agent.name));
    if (final) set.add("block:feedback");
    if (turn.status === "stopped" && turn.stop) {
      set.add(copy.stopped);
      set.add(copy.stopPhase[turn.stop]);
      set.add("block:resume");
    }
    return set;
  }, [
    statusLine,
    final,
    turn.status,
    turn.stop,
    turn.disclaimer,
    turn.agent.name,
    disclaimer,
    copy,
  ]);
  // A number reads one way in the whole answer, and in the session when the host says more.
  const sessionKinds = useContext(GitHubRefKindsContext);
  const refKinds = useMemo(() => {
    const kinds = new Map(sessionKinds);
    for (const [label, kind] of githubRefKinds(content.text))
      if (kind === "pull" || !kinds.has(label)) kinds.set(label, kind);
    return kinds;
  }, [sessionKinds, content.text]);
  const inlineCall = useContext(InlineCallContext);
  const callThread = useContext(CallThreadContext);
  const doing = useTurnActivity(turn);
  const activity = sayActivity ? doing : null;
  const orb = turn.detached ? "idle" : turnOrbState(turn);
  const busy = turn.status === "working" || turn.status === "queued";
  const reasoningLive =
    busy && !turn.detached && !turn.text && !turn.tasks.some((t) => t.status !== "pending");
  // Thinking, steps, calls and words in the order they came; the last words
  // after every step are the answer, drawn with the rest of the turn.
  const { blocks, tail, rest } = useMemo(
    () => interleave(content.text, content.tasks, content.thoughts),
    [content.text, content.tasks, content.thoughts],
  );
  const lastThought = turn.thoughts?.[turn.thoughts.length - 1];
  const thinkingNow =
    !held &&
    busy &&
    !turn.detached &&
    lastThought?.at === turn.text.length &&
    lastThought.after === turn.tasks.length;
  // A review's Ask Follow-up writes in the composer, which a host that may ask this agent has.
  const followUp = capabilities?.followUp ?? onAskAgent !== undefined;
  const block = (b: Block) =>
    b.kind === "text" ? (
      <AnswerText
        key={b.key}
        turnId={turn.id}
        agent={turn.agent.name}
        text={b.text}
        markdown={linkCitations(b.text, turn.citations)}
        pullRequestHint={turn.source?.url}
        followUp={followUp}
        copy={copy}
      />
    ) : b.kind === "thought" ? (
      <Reasoning key={b.key} text={b.text} streaming={thinkingNow && b.last} />
    ) : b.kind === "tools" ? (
      <ToolSteps key={b.key} turn={inlineTurn} tasks={b.tasks} copy={copy} />
    ) : (
      // Where the host does not hold the agent's own thread: the call as one line.
      <AgentCall key={b.key} task={b.task} caller={turn.agent.name} turnId={turn.id} copy={copy} />
    );

  // What folds into the line of work around it. What asks a person for
  // something, or is drawn as a card or a picture, stands on its own, and so
  // does an agent that answers as a message.
  const folds = (b: Block) =>
    b.kind === "tools"
      ? !b.tasks.some(
          (t) =>
            t.status === "waiting" ||
            t.interruptId !== undefined ||
            toolView(t) !== undefined ||
            (!toolFailed(t) && graphOfResult(t.output) !== null),
        )
      : b.kind === "call"
        ? inlineCall?.(b.task) != null
        : true;

  // The turn as a conversation between the agents in it. Where this agent
  // turns to others, what it asked each is its own words, and each agent
  // answers as a message of its own. Calls next to each other are asked
  // first, all of them, then answered. The agent is named again when it
  // speaks after the others, so every word has its speaker.
  const chat = (
    all: Block[],
    handed: boolean,
    keepLast = false,
  ): { nodes: ReactNode[]; handed: boolean } => {
    const list = foldWork(
      all.flatMap((b): Block[] => {
        if (b.kind !== "tools") return [b];
        const tasks = b.tasks.filter(keepTask);
        return tasks.length > 0 ? [{ ...b, tasks }] : [];
      }),
      { folds, keepLast },
    );
    const nodes: ReactNode[] = [];
    let after = handed;
    const threadOf = (b: Block | Work | undefined) =>
      b?.kind === "call" ? (callThread?.(b.task) ?? undefined) : undefined;
    for (let i = 0; i < list.length; i++) {
      const b = list[i] as Block | Work;
      const inline = b.kind === "call" ? inlineCall?.(b.task) : null;
      if (after && !coordinator)
        nodes.push(<Speaker key={`speaker-${b.key}`} agent={turn.agent} />);
      after = false;
      if (b.kind === "work") {
        nodes.push(
          <StepGroup
            key={b.key}
            turn={inlineTurn}
            tasks={b.items.flatMap((s) => (s.kind === "tools" ? s.tasks : []))}
            work={{
              items: b.items,
              thinking: thinkingNow && b.items.some((s) => s.kind === "thought" && s.last),
              call: (task) => inlineCall?.(task),
              nameOf,
            }}
            copy={copy}
          />,
        );
        continue;
      }
      if (inline != null && b.kind === "call") {
        // Only group adjacent, ordinary calls. A question, error or handoff
        // stays visible in its original position in the conversation.
        const calls = [{ task: b.task, view: inline }];
        while (coordinator) {
          const next = list[i + 1];
          if (next?.kind !== "call") break;
          const view = inlineCall?.(next.task);
          if (view == null) break;
          calls.push({ task: next.task, view });
          i++;
        }
        if (calls.length === 1) {
          nodes.push(<Fragment key={b.key}>{inline}</Fragment>);
          continue;
        }
        const agents = [...new Set(calls.map(({ task }) => task.subagent?.name ?? task.title))];
        const live =
          !ended &&
          calls.some(({ task }) => task.status === "in_progress" || task.status === "pending");
        nodes.push(
          <details key={b.key} className="aui-marked group/delegates text-aui-muted text-aui-sm">
            <summary className="flex w-fit min-h-7 max-w-full cursor-pointer list-none items-center gap-2 rounded-aui hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden">
              {/* One shape, as every line has, so its words start where theirs do. */}
              <span className="aui-mark -mr-2">
                {agents.length === 1 ? (
                  <DelegateMark name={agents[0] as string} size={16} />
                ) : (
                  <UsersIcon size={16} aria-hidden />
                )}
              </span>
              {copy.conversation.delegatedWork(agents.length, live)}
              <SummaryMark />
            </summary>
            {calls.map(({ task, view }) => (
              <Fragment key={task.id}>{view}</Fragment>
            ))}
          </details>,
        );
        continue;
      }
      const thread = threadOf(b);
      if (b.kind !== "call" || !thread) {
        nodes.push(block(b));
        continue;
      }
      const answers: ReactNode[] = [<Fragment key={b.key}>{thread}</Fragment>];
      nodes.push(<CallAsk key={`ask-${b.key}`} task={b.task} copy={copy} />);
      for (let next = list[i + 1]; !inlineCall && next?.kind === "call"; next = list[i + 1]) {
        const beside = threadOf(next);
        if (!beside) break;
        nodes.push(<CallAsk key={`ask-${next.key}`} task={next.task} copy={copy} />);
        answers.push(<Fragment key={next.key}>{beside}</Fragment>);
        i++;
      }
      nodes.push(...answers);
      after = true;
    }
    return { nodes, handed: after };
  };
  const calloutState = turnCalloutState(turn);
  const stepLimit = turn.notices.find((n) => n.id === STEP_LIMIT);
  const lastWords = tail.trim() !== "";
  const before = chat(blocks, false, !lastWords);
  const later = chat(rest, before.handed && !lastWords);

  const Frame = embedded ? "div" : "article";
  return (
    <Frame
      {...(embedded
        ? { "data-aui": "thread-stream", className: "flex min-w-0 flex-col gap-2" }
        : {
            "aria-label": `${who} message`,
            "aria-busy": busy || undefined,
            "data-turn-id": turn.id,
            "data-aui-still": turn.detached || undefined,
            // A tap focuses the message, which shows its actions (theme.css).
            tabIndex: -1,
            // Its picture and its name lead, and all it says keeps to the name's edge (DES-182).
            className:
              "aui-voice group/message aui-fade-up flex min-w-0 scroll-mt-4 flex-col gap-2",
          })}
    >
      <div className="flex min-w-0 flex-col gap-2">
        {!embedded && coordinator && (
          <>
            <output className="sr-only">
              {hasDecision && turn.status === "waiting" ? "" : copy.status[turn.status]}
            </output>
            {stoppable(orb, stop) && (
              <StoppableMark agent={turn.agent.name} state={orb} stop={stop} copy={copy}>
                <span aria-hidden className="size-2.5 rounded-[2px] bg-aui-muted" />
              </StoppableMark>
            )}
          </>
        )}
        {!embedded && !coordinator && (
          <header className="flex min-h-7 min-w-0 items-start gap-2 text-aui-sm">
            <StoppableMark agent={turn.agent.name} state={orb} stop={stop} copy={copy}>
              <AgentAvatar agent={turn.agent} state={orb} />
            </StoppableMark>
            <div className="flex min-h-7 min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-0.5">
              <AgentName who={who} choices={agentMenu} copy={copy} />
              {task && <span className="min-w-0 truncate text-aui-muted text-aui-xs">{task}</span>}
              {activity ? (
                <ShimmerVerb className="min-w-0 truncate text-aui-2xs text-aui-muted">
                  {activity}
                </ShimmerVerb>
              ) : turn.status !== "done" &&
                // The failure's own line says it, with what to do about it.
                calloutState !== "failed" &&
                !(hasDecision && turn.status === "waiting") &&
                (sayActivity || !busy) ? (
                <span className="flex min-w-0 items-center gap-1.5 text-aui-2xs text-aui-muted">
                  <span aria-hidden className={`size-1.5 rounded-full ${dot[turn.status]}`} />
                  <span>{copy.status[turn.status]}</span>
                </span>
              ) : null}
              {timestamp && <NameTime above={timeAbove}>{timestamp}</NameTime>}
            </div>
            {/* Announce state changes, not every streamed token. */}
            <output className="sr-only">
              {hasDecision && turn.status === "waiting" ? "" : copy.status[turn.status]}
            </output>
          </header>
        )}
        <div className={embedded || coordinator ? "contents" : "aui-says flex flex-col gap-2"}>
          {turn.reasoning && !turn.thoughts?.length && (
            <Reasoning text={turn.reasoning} streaming={reasoningLive} />
          )}
          {/* Before its first word, step or thought, a working answer says what it is doing,
            so a turn never sits empty under its name. */}
          {busy &&
            calloutState !== "retrying" &&
            !turn.detached &&
            !turn.text &&
            turn.tasks.length === 0 &&
            !turn.thoughts?.length &&
            !turn.reasoning && (
              <p data-aui="turn-starting" className="text-aui-muted text-aui-sm">
                <ShimmerVerb>{doing ?? copy.status.working}</ShimmerVerb>
              </p>
            )}
          <ItemActionsContext.Provider value={itemActions ?? inherited}>
            <ItemStopsContext.Provider value={stops}>
              <GitHubRefWordsContext.Provider value={copy.conversation.githubRef}>
                <GitHubRefKindsContext.Provider value={refKinds}>
                  <TurnMetaContext.Provider value={turn}>
                    <SuppressContext.Provider value={suppressed}>
                      <div className="aui-stack">
                        {/* Tries that failed before one worked: one quiet line, first. */}
                        {calloutState === "retried" && <TurnCallout turn={turn} copy={copy} />}
                        <HeldTry place={held?.place} ended={ended} copy={copy}>
                          {/* What happened, in the order it happened, before the last words. */}
                          {before.nodes}
                          {!coordinator && before.handed && lastWords && (
                            <Speaker agent={turn.agent} />
                          )}
                          <TurnView
                            turn={{
                              ...inlineTurn,
                              text: tail,
                              // The failure and the step limit are this message's own callouts.
                              failure: undefined,
                              notices: inlineTurn.notices.filter((n) => n.id !== STEP_LIMIT),
                            }}
                            agentName={who}
                            copy={copy}
                            capabilities={{ ...capabilities, followUp }}
                            hideTasks
                          />
                        </HeldTry>
                        {(calloutState === "failed" || calloutState === "retrying") && (
                          <TurnCallout
                            turn={turn}
                            copy={copy}
                            when={coordinator ? timestamp : undefined}
                          />
                        )}
                        {stepLimit && (
                          <StatusCallout
                            tone="info"
                            lead={stepLimit.title ?? copy.stepLimit.title}
                            facts={[stepLimit.body]}
                          />
                        )}
                        {decisions.length > 0 && (
                          <section
                            className="aui-stack min-w-0"
                            data-inline-decision=""
                            aria-label={copy.conversation.activeRuns.decisions}
                          >
                            <ActionsExtraContext.Provider
                              value={(block) => {
                                const extra = extraActions?.(block);
                                if (!problemByDecision) return extra;
                                const id = decisionProblem.question;
                                const onCard =
                                  block === `clarification:${id}` ||
                                  block.startsWith(`approval:${id}:r`) ||
                                  (block === `batch:${turn.id}:actions` &&
                                    decisions.some(
                                      (item) => item.id === id && item.type === "approval",
                                    ));
                                return onCard ? (
                                  <>
                                    {extra}
                                    <div className="basis-full">{decisionProblem.message}</div>
                                  </>
                                ) : (
                                  extra
                                );
                              }}
                            >
                              <OpenInterrupts
                                turn={{ ...turn, interrupts: decisions, tasks: [] }}
                                offerAgent={capabilities?.approvalAgent}
                                copy={copy}
                              />
                            </ActionsExtraContext.Provider>
                          </section>
                        )}
                        {!settledTurn &&
                          decisionProblem &&
                          !problemByDecision &&
                          decisionProblem.message}
                        <AgentChangeCards tasks={turn.tasks} />
                        {settledTurn && turn.needsConnection?.length ? (
                          <ConnectCards needs={turn.needsConnection} copy={copy} />
                        ) : null}
                        {later.nodes.length > 0 && (
                          // Calls after the held try's last words: theirs too, named once above.
                          <HeldTry place={held?.place} ended={ended} copy={copy} named={false}>
                            {later.nodes}
                          </HeldTry>
                        )}
                        {turn.status === "stopped" && turn.stop && (
                          <StopBanner
                            turnId={turn.id}
                            stop={turn.stop}
                            label={copy.stopPhase[turn.stop]}
                          />
                        )}
                        {/* What the turn changed, once it is over: a card that opens each file. */}
                        {settledTurn && <TurnChanges tasks={turn.tasks} copy={copy} />}
                      </div>
                    </SuppressContext.Provider>
                  </TurnMetaContext.Provider>
                </GitHubRefKindsContext.Provider>
              </GitHubRefWordsContext.Provider>
            </ItemStopsContext.Provider>
            {!embedded && (settledTurn || offers) && (
              <FeedbackPromptContext.Provider value={feedbackPrompt}>
                <MessageActions
                  turn={turn}
                  copy={copy}
                  rate={final && capabilities?.feedback !== false}
                  regenerate={final && capabilities?.regenerate !== false}
                  offers={offers}
                  marks={marks}
                  sentAt={sentAt}
                  // An agent with a name over its message is asked from that name.
                  onAsk={coordinator ? onAskAgent : undefined}
                  onRedirect={final ? onRedirect : undefined}
                />
              </FeedbackPromptContext.Provider>
            )}
          </ItemActionsContext.Provider>
          {stop?.problem && (
            <p role="alert" className="text-aui-xs text-aui-bad">
              {stop.problem}
            </p>
          )}
        </div>
      </div>
    </Frame>
  );
}

/**
 * A failed try's words and steps, held where they were until the try under
 * way speaks: quiet, still, and named as that try's. Quiet is the muted text
 * colour, which reads at full contrast, rather than a fade over controls that
 * still open. That try has ended: a step it left unfinished is not running,
 * and nothing in it has a Stop, nor in the threads of the agents it called
 * (HeldTryContext). Without a place, its children are drawn as they are, as
 * the last try's of a turn whose run has `ended`: a step or a call that try
 * left unfinished is not running either (TryEndedContext).
 */
function HeldTry({
  place,
  ended,
  copy,
  named = true,
  children,
}: {
  place?: number;
  /** The turn's run has ended, or a held try holds this turn. */
  ended: boolean;
  copy: Copy;
  /** The first part of a held try is named; a later part is drawn the same, unnamed. */
  named?: boolean;
  children: ReactNode;
}) {
  if (place === undefined)
    return <TryEndedContext.Provider value={ended}>{children}</TryEndedContext.Provider>;
  const Part = named ? "section" : "div";
  return (
    <Part
      data-try-held=""
      aria-label={named ? copy.turnCallout.heldTryLabel(place) : undefined}
      // The muted colour for its words, those drawn in the primary one too.
      className="aui-stack min-w-0 text-aui-muted [--aui-fg:var(--aui-muted)]"
    >
      <ItemStopsContext.Provider value={null}>
        <HeldTryContext.Provider value>
          <TryEndedContext.Provider value>{children}</TryEndedContext.Provider>
        </HeldTryContext.Provider>
      </ItemStopsContext.Provider>
    </Part>
  );
}

/**
 * The person's message in a chat: a right-aligned bubble. The same bubble
 * `RequestView` draws inside a surface (which Slack posts as the thread's
 * first message), without the name, since a chat's own speaker is "You".
 */
export function UserMessage({ text, name = "You" }: { text: string; name?: string }) {
  return <RequestBubble by={name} text={text} showBy={false} />;
}
