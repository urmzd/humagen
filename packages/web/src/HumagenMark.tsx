/**
 * How the mark moves. `thinking`: each square is one degree larger than the
 * one before it, and the largest place goes round clockwise. `working`: the
 * squares ease back in turn. `idle`: the mark rests, and once in each period its
 * squares do the same once, far shallower than while it works. Without a motion the mark is still, and still is what every mark is
 * unless the place that draws it asks for a motion.
 */
export type HumagenMarkMotion = "thinking" | "working" | "idle";

/** At this size and under, thinking moves in a narrower range, so the smallest square stays a square. */
export const HUMAGEN_MARK_SMALL = 24;

/** How often an idle mark hops, in milliseconds: one loop of its keyframes in `theme.css`. */
export const HUMAGEN_MARK_IDLE_MS = 7_000;

/**
 * The Humagen mark, kept as a vector so it follows the current theme. It is
 * also the mark of work under way: with a `motion` its four squares move,
 * each about its own centre, and the mark itself stays as drawn. The motion
 * is in `theme.css` (`.hm-mark`), and stops under reduced motion.
 */
export function HumagenMark({ size = 24, motion }: { size?: number; motion?: HumagenMarkMotion }) {
  return (
    <svg
      className="hm-mark"
      data-motion={motion}
      data-small={motion === "thinking" && size <= HUMAGEN_MARK_SMALL ? "" : undefined}
      width={size}
      height={size}
      viewBox="0 0 32 32"
      aria-hidden="true"
      fill="currentColor"
    >
      <rect className="tl" x="5" y="5" width="9" height="9" rx="2.5" />
      <rect className="tr" x="18" y="5" width="9" height="9" rx="2.5" />
      <rect className="bl" x="5" y="18" width="9" height="9" rx="2.5" />
      <rect className="br" x="18" y="18" width="9" height="9" rx="2.5" />
    </svg>
  );
}
