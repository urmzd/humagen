import { defaultCopy } from "@humagen/components";
import { Button } from "@humagen/renderweb/ui/button";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { DecisionPair, Expand, ExpandButton, useMedia } from "@humagen/web";
import { useEffect, useId, useRef, useState } from "react";
import { ApiError, type Note } from "./api.ts";
import { ago } from "./format.ts";
import { href } from "./route.ts";
import { ShowMoreList } from "./SessionSections.tsx";
import { SplitWindow, WindowGroup, WindowPane, WindowRow } from "./SplitWindow.tsx";
import {
  eventsOf,
  expired,
  historyOf,
  type MemoryEvent,
  type MemoryLevel,
  readMemoryLevels,
  type SessionMemoryLevels,
} from "./sessionMemory.ts";
import type { UsedItem } from "./sessionSummary.ts";
import { Empty, Problem, SkeletonRows, textAction } from "./ui.tsx";

const shared = defaultCopy.sessionWindows;
const words = shared.memory;

/** How many memories of one level show before Show More. */
const LEVEL_SHOWN = 8;

/** A memory and the level that keeps it. */
interface Item {
  key: string;
  level: MemoryLevel;
  note: Note;
}

const itemOf = (level: MemoryLevel, note: Note): Item => ({
  key: `${level.id}/${note.id}`,
  level,
  note,
});

/**
 * A session's Memory: every memory that can reach it, by the level that keeps
 * it, on the left, and the one picked on the right with what its change would
 * be or has been. What waits on the reader comes first. A proposal is
 * approved or declined; a kept memory is corrected or forgotten where its
 * level lets the reader. Nobody writes a new one here: agents propose them.
 */
export function SessionMemoryWindow({
  open,
  session,
  project,
  agents,
  used = [],
  onChanged,
  onClose,
}: {
  open: boolean;
  session: string;
  project: string;
  agents: readonly string[];
  /** The memory the session's calls read or wrote. */
  used?: readonly UsedItem[];
  /** A memory was decided, corrected or forgotten. */
  onChanged?: () => void;
  onClose: () => void;
}) {
  const [read, setRead] = useState<SessionMemoryLevels>();
  const [tick, setTick] = useState(0);
  const [picked, setPicked] = useState<string>();
  /** The words being corrected, or null while a memory is only read. */
  const [draft, setDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [said, setSaid] = useState("");
  const [settled, setSettled] = useState(0);
  const body = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLElement>(null);
  const wide = useMedia("(min-width: 640px)");
  const who = agents.join("\n");
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick reads it again, and the agents are keyed by name.
  useEffect(() => {
    let on = true;
    void readMemoryLevels({ session, project, agents }).then((next) => on && setRead(next));
    return () => {
      on = false;
    };
  }, [session, project, who, tick]);

  // The button that was pressed is gone, so the reader is put at what is shown now.
  // biome-ignore lint/correctness/useExhaustiveDependencies: only a change that was made moves the focus.
  useEffect(() => {
    if (settled) (wide || picked ? body : list).current?.focus({ preventScroll: true });
  }, [settled]);

  const levels = read?.levels ?? [];
  const mine = (level: MemoryLevel, note: Note) => level.canWrite && note.status === "pending";
  const review = levels.flatMap((level) =>
    level.notes.filter((n) => mine(level, n)).map((n) => itemOf(level, n)),
  );
  const groups = levels
    .map((level) => ({
      level,
      items: level.notes.filter((n) => !mine(level, n) && !expired(n)).map((n) => itemOf(level, n)),
    }))
    .filter((group) => group.items.length > 0);
  const all = [...review, ...groups.flatMap((group) => group.items)];
  const chosen = all.find((item) => item.key === picked);
  // Beside the list something is always shown; on a phone the list comes first.
  const item = chosen ?? all[0];

  const changed = item !== undefined && draft !== null && draft.trim() !== item.note.text;
  const mayLeave = () => !changed || window.confirm(shared.leaveDraft);
  const pick = (key: string | undefined) => {
    if (!mayLeave()) return;
    setPicked(key);
    setDraft(null);
    setProblem(null);
  };
  /** Makes a change, reads its level again, and shows what comes next. */
  const settle = async (at: Item, act: () => Promise<unknown>, done: string, next?: string) => {
    setBusy(true);
    setProblem(null);
    setSaid("");
    try {
      await act();
      onChanged?.();
      // The change is made: a level that cannot be read after it is read again with the rest.
      const notes = await at.level.read().catch(() => undefined);
      if (notes)
        setRead(
          (now) =>
            now && {
              ...now,
              levels: now.levels.map((l) => (l.id === at.level.id ? { ...l, notes } : l)),
            },
        );
      else setTick((t) => t + 1);
      setDraft(null);
      setPicked(next);
      setSaid(done);
      setSettled((n) => n + 1);
    } catch (e) {
      setProblem(e instanceof ApiError && e.status < 500 ? e.message : words.saveFailed);
    } finally {
      setBusy(false);
    }
  };
  /** After a decision the next one waiting; else, on a phone, the list. */
  const nextReview = (at: Item) => {
    const i = review.findIndex((r) => r.key === at.key);
    return (review[i + 1] ?? review[i - 1])?.key;
  };
  const beside = (at: Item) => {
    const i = all.findIndex((a) => a.key === at.key);
    return wide ? (all[i + 1] ?? all[i - 1])?.key : undefined;
  };

  const actions = item && (
    <Actions
      item={item}
      busy={busy}
      draft={draft}
      changed={changed}
      onDraft={(next) => {
        setPicked(item.key);
        setDraft(next);
        setProblem(null);
      }}
      onSave={() =>
        void settle(
          item,
          // What it is and when it expires are left out, so they stay as they are.
          async () => item.level.edit?.(item.note.id, { text: (draft ?? "").trim() }),
          words.done.saved,
          item.key,
        )
      }
      onApprove={() =>
        void settle(
          item,
          () => item.level.approve(item.note.id),
          words.done.approved,
          nextReview(item),
        )
      }
      onDecline={() =>
        void settle(
          item,
          () => item.level.forget(item.note.id),
          words.done.declined,
          nextReview(item),
        )
      }
      onForget={() =>
        void settle(item, () => item.level.forget(item.note.id), words.done.forgotten, beside(item))
      }
    />
  );
  return (
    <SplitWindow
      open={open}
      title={words.title}
      label={words.list}
      opened={!!chosen}
      onBack={() => pick(undefined)}
      onClose={() => mayLeave() && onClose()}
      said={said}
      listRef={list}
      list={
        <div className="flex flex-col gap-1" data-testid="session-memory">
          {read?.partial && (
            <Problem
              message={shared.failed}
              action={
                <button type="button" className={textAction} onClick={() => setTick((t) => t + 1)}>
                  {defaultCopy.retry}
                </button>
              }
            />
          )}
          {!read && <SkeletonRows count={5} className="px-2.5" />}
          {review.length > 0 && (
            <WindowGroup title={words.review}>
              {review.map((r) => (
                <WindowRow
                  key={r.key}
                  testId="memory-to-review"
                  picked={r === item}
                  detail={r.level.title}
                  onPick={() => pick(r.key)}
                >
                  {r.note.text}
                </WindowRow>
              ))}
            </WindowGroup>
          )}
          {groups.map(({ level, items }) => (
            <WindowGroup key={level.id} title={level.title}>
              <ShowMoreList items={items} shown={LEVEL_SHOWN}>
                {(r) => (
                  <WindowRow
                    key={r.key}
                    testId="memory-note"
                    picked={r === item}
                    detail={r.note.status === "pending" ? words.proposed : undefined}
                    onPick={() => pick(r.key)}
                  >
                    {r.note.text}
                  </WindowRow>
                )}
              </ShowMoreList>
            </WindowGroup>
          ))}
          {read && all.length === 0 && !read.partial && (
            // Beside an empty list the pane says why; a phone shows only the list.
            <div className="px-1 py-2 sm:hidden">
              <NothingKept noAgent={read.noAgent} />
            </div>
          )}
          {used.length > 0 && (
            <WindowGroup title={words.used}>
              {used.map((u) => (
                <li
                  key={`${u.detail}:${u.label}`}
                  data-testid="memory-used"
                  className="flex gap-2 px-2.5 py-1 text-aui-muted text-aui-xs max-sm:px-1"
                >
                  {u.detail && <span className="shrink-0">{u.detail}</span>}
                  <span className="min-w-0 [overflow-wrap:anywhere]">{u.label}</span>
                </li>
              ))}
            </WindowGroup>
          )}
        </div>
      }
    >
      <WindowPane body={body} actions={actions}>
        {item ? (
          <>
            {draft === null ? (
              <Words item={item} />
            ) : (
              <Textarea
                autoFocus
                aria-label={words.editing}
                className="min-h-28"
                maxLength={300}
                value={draft}
                disabled={busy}
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key !== "Escape") return;
                  // Escape puts the words back, and the window stays.
                  e.preventDefault();
                  e.stopPropagation();
                  setDraft(null);
                }}
              />
            )}
            <Problem message={problem} />
            <div className="flex flex-col">
              <div className="flex flex-wrap gap-x-3 gap-y-1 text-aui-muted text-aui-xs">
                <span data-testid="memory-reach">{item.level.reach}</span>
                {item.note.expires_at && <span>{words.expires(ago(item.note.expires_at))}</span>}
              </div>
              <History key={`${item.key}:${item.note.edited_at ?? ""}`} item={item} />
            </div>
          </>
        ) : (
          read && !read.partial && <NothingKept noAgent={read.noAgent} />
        )}
      </WindowPane>
    </SplitWindow>
  );
}

/** Nothing reaches this session yet, and what would. */
function NothingKept({ noAgent }: { noAgent: boolean }) {
  return noAgent ? (
    <Empty
      inline
      title={words.noAgent}
      action={
        <a className={textAction} href={href({ page: "settings", section: "workspace" })}>
          {words.setAgent}
        </a>
      }
    />
  ) : (
    <Empty inline title={`${words.empty}. ${words.emptyHint}`} />
  );
}

/** What can be done with the memory shown, at the end of the window. */
function Actions({
  item: { level, note },
  busy,
  draft,
  changed,
  onDraft,
  onSave,
  onApprove,
  onDecline,
  onForget,
}: {
  item: Item;
  busy: boolean;
  draft: string | null;
  changed: boolean;
  onDraft: (draft: string | null) => void;
  onSave: () => void;
  onApprove: () => void;
  onDecline: () => void;
  onForget: () => void;
}) {
  if (!level.canWrite) return null;
  if (draft !== null)
    return (
      <>
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => onDraft(null)}>
          {shared.cancel}
        </Button>
        <Button size="sm" disabled={busy || !changed || !draft.trim()} onClick={onSave}>
          {shared.save}
        </Button>
      </>
    );
  // To forget a memory is not a wording to correct.
  const edit = level.edit && !note.forget && (
    <Button size="sm" variant="ghost" disabled={busy} onClick={() => onDraft(note.text)}>
      {words.edit}
    </Button>
  );
  if (note.status === "pending")
    return (
      <>
        {edit && <span className="mr-auto -ml-2.5 max-sm:-ml-1">{edit}</span>}
        <DecisionPair
          primary
          about={note.text}
          busy={busy}
          onDecline={onDecline}
          onApprove={onApprove}
        />
      </>
    );
  return (
    <>
      <Button size="sm" variant="ghost" disabled={busy} onClick={onForget}>
        {words.forget}
      </Button>
      {edit}
    </>
  );
}

/** A memory's words; for a proposal, what it would add, change or take away. */
function Words({ item: { level, note } }: { item: Item }) {
  if (note.status !== "pending")
    return (
      <p className="whitespace-pre-wrap text-aui-base text-aui-fg [overflow-wrap:anywhere]">
        {note.text}
      </p>
    );
  const was = note.replaces ? level.notes.find((n) => n.id === note.replaces)?.text : undefined;
  return (
    <div className="flex flex-col gap-2">
      <h3 className="font-medium text-aui-fg text-aui-sm">
        {note.forget
          ? words.proposal.forget
          : note.replaces
            ? words.proposal.change
            : words.proposal.add}
      </h3>
      <Change before={note.forget ? note.text : was} after={note.forget ? undefined : note.text} />
    </div>
  );
}

/** What a change takes away, in red, and what it puts in its place, in green. */
function Change({ before, after }: { before?: string; after?: string }) {
  const line = "flex gap-2 px-2.5 py-1.5 text-aui-fg text-aui-sm";
  const text = "min-w-0 whitespace-pre-wrap no-underline [overflow-wrap:anywhere]";
  return (
    <div className="overflow-hidden rounded-aui" data-testid="memory-change">
      {before !== undefined && (
        <p className={`${line} bg-aui-bad/10`}>
          <span aria-hidden className="text-aui-bad">
            −
          </span>
          <span className="sr-only">{words.was}: </span>
          <del className={text}>{before}</del>
        </p>
      )}
      {after !== undefined && (
        <p className={`${line} bg-aui-ok/10`}>
          <span aria-hidden className="text-aui-ok">
            +
          </span>
          {before !== undefined && <span className="sr-only">{words.now}: </span>}
          <ins className={text}>{after}</ins>
        </p>
      )}
    </div>
  );
}

/**
 * What last happened to a memory, in one line. Where more did, the line opens
 * to all of it, with the words of each change where its level keeps them.
 */
function History({ item: { level, note } }: { item: Item }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const [read, setRead] = useState<MemoryEvent[]>();
  const said = eventsOf(note);
  const [last] = said;
  // biome-ignore lint/correctness/useExhaustiveDependencies: a memory's versions are read once it is opened, and it is keyed by what it holds.
  useEffect(() => {
    if (!open || !level.tree || note.status !== "approved") return;
    let on = true;
    // What the memory says of itself stands where its versions cannot be read.
    historyOf(level.tree, note).then(
      (events) => on && setRead(events),
      () => {},
    );
    return () => {
      on = false;
    };
  }, [open]);
  if (!last) return null;
  return (
    <div className="flex flex-col">
      <div className="flex min-h-7 items-center gap-1">
        {/* Open, the list under it starts with the same thing. */}
        {open ? (
          <span className="text-aui-muted text-aui-xs">{words.history}</span>
        ) : (
          <EventLine event={last} />
        )}
        {said.length > 1 && (
          <ExpandButton
            open={open}
            controls={id}
            label={words.history}
            onClick={() => setOpen(!open)}
          />
        )}
      </div>
      <Expand open={open} id={id}>
        <ol className="flex flex-col gap-3 pt-2" data-testid="memory-history">
          {(read ?? said).map((event, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: what happened keeps its order
            <li key={i} className="flex flex-col gap-1.5">
              <EventLine event={event} />
              {event.after !== undefined && <Change before={event.before} after={event.after} />}
            </li>
          ))}
        </ol>
      </Expand>
    </div>
  );
}

/** One thing that happened: what, by whom, from where and when. */
function EventLine({ event }: { event: MemoryEvent }) {
  return (
    <span className="flex min-w-0 flex-wrap gap-x-1 text-aui-muted text-aui-xs">
      <span>{words.event[event.what]}</span>
      {event.by && <span>{words.by(event.by)}</span>}
      {event.source &&
        (event.source.url ? (
          <a className="underline underline-offset-2 hover:text-aui-fg" href={event.source.url}>
            {words.from(event.source.name)}
          </a>
        ) : (
          <span>{words.from(event.source.name)}</span>
        ))}
      <time dateTime={event.at}>{ago(event.at)}</time>
    </span>
  );
}
