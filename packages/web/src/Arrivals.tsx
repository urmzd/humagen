import { defaultCopy } from "@humagen/components/copy";
import { ArrowDownIcon, ArrowUpIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import {
  type ReactNode,
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  type ArrivalFacts,
  learn,
  lineOver,
  type NewLine,
  nextOf,
  type Seen,
  unseen,
} from "./arrivalState.ts";

/** How long the list is still before a question on it counts as read. */
const REST_MS = 140;
/** How much of a turn is on view before it counts, unless the turn is smaller. */
const SHOWN_PX = 24;

/** A turn as the control draws it. */
export interface Arrival extends ArrivalFacts {
  /** The small mark of whoever it is from. */
  mark?: ReactNode;
  /** What to look at in the turn, when not all of it: the question that waits. */
  target?: () => HTMLElement | null;
  /** Goes to it, when a scroll is not enough: a question takes focus. */
  reveal?: () => void;
}

/** What the control says: where it goes next, and what else is new. */
export interface NewActivity {
  next: Arrival;
  fresh: readonly Arrival[];
  /** The next one is over the reader, not under. */
  above: boolean;
}

/**
 * Follows what is new in a list that several write in, wherever in it that
 * is. A turn is read once its reader has had it on view or scrolled past it.
 * A question that waits on them is read only where the list comes to rest, so
 * one is not lost in a fast scroll. Nothing is read in a hidden tab.
 */
export function useArrivals({
  turns,
  scroller,
  content,
  dock,
  release,
  glide,
  onLine,
}: {
  turns: readonly Arrival[] | undefined;
  scroller: RefObject<HTMLElement | null>;
  content: RefObject<HTMLElement | null>;
  /** What floats over the list's end: a turn under it is not on view. */
  dock: RefObject<HTMLElement | null>;
  /** Leaves the end of the list, so going to a turn is not undone by the next words. */
  release: () => void;
  /** Moves the list, and says when it is still again or the reader has taken it. */
  glide: (to: () => number, onEnd?: (arrived: boolean) => void) => void;
  onLine?: (line: NewLine | undefined) => void;
}): { news: NewActivity | null; onScroll: () => void; go: () => void } {
  const [news, setNews] = useState<NewActivity | null>(null);
  const now = useRef(turns);
  now.current = turns;
  const seen = useRef<Seen | undefined>(undefined);
  const known = useRef<ReadonlySet<string>>(new Set());
  /** What was unseen at the last measure: only that can have been scrolled past since. */
  const waited = useRef<ReadonlySet<string>>(new Set());
  /** The part of the list last on view, in its own coordinates. */
  const band = useRef<{ top: number; bottom: number } | undefined>(undefined);
  const going = useRef(false);
  const moving = useRef<ReturnType<typeof setTimeout>>(undefined);
  /** The turns that came in since the reader was last up to date, for the line. */
  const spell = useRef<Set<string>>(new Set());
  const line = useRef<string | undefined>(undefined);
  const said = useRef("");
  const tell = useRef(onLine);
  tell.current = onLine;

  const drawLine = useCallback(() => {
    const over =
      line.current && now.current ? lineOver(now.current, line.current, spell.current) : undefined;
    const key = JSON.stringify(over ?? null);
    if (key === said.current) return;
    said.current = key;
    tell.current?.(over);
  }, []);

  const measure = useCallback(() => {
    const list = scroller.current;
    const all = now.current;
    if (!list || !all) return;
    seen.current = learn(seen.current, known.current, all);
    known.current = new Set(all.map((t) => t.id));
    const box = list.getBoundingClientRect();
    const floor = Math.min(box.bottom, dock.current?.getBoundingClientRect().top ?? box.bottom);
    const top = list.scrollTop;
    const view = { top, bottom: top + Math.max(0, floor - box.top) };
    const was = band.current ?? view;
    const swept = { top: Math.min(was.top, view.top), bottom: Math.max(was.bottom, view.bottom) };
    band.current = view;
    const hidden = document.visibilityState === "hidden";
    const read = new Map(seen.current);
    const left: { turn: Arrival; above: boolean }[] = [];
    for (const turn of unseen(all, read)) {
      const el =
        turn.target?.() ??
        list.querySelector<HTMLElement>(`[data-turn-id="${CSS.escape(turn.id)}"]`);
      // Not drawn, so there is nowhere to go for it.
      if (!el) continue;
      const rect = el.getBoundingClientRect();
      const at = { top: rect.top - box.top + top, bottom: rect.bottom - box.top + top };
      const needs = turn.kind === "needs";
      const within = needs || !waited.current.has(`${turn.id} ${turn.state}`) ? view : swept;
      const shown = Math.min(at.bottom, within.bottom) - Math.max(at.top, within.top);
      const enough = shown >= Math.min(SHOWN_PX, rect.height || SHOWN_PX);
      const waits = going.current || (needs && moving.current !== undefined);
      if (enough && !hidden && !waits) read.set(turn.id, turn.state as string);
      else left.push({ turn, above: at.bottom <= view.top + SHOWN_PX });
    }
    seen.current = read;
    const fresh = left.map((l) => l.turn);
    waited.current = new Set(fresh.map((t) => `${t.id} ${t.state}`));
    const next = nextOf(fresh);
    // The line marks where the news began. It stays once read, and moves with the next news.
    if (fresh.length && !fresh.some((t) => spell.current.has(t.id))) {
      spell.current = new Set();
      line.current = fresh.find((t) => t.kind !== "needs")?.id;
    }
    for (const t of fresh) spell.current.add(t.id);
    drawLine();
    setNews((held) => {
      if (!next) return null;
      const above = !!left.find((l) => l.turn === next)?.above;
      const same =
        held &&
        held.above === above &&
        held.fresh.length === fresh.length &&
        held.fresh.every((t, i) => t.id === fresh[i]?.id && t.state === fresh[i]?.state);
      return same ? held : { next, fresh, above };
    });
  }, [scroller, dock, drawLine]);

  const onScroll = useCallback(() => {
    clearTimeout(moving.current);
    moving.current = setTimeout(() => {
      moving.current = undefined;
      // Where a jump lands is where reading starts again: what it passed over is still new.
      if (going.current) band.current = undefined;
      going.current = false;
      measure();
    }, REST_MS);
    measure();
  }, [measure]);

  // Drawn with the turns: what they changed is measured before the page is painted.
  // biome-ignore lint/correctness/useExhaustiveDependencies: measured again when the turns change.
  useLayoutEffect(measure, [turns, measure]);
  useEffect(() => {
    const el = content.current;
    document.addEventListener("visibilitychange", measure);
    const observer =
      el && typeof ResizeObserver !== "undefined" ? new ResizeObserver(measure) : undefined;
    if (el) observer?.observe(el);
    return () => {
      document.removeEventListener("visibilitychange", measure);
      observer?.disconnect();
      clearTimeout(moving.current);
    };
  }, [measure, content]);

  const go = useCallback(() => {
    const list = scroller.current;
    const next = news?.next;
    if (!list || !next) return;
    release();
    going.current = true;
    if (next.kind !== "needs") {
      line.current = next.id;
      drawLine();
    }
    if (next.reveal) {
      next.reveal();
      // A list already there sends no scroll: it comes to rest all the same.
      onScroll();
      return;
    }
    const at = `[data-turn-id="${CSS.escape(next.id)}"]`;
    // Its first words land under the line over them, with a little of what came before.
    glide(() => {
      const el = list.querySelector<HTMLElement>(at);
      if (!el) return list.scrollTop;
      const from = el.getBoundingClientRect().top - list.getBoundingClientRect().top;
      return list.scrollTop + from - list.clientHeight / 4;
    }, onScroll);
  }, [news, scroller, release, glide, onScroll, drawLine]);

  return { news, onScroll, go };
}

const words = defaultCopy.latest;

/** What the control says, in the fewest words that name who and what. */
export function newsWords({ next, fresh }: Pick<NewActivity, "next" | "fresh">): string {
  const rest = fresh.length - 1;
  if (next.kind === "needs") return words.needs(next.by, rest);
  if (rest === 0) return next.kind === "failed" ? words.failed(next.by) : words.from(next.by);
  return words.many(fresh.length, fresh.filter((t) => t.kind === "failed").length);
}

/**
 * Goes to what is new, one press for each: who it is from, whether it waits on
 * the reader, and which way it is. It stands beside the way back to the end
 * (LatestButton), which still says whether anyone is at work there. It never
 * moves while it waits, and never takes focus by appearing.
 */
export function NewsButton({
  news,
  onGo,
  scroller,
}: {
  news: NewActivity;
  onGo: () => void;
  scroller: RefObject<HTMLElement | null>;
}) {
  const { next, fresh, above } = news;
  const said = newsWords(news);
  const tone =
    next.kind === "needs"
      ? "text-aui-warn"
      : next.kind === "failed" && fresh.length === 1
        ? "text-aui-bad"
        : "text-aui-fg";
  // Whose marks: the one it goes to for a question, else each once, three at most.
  const from = next.kind === "needs" ? [next] : fresh;
  const marks = from
    .filter((t, i) => t.mark && from.findIndex((o) => o.by === t.by) === i)
    .slice(0, 3);
  const Arrow = above ? ArrowUpIcon : ArrowDownIcon;
  const name = `${said}. ${above ? words.above : words.below}`;
  return (
    <Button
      variant="outline"
      size="sm"
      data-layer="thread-news"
      data-kind={next.kind}
      data-above={above || undefined}
      aria-label={name}
      title={name}
      onClick={(event) => {
        // With nothing left it leaves: focus goes to the list, or to the question it opens.
        if (fresh.length === 1 && document.activeElement === event.currentTarget)
          scroller.current?.focus({ preventScroll: true });
        onGo();
      }}
      className={`aui-pop-in pointer-events-auto pointer-coarse:h-11 min-w-0 gap-1.5 rounded-full bg-aui-bg pr-3 pl-2.5 text-aui-xs shadow-md ${tone}`}
    >
      <Arrow size={14} aria-hidden="true" className="shrink-0" />
      {marks.length > 0 && (
        <span aria-hidden="true" className="flex shrink-0 items-center gap-0.5">
          {marks.map((t) => (
            <span key={t.id} className="inline-flex">
              {t.mark}
            </span>
          ))}
        </span>
      )}
      <span className="min-w-0 truncate">{said}</span>
    </Button>
  );
}
