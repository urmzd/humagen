import { type Copy, defaultCopy, failureLead } from "@humagen/components";
import { ActionId, heldTry, isRetryable, type Try, type Turn } from "@humagen/core";
import {
  ActionContext,
  ActionsExtraContext,
  AlertOctagonIcon,
  AlertTriangleIcon,
  buttonClass,
  CopyButton,
  InfoIcon,
  RefreshIcon,
} from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import {
  createContext,
  type ReactNode,
  useContext,
  useEffect,
  useId,
  useRef,
  useState,
} from "react";
import { Expand, ExpandButton } from "./ExpandButton.tsx";
import { ChoiceMenu, SplitButton, type SplitChoice } from "./SplitButton.tsx";

/**
 * What a callout in a conversation is about: a failure (red), work that went
 * on without something it wanted (amber), or a limit or a notice (blue).
 */
export type CalloutTone = "bad" | "warn" | "info";

/** The shape that says what kind of line it is, before its words. */
const MARK: Record<CalloutTone, { icon: typeof AlertOctagonIcon; tone: string }> = {
  bad: { icon: AlertOctagonIcon, tone: "text-aui-bad" },
  warn: { icon: AlertTriangleIcon, tone: "text-aui-warn" },
  info: { icon: InfoIcon, tone: "text-aui-muted" },
};

/** A link or a toggle in a callout's line of facts: underlined, so it never reads as one more fact. */
export const calloutLink =
  "inline-flex min-h-6 w-fit items-center rounded-aui-sm text-aui-muted text-aui-xs underline decoration-aui-border underline-offset-4 hover:text-aui-fg hover:decoration-current focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11";

/** Text as its first sentence and the rest: what happened, then what to do about it. */
function firstSentence(text: string): [string, string] {
  const said = /^(.+?[.!?])\s+(?=[A-Z])(.+)$/s.exec(text.trim());
  return said?.[1] && said[2] ? [said[1], said[2]] : [text, ""];
}

/** What a callout does about it: its one button. */
export interface CalloutAction {
  label: string;
  onClick: () => void;
  icon?: ReactNode;
  /** It was asked and is on its way. */
  held?: boolean;
}

/**
 * One line inside a message that says what happened: a small shape, the
 * words, and at the end the one thing to do about it. Its shape and its words
 * stand where a step's do, so an answer, its steps and its failure share one
 * edge (DES-182). No box, no tint and no colored stripe: the shape and its
 * color say it once.
 *
 * Everything else is behind one control. With other things to do it is the ⋮
 * of a split button beside the action, and its menu says first what to do
 * about it; with only more to read, it is an eye that opens the rest under the
 * line (DES-176, DES-196).
 */
export function StatusCallout({
  tone,
  mark,
  lead,
  facts,
  action,
  aside,
  choices = [],
  details,
  problem,
  label,
  busy = false,
  blockId,
  anchor,
  copy = defaultCopy,
}: {
  tone: CalloutTone;
  /** In place of the tone's shape, where the line is about something with its own. */
  mark?: ReactNode;
  /** What happened, in one plain line. A second sentence waits with the facts. */
  lead: ReactNode;
  /** Short facts, one after another: how many tries, when. */
  facts?: ReactNode[];
  /** The one thing to do about it. */
  action?: CalloutAction;
  /** A control of the host's own in place of `action`, or before it. */
  aside?: ReactNode;
  /** The other things to do, under the ⋮. */
  choices?: SplitChoice[];
  /** Opens under the line from the eye, such as each try's error. */
  details?: ReactNode;
  /** Why the last thing asked here did not go through: said at once, never behind the ⋮. */
  problem?: ReactNode;
  /** The callout as a screen reader names it. */
  label?: string;
  /** Work is under way: the callout says so to a screen reader, and its shape is the turning ring. */
  busy?: boolean;
  /** Names its actions as a row of the turn, as `Actions` names one (`failure:<turn>`). */
  blockId?: string;
  /** Attributes a host finds the callout by; they go on the ⋮, which takes focus. */
  anchor?: Record<`data-${string}`, string>;
  copy?: Copy;
}) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const words = copy.turnCallout;
  const [said, next] = typeof lead === "string" ? firstSentence(lead) : [lead, ""];
  const shown = (facts ?? []).filter(
    (f) => f !== null && f !== undefined && f !== false && f !== "",
  );
  const factLine = shown.length > 0 && (
    <p data-callout-facts="" className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-0.5">
      {shown.map((fact, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: facts keep their order
        <span key={i} className="inline-flex min-w-0 items-center">
          {fact}
        </span>
      ))}
    </p>
  );
  const note = (next || factLine) && (
    <>
      {next && <p className="min-w-0 break-words">{next}</p>}
      {factLine}
    </>
  );
  // Other things to do make a menu; only more to read opens in place.
  const menu = choices.length > 0;
  const all: SplitChoice[] =
    menu && details
      ? [
          { label: open ? words.hideDetails : words.details, onSelect: () => setOpen(!open) },
          ...choices,
        ]
      : choices;
  const { icon: Shape, tone: color } = MARK[tone];
  return (
    <section
      data-aui="status-callout"
      data-tone={tone}
      aria-label={label}
      aria-busy={busy || undefined}
      className="aui-marked min-w-0 text-aui-sm"
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1">
        <div className="flex min-w-0 grow basis-48 items-start">
          <span aria-hidden className={cn("aui-mark h-7", color)}>
            {busy ? <span className="aui-work-ring size-3.5" /> : (mark ?? <Shape size={16} />)}
          </span>
          <p
            data-callout-lead=""
            className={cn("min-w-0 break-words py-1", busy ? "text-aui-muted" : "text-aui-fg")}
          >
            {said}
          </p>
          {/* A line of text: its eye follows the words, and only what does something is at the right. */}
          {!menu && (note || details) && (
            <ExpandButton
              after
              open={open}
              controls={id}
              label={open ? words.hideDetails : words.showDetails}
              onClick={() => setOpen(!open)}
              // Its touch area is taller than the line, which stays the words' height.
              className="pointer-coarse:-my-2"
              {...anchor}
            />
          )}
        </div>
        {(action || aside || menu) && (
          <div
            data-callout-actions=""
            data-aui-block-id={blockId}
            className="ml-auto flex min-w-0 shrink-0 items-center gap-1"
          >
            {aside}
            {action ? (
              <SplitButton
                size="compact"
                label={action.label}
                icon={action.icon}
                held={action.held}
                onClick={action.onClick}
                choices={all}
                note={menu ? note : undefined}
                menuLabel={words.more}
                anchor={anchor}
              />
            ) : (
              menu && (
                <ChoiceMenu
                  size="compact"
                  choices={all}
                  note={note || undefined}
                  label={words.more}
                  anchor={anchor}
                />
              )
            )}
          </div>
        )}
      </div>
      <Expand
        open={open}
        id={id}
        // Under the words, past the shape.
        className="aui-under-mark flex min-w-0 flex-col gap-2 text-aui-muted text-aui-xs *:first:pt-1 *:last:mb-1"
      >
        {!menu && note}
        {details}
      </Expand>
      {problem && <div className="aui-under-mark min-w-0 pt-1">{problem}</div>}
    </section>
  );
}

/** A link drawn as a callout's button, the size of its split button. */
export const calloutButton = cn(
  buttonClass("default"),
  "h-7 min-h-0 gap-1 px-2 py-0 text-aui-xs pointer-coarse:h-8",
);

/** A try's time of day, for the list of tries. */
function clock(at?: string): string {
  if (!at) return "";
  const d = new Date(at);
  return Number.isNaN(d.getTime())
    ? ""
    : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

/**
 * Every try as text, for Copy and for a report. Tries are counted by their
 * place, as the turn's "N tries" counts them: the runtime's attempt number
 * also counts a park and its resume. A try a later one replaced carries its
 * words, quoted, and its steps, as Show Details shows them.
 */
export function triesText(tries: Try[], copy: Copy): string {
  return tries
    .map((t, i) => {
      const lines = [`${copy.turnCallout.tryLine(i + 1)}${t.at ? ` (${t.at})` : ""}`, t.error];
      const said = t.text?.trim();
      if (said)
        lines.push(
          said
            .split("\n")
            .map((line) => (line.trim() ? `> ${line.trimEnd()}` : ">"))
            .join("\n"),
        );
      if (t.tasks?.length) lines.push(tryStepsLine(t.tasks, copy));
      return lines.join("\n");
    })
    .join("\n\n");
}

/**
 * What a replaced try said, quoted under its error. Its first lines show,
 * and Show More opens the rest where it runs past them, so a try's words
 * can always be read whole.
 */
function TrySaid({ text, copy }: { text: string; copy: Copy }) {
  const words = copy.turnCallout;
  const [open, setOpen] = useState(false);
  const [cut, setCut] = useState(false);
  const quote = useRef<HTMLQuoteElement>(null);
  const id = useId();
  // Whether the clamp hides anything is measured, at every width it is drawn at.
  // biome-ignore lint/correctness/useExhaustiveDependencies: new words are measured again, though the effect reads them from the page.
  useEffect(() => {
    const el = quote.current;
    if (!el || open) return;
    const measure = () => setCut(el.scrollHeight > el.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const sized = new ResizeObserver(measure);
    sized.observe(el);
    return () => sized.disconnect();
  }, [text, open]);
  return (
    <>
      <blockquote
        ref={quote}
        id={id}
        aria-label={words.trySaid}
        data-try-said=""
        className={cn(
          "m-0 mt-0.5 whitespace-pre-line border-aui-border border-l-2 pl-2 text-aui-2xs text-aui-muted [overflow-wrap:anywhere]",
          !open && "line-clamp-3",
        )}
      >
        {text.trim().replace(/\n\s*\n/g, "\n")}
      </blockquote>
      {(cut || open) && (
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={() => setOpen(!open)}
          className={cn(calloutLink, "pl-2.5")}
        >
          {open ? words.trySaidLess : words.trySaidMore}
        </button>
      )}
    </>
  );
}

/** The steps a replaced try took, each with how it ended, in one line. */
function tryStepsLine(tasks: NonNullable<Try["tasks"]>, copy: Copy): string {
  const state = copy.turnCallout.tryStepState;
  return copy.turnCallout.trySteps(
    tasks
      .map((task) => {
        const ended =
          task.status === "complete" || task.status === "error" || task.status === "denied"
            ? state[task.status]
            : state.unfinished;
        return `${task.title} ${ended}`;
      })
      .join(", "),
  );
}

/**
 * Each try: its number, its time and its error as the runtime said it, in
 * monospace, with one Copy for all of them. A try a later one replaced also
 * shows what it said and the steps it took: the answer shows only the try
 * under way.
 */
function TriesList({ tries, copy }: { tries: Try[]; copy: Copy }) {
  const words = copy.turnCallout;
  return (
    <div
      data-testid="tries"
      className="relative flex min-w-0 flex-col gap-2 rounded-aui-sm bg-aui-hover px-3 py-2.5"
    >
      <span className="absolute top-1 right-1">
        <CopyButton text={triesText(tries, copy)} label={words.copy} />
      </span>
      <ol className="m-0 flex min-w-0 list-none flex-col gap-2 p-0 pr-9">
        {tries.map((t, i) => (
          <li key={t.attempt} className="flex min-w-0 flex-col gap-0.5">
            <span className="flex gap-x-3 text-aui-2xs text-aui-muted">
              <span>{words.tryLine(i + 1)}</span>
              {t.at && <span>{clock(t.at)}</span>}
            </span>
            <code className="whitespace-pre-wrap font-aui-mono text-aui-2xs text-aui-fg/85 [overflow-wrap:anywhere]">
              {t.error}
            </code>
            {t.text?.trim() && <TrySaid text={t.text} copy={copy} />}
            {t.tasks && t.tasks.length > 0 && (
              <span
                data-try-steps=""
                className="text-aui-2xs text-aui-muted [overflow-wrap:anywhere]"
              >
                {tryStepsLine(t.tasks, copy)}
              </span>
            )}
          </li>
        ))}
      </ol>
    </div>
  );
}

/** A quiet line about tries that failed before one worked, each behind the eye after it. */
export function TriesDetails({
  tries,
  copy,
  quiet,
}: {
  tries: Try[];
  copy: Copy;
  /** The line's words. */
  quiet: ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const id = useId();
  const words = copy.turnCallout;
  if (tries.length === 0) return <span>{quiet}</span>;
  return (
    <div className="flex min-w-0 flex-col">
      <span className="flex min-w-0 items-center">
        <span className="min-w-0 truncate">{quiet}</span>
        <ExpandButton
          after
          open={open}
          controls={id}
          label={open ? words.hideDetails : words.showDetails}
          onClick={() => setOpen(!open)}
        />
      </span>
      <Expand open={open} id={id} className="*:mt-1.5">
        <TriesList tries={tries} copy={copy} />
      </Expand>
    </div>
  );
}

/**
 * What a host adds to a failed turn's callout: its own Retry, a control that
 * fixes the cause, the other things to do, and facts after the tries.
 */
export interface FailureHost {
  facts?: ReactNode[];
  /** The host's Retry in place of the built-in one; null where this reader has none. */
  retry?: { onClick: () => void; held?: boolean } | null;
  /** What fixes the cause: the callout's button, with Retry then the first choice under the ⋮. */
  fix?: ReactNode;
  /** The other things to do, under the ⋮. */
  choices?: SplitChoice[];
  /** Why the last thing asked here did not go through. */
  problem?: ReactNode;
  /** What the host finds this callout by, such as the alert it opened. */
  anchor?: Record<`data-${string}`, string>;
  retrying?: boolean;
}

/** The host's part of each failed turn's callout. Leave it out for the built-in Retry alone. */
export const FailureHostContext = createContext<((turn: Turn) => FailureHost | null) | null>(null);

/** A turn that failed, is being tried again, or worked after some tries failed. */
export function turnCalloutState(turn: Turn): "failed" | "retrying" | "retried" | null {
  if (turn.status === "failed" && turn.failure) return "failed";
  const tried = (turn.tries?.length ?? 0) > 0;
  if (tried && (turn.status === "working" || turn.status === "queued")) return "retrying";
  if (tried && turn.status === "done") return "retried";
  return null;
}

/**
 * The retry status used both in the transcript and a run's compact summary.
 * The try under way is counted from the failed ones, because the runtime's
 * budget counts failures and its attempt numbers count every time it took
 * the run up, a park and its resume included. Once every try in the budget
 * has failed no other comes, and the label says so until the record ends
 * the turn: it never names a try past the budget.
 */
export function turnRetryLabel(turn: Turn, copy: Copy): string | undefined {
  if (turnCalloutState(turn) !== "retrying") return undefined;
  const failed = turn.tries?.length ?? 0;
  const of = turn.triesAllowed;
  if (of && failed >= of) return copy.turnCallout.allTriesFailed(of);
  return copy.turnCallout.retrying(failed + 1, of);
}

/**
 * A failed turn as one callout: what failed in plain words, how many tries
 * and the host's facts, each try behind Show Details, and Retry, or the
 * host's controls. While the runtime tries again it says which try it is on;
 * once a try works, it is one quiet line.
 */
export function TurnCallout({
  turn,
  copy,
  when,
}: {
  turn: Turn;
  copy: Copy;
  /** When it failed, where no header above the callout says so. */
  when?: ReactNode;
}) {
  const host = useContext(FailureHostContext)?.(turn) ?? null;
  const onAction = useContext(ActionContext);
  // A host without a failure host of its own adds controls the way it adds them to any row.
  const extra = useContext(ActionsExtraContext)?.(`failure:${turn.id}`);
  const state = turnCalloutState(turn);
  const words = copy.turnCallout;
  const tries = turn.tries ?? [];
  if (!state) return null;
  if (state === "retried")
    return (
      <div data-aui="retried-line" className="min-w-0 text-aui-muted text-aui-xs">
        <TriesDetails tries={tries} copy={copy} quiet={words.retried(tries.length)} />
      </div>
    );
  const retryLabel = turnRetryLabel(turn, copy);
  if (retryLabel) {
    // Until the try under way speaks, the answer above is the last failed try's.
    const held = heldTry(turn);
    return (
      <StatusCallout
        tone="info"
        busy
        label={retryLabel}
        lead={retryLabel}
        facts={[held ? words.heldTry(held.place) : null, ...(host?.facts ?? [])]}
        details={tries.length > 0 && <TriesList tries={tries} copy={copy} />}
        anchor={host?.anchor}
        copy={copy}
      />
    );
  }
  const failure = turn.failure!;
  const record = tries.length > 0 ? tries : fallbackTries(turn);
  const retrying = !!host?.retrying;
  const lead = retrying ? words.retryingNow : failureLead(failure, copy);
  const retry =
    host?.retry !== undefined
      ? host.retry
      : isRetryable(failure) && !failure.retryNotOffered
        ? {
            onClick: () =>
              onAction({ id: ActionId.retry, payload: { turnId: turn.id, target: failure.kind } }),
          }
        : null;
  // One button at the end of the line: what fixes the cause where that is known, else Retry.
  const fix = host?.fix;
  const choices: SplitChoice[] = [
    ...(fix && retry
      ? [{ label: words.retry, onSelect: retry.onClick, disabled: retry.held }]
      : []),
    ...(host?.choices ?? []),
  ];
  return (
    <StatusCallout
      tone={retrying ? "info" : "bad"}
      busy={retrying}
      label={copy.status.failed}
      lead={lead}
      facts={[
        host?.retry === undefined ? failure.retryNotOffered : null,
        when,
        tries.length > 0 ? words.tries(tries.length) : null,
        ...(host?.facts ?? []),
      ]}
      action={
        retry && !fix
          ? { label: words.retry, icon: <RefreshIcon size={14} aria-hidden />, ...retry }
          : undefined
      }
      aside={
        fix || extra ? (
          <>
            {fix}
            {extra}
          </>
        ) : undefined
      }
      choices={choices}
      blockId={`failure:${turn.id}`}
      details={record.length > 0 && <TriesList tries={record} copy={copy} />}
      problem={host?.problem}
      anchor={host?.anchor}
      copy={copy}
    />
  );
}

/** A failure read from its record alone: its error, as the one try it knows of. */
function fallbackTries(turn: Turn): Try[] {
  const detail = turn.failure?.detail;
  return detail ? [{ attempt: 1, error: detail }] : [];
}
