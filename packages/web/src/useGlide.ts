import { type RefObject, useLayoutEffect, useRef } from "react";
import { cssTime } from "./cssTime";

/** Longer lists change without motion: what moved is off the screen, and measuring it is not free. */
const MOST = 80;

const reduced = () =>
  typeof window !== "undefined" &&
  !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

function placesOf(list: HTMLElement, rows: string): Map<HTMLElement, number> {
  const all = list.querySelectorAll<HTMLElement>(rows);
  if (all.length > MOST) return new Map();
  return new Map([...all].map((row) => [row, row.getBoundingClientRect().top]));
}

/**
 * A list whose rows glide to their new places when it changes, in place of
 * jumping: one that arrives fades in where it stands, and the rest close up
 * over one that leaves (DES-181). `of` is what the list holds, in order, and
 * anything that comes and goes above it; the rows are only measured when that
 * changes. Give the ref to the list. `rows`
 * says which of its elements move, none of them inside another.
 */
export function useGlide<E extends HTMLElement>(
  of: readonly string[],
  rows = ":scope > *",
): RefObject<E | null> {
  const list = useRef<E>(null);
  const key = of.join("\n");
  const drawn = useRef(key);
  const before = useRef<Map<HTMLElement, number>>(undefined);
  const moving = useRef(new Map<HTMLElement, Animation>());
  // Read before React changes the page: where each row stands now, mid-glide or not.
  if (drawn.current !== key && list.current && !reduced())
    before.current = placesOf(list.current, rows);
  useLayoutEffect(() => {
    drawn.current = key;
    const was = before.current;
    before.current = undefined;
    // The first rows a list ever shows are not news.
    if (!was?.size || !list.current || typeof list.current.animate !== "function") return;
    for (const [, glide] of moving.current) glide.cancel();
    moving.current.clear();
    const css = getComputedStyle(list.current);
    const timing = {
      duration: cssTime("--aui-dur-row", 180, list.current),
      easing: css.getPropertyValue("--aui-ease-arrive").trim() || "ease-out",
    };
    for (const [row, top] of placesOf(list.current, rows)) {
      const from = was.get(row);
      const shift = from === undefined ? 0 : from - top;
      if (from !== undefined && Math.abs(shift) < 1) continue;
      // Too far to follow with the eye, so it fades in at its place.
      const glide = row.animate(
        from === undefined || Math.abs(shift) > window.innerHeight
          ? [{ opacity: 0 }, { opacity: 1 }]
          : [{ translate: `0 ${shift}px` }, { translate: "0 0" }],
        timing,
      );
      moving.current.set(row, glide);
      // A glide cut short by the next change is not a failure.
      glide.finished?.catch(() => {});
      glide.onfinish = () => moving.current.delete(row);
    }
  }, [key, rows]);
  return list;
}
