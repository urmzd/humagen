import { defaultCopy } from "@humagen/components";
import { useId, useLayoutEffect, useRef, useState } from "react";
import { ago, useInsideGutter } from "./ui.tsx";

const words = defaultCopy.threads;

// Making a formatter costs far more than using one, and every message in a
// thread has a time, so one is shared.
const exactTime = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "long" });

/**
 * A message's exact local date and time, available without a pointer. `under` is for a time that
 * stands under its message, as a reader's own does: what it opens goes under it too.
 */
export function MessageTime({ at, under = false }: { at: string; under?: boolean }) {
  const id = useId();
  const root = useRef<HTMLSpanElement>(null);
  const panel = useRef<HTMLSpanElement>(null);
  const [hovered, setHovered] = useState(false);
  const [focused, setFocused] = useState(false);
  const [activated, setActivated] = useState(false);
  const [dismissed, setDismissed] = useState(false);
  const open = !dismissed && (hovered || focused || activated);
  const shift = useInsideGutter(panel, root, open);
  // It stands in the space between two messages, so it covers no words. At the top of the
  // window, where the page's header is, it stands under the time.
  const [below, setBelow] = useState(under);
  useLayoutEffect(() => {
    if (open) setBelow(under || (root.current?.getBoundingClientRect().top ?? 0) < 112);
  }, [open, under]);
  const date = new Date(at);
  if (!Number.isFinite(date.getTime())) return null;
  const exact = exactTime.format(date);
  return (
    <span
      ref={root}
      className="relative inline-flex"
      onMouseEnter={() => {
        setHovered(true);
        setDismissed(false);
      }}
      onMouseLeave={() => setHovered(false)}
    >
      <button
        type="button"
        aria-label={words.posted(exact)}
        aria-describedby={open ? id : undefined}
        className="min-h-6 rounded-aui text-left focus-visible:outline-2 focus-visible:outline-aui-accent"
        onFocus={() => {
          setFocused(true);
          setDismissed(false);
        }}
        onBlur={() => {
          setFocused(false);
          setActivated(false);
        }}
        onClick={() => {
          setActivated(true);
          setDismissed(false);
        }}
        onKeyDown={(event) => {
          if (event.key === "Escape") {
            setDismissed(true);
            setActivated(false);
          }
        }}
      >
        <time dateTime={at}>{ago(at)}</time>
      </button>
      {open && (
        <span
          ref={panel}
          id={id}
          role="tooltip"
          style={{ transform: `translateX(${shift}px)` }}
          className={`aui-tip absolute left-0 ${below ? "top-full mt-1" : "bottom-full mb-1"} z-40 w-max max-w-[min(20rem,75vw)] rounded-aui border border-aui-border bg-aui-pop px-2.5 py-1.5 text-aui-xs text-aui-fg shadow-lg`}
        >
          {exact}
        </span>
      )}
    </span>
  );
}
