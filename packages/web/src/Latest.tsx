import { defaultCopy } from "@humagen/components/copy";
import { ArrowDownIcon } from "@humagen/renderweb";
import { type RefObject, useCallback, useEffect, useReducer, useRef } from "react";
import { type LatestLook, latestLook, latestReduce, latestStart } from "./latestState.ts";
import { glideTo } from "./scrollGlide.ts";

const NEAR_END_PX = 48;

/**
 * Measures a scrolling list that grows at its end. `scroller` goes on the
 * element that scrolls and `content` on the one inside it that grows.
 * With `follow`, the end stays on view while the reader is at it. `look` is
 * what the LatestButton shows, and `jump` goes to the end.
 */
export function useLatest({
  working,
  follow,
  startAtEnd = true,
}: {
  working: boolean;
  follow: boolean;
  /** False for a list opened on something earlier in it. */
  startAtEnd?: boolean;
}): {
  scroller: RefObject<HTMLDivElement | null>;
  content: RefObject<HTMLDivElement | null>;
  look: LatestLook | null;
  onScroll: () => void;
  jump: () => void;
  /** Leave the end, for a list that reveals something earlier in it. */
  release: () => void;
  /** Whether the end is kept on view as the list grows. */
  stuck: RefObject<boolean>;
  /** Moves the list to a place in it that may itself move, until it is there or the reader takes over. */
  glide: (to: () => number, onEnd?: (arrived: boolean) => void) => void;
} {
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  const stuck = useRef(follow && startAtEnd);
  /** Where the list stood when it was last measured, to tell a reader going up from words coming in. */
  const stood = useRef(0);
  /** Where it stood when it was last at its end. */
  const rested = useRef<number | undefined>(undefined);
  const [state, dispatch] = useReducer(latestReduce, latestStart);
  const live = useRef(working);
  live.current = working;

  // On its way somewhere the list is not at the end and not away from it:
  // where the reader is, is measured once it arrives.
  const gliding = useRef<(() => void) | undefined>(undefined);

  const toEnd = useCallback(() => {
    const el = scroller.current;
    if (!el) return;
    el.scrollTo({ top: el.scrollHeight, behavior: "auto" });
    rested.current = el.scrollTop;
  }, []);

  const measure = useCallback(() => {
    const el = scroller.current;
    if (!el) return true;
    const left = el.scrollHeight - el.scrollTop - el.clientHeight;
    const atEnd = left < NEAR_END_PX;
    const moved = el.scrollTop - stood.current;
    stood.current = el.scrollTop;
    if (gliding.current) return atEnd;
    if (left <= 2) rested.current = el.scrollTop;
    // It is at its end, or still where its end was: words that come in between two
    // frames put the end far off before the list has followed them. A reader who
    // goes up even a little is let go at once: held until they had gone 48px, the
    // next words would pull them back. Coming down near the end takes hold again.
    if (follow) {
      const waits = stuck.current && el.scrollTop >= (rested.current ?? Infinity) - 2;
      stuck.current = left <= 2 || waits || (atEnd && moved > 1);
    }
    dispatch({ type: "moved", atEnd: atEnd || (follow && stuck.current) });
    return atEnd;
  }, [follow]);

  useEffect(() => {
    const el = content.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    let height = el.scrollHeight;
    let count = el.childElementCount;
    const observer = new ResizeObserver(() => {
      const taller = el.scrollHeight > height;
      const more = el.childElementCount > count;
      height = el.scrollHeight;
      count = el.childElementCount;
      // It asks for its place every frame, so what arrives now is allowed for.
      if (gliding.current) return;
      if (follow && stuck.current) {
        toEnd();
        return;
      }
      // A reader opening something above also makes the list taller: only
      // an answer being written, or a new entry, counts as arriving.
      if (!measure() && taller && (live.current || more)) dispatch({ type: "grew" });
    });
    observer.observe(el);
    // The list itself shrinking (the keyboard opening on a phone) keeps the latest in view too.
    if (scroller.current) observer.observe(scroller.current);
    return () => observer.disconnect();
  }, [toEnd, measure, follow]);

  const glide = useCallback(
    (to: () => number, onEnd?: (arrived: boolean) => void) => {
      const el = scroller.current;
      if (!el) return;
      gliding.current?.();
      let ended = false;
      const stop = glideTo(el, to, (arrived) => {
        ended = true;
        gliding.current = undefined;
        measure();
        onEnd?.(arrived);
      });
      if (!ended) gliding.current = stop;
    },
    [measure],
  );
  useEffect(() => () => gliding.current?.(), []);
  const jump = useCallback(() => glide(() => scroller.current?.scrollHeight ?? 0), [glide]);
  const release = useCallback(() => {
    stuck.current = false;
    dispatch({ type: "moved", atEnd: false });
  }, []);

  return {
    scroller,
    content,
    look: latestLook(state, working),
    onScroll: measure,
    jump,
    release,
    stuck,
    glide,
  };
}

const words = defaultCopy.latest;

/**
 * The control that returns to the end of a list, over its bottom edge. It
 * is drawn only while the end is off view. While an answer is being written
 * it shows three dots moving in a wave in place of the arrow (they stand
 * still for a reader who asked for less motion); after, it is the arrow
 * again, with a dot at its corner if something arrived unseen. Its name says which. It never takes focus by appearing; used from
 * the keyboard, it hands focus to the list it scrolled.
 */
export function LatestButton({
  look,
  onJump,
  scroller,
  fade = true,
  inFlow = false,
}: {
  /** Fade the list's bottom edge under the button. Off where a composer's own fade is there. */
  fade?: boolean;
  /** Keep the button in a measured parent instead of overlaying the list. */
  inFlow?: boolean;
  look: LatestLook | null;
  onJump: () => void;
  scroller: RefObject<HTMLElement | null>;
}) {
  if (!look) return null;
  const name = look === "working" ? words.working : look === "unseen" ? words.unseen : words.jump;
  return (
    <>
      {fade && (
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 bottom-0 h-16 bg-gradient-to-t from-aui-bg via-aui-bg/90 to-transparent"
        />
      )}
      <button
        type="button"
        data-layer="thread-jump"
        data-look={look}
        aria-label={name}
        title={name}
        onClick={(event) => {
          // The button leaves once the end is on view: focus goes to the list, not nowhere.
          if (document.activeElement === event.currentTarget)
            scroller.current?.focus({ preventScroll: true });
          onJump();
        }}
        className={`aui-pop-in aui-latest pointer-events-auto ${inFlow ? "" : `absolute ${fade ? "bottom-3" : "bottom-2"} left-1/2 -translate-x-1/2`} z-(--aui-z-sticky) inline-flex size-8 items-center justify-center rounded-full border border-aui-border bg-aui-bg text-aui-fg shadow-md transition-colors hover:bg-aui-surface focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-aui-accent`}
      >
        {look === "working" ? (
          <span aria-hidden="true" className="aui-latest-dots">
            <span />
            <span />
            <span />
          </span>
        ) : (
          <ArrowDownIcon size={14} />
        )}
        {look === "unseen" && <span aria-hidden="true" className="aui-latest-dot" />}
      </button>
    </>
  );
}
