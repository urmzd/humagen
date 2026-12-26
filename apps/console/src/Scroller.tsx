import { defaultCopy } from "@humagen/components/copy";
import { ArrowLeftIcon, ArrowRightIcon } from "@humagen/renderweb";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";

const arrow =
  "absolute top-1/2 z-10 inline-flex size-8 -translate-y-1/2 items-center justify-center rounded-full border border-aui-border bg-aui-bg text-aui-muted shadow-sm hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent";

/**
 * A row that is centered while it fits and scrolls sideways when it does not:
 * the edge with more to see fades to gray and gets an arrow that moves the
 * row by most of its width.
 */
export function Scroller({
  label,
  children,
  className = "",
}: {
  label: string;
  children: ReactNode;
  className?: string;
}) {
  const row = useRef<HTMLUListElement>(null);
  const [edges, setEdges] = useState({ start: false, end: false });
  const measure = useCallback(() => {
    const el = row.current;
    if (!el) return;
    setEdges({
      start: el.scrollLeft > 1,
      end: el.scrollLeft + el.clientWidth < el.scrollWidth - 1,
    });
  }, []);
  useEffect(() => {
    measure();
    const el = row.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [measure]);
  const move = (dir: 1 | -1) => {
    const el = row.current;
    // The row glides, unless the person asked for less motion.
    const still = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    el?.scrollBy({ left: dir * el.clientWidth * 0.8, behavior: still ? "auto" : "smooth" });
  };
  const fade = (side: "l" | "r") =>
    `pointer-events-none absolute inset-y-0 ${side === "l" ? "left-0 bg-gradient-to-r" : "right-0 bg-gradient-to-l"} w-12 from-aui-bg to-transparent`;
  return (
    // The arrows sit inside the caller's padding, never on the screen's edge.
    <div className={className}>
      <div className="relative">
        <ul
          ref={row}
          aria-label={label}
          onScroll={measure}
          className="flex gap-2 overflow-x-auto motion-safe:scroll-smooth [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        >
          {/* Margins of auto center the row while it fits and fall to zero once it overflows. Each gives back the gap beside it, so the first item starts at the edge. */}
          <li aria-hidden className="-mr-2 ml-auto" />
          {children}
          <li aria-hidden className="mr-auto -ml-2" />
        </ul>
        {edges.start && (
          <>
            <span aria-hidden className={fade("l")} />
            <button
              type="button"
              aria-label={defaultCopy.chat.scrollBack}
              className={`${arrow} left-0`}
              onClick={() => move(-1)}
            >
              <ArrowLeftIcon size={14} />
            </button>
          </>
        )}
        {edges.end && (
          <>
            <span aria-hidden className={fade("r")} />
            <button
              type="button"
              aria-label={defaultCopy.chat.scrollOn}
              className={`${arrow} right-0`}
              onClick={() => move(1)}
            >
              <ArrowRightIcon size={14} />
            </button>
          </>
        )}
      </div>
    </div>
  );
}
