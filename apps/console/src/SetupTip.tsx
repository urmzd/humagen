import { defaultCopy } from "@humagen/components";
import { Tooltip, XIcon } from "@humagen/renderweb";
import { useEffect, useRef } from "react";
import type { Me } from "./api.ts";
import { follow } from "./cards.tsx";
import { PLACE_ICONS } from "./placeIcons.tsx";
import { href, type Route } from "./route.ts";
import { useSetup } from "./setupSteps.ts";

const words = defaultCopy.getStarted;

/** How often going to another page reads the steps again, at most. */
const EVERY = 10_000;

/**
 * Get Started's place in the sidebar, above the account: the next step, how
 * many are done, and Hide. It is there until every step is done or the
 * person hides it, which follows them to their other devices. While agents
 * cannot answer it has no Hide: that is a fault, not a tip. Read on demand
 * (pages.ts), so a person who is done never loads it.
 */
export function SetupTip({
  me,
  at,
  shape = "card",
  blocked,
  go,
  onHide,
}: {
  me: Me;
  /** The page open now: a step may have been taken there. */
  at: Route["page"];
  /** A card in the open sidebar, one mark on the rail, and one flat line over a phone's tab bar. */
  shape?: "card" | "mark" | "line";
  blocked: boolean;
  go: (route: Route) => void;
  onHide: () => void;
}) {
  const { reading, unsure, steps, changed } = useSetup(me);
  const read = useRef({ at, when: Date.now() });
  useEffect(() => {
    if (read.current.at === at) return;
    const due = Date.now() - read.current.when > EVERY;
    read.current = { at, when: due ? Date.now() : read.current.when };
    if (due) changed();
  }, [at, changed]);

  const left = steps.filter((s) => !s.done);
  // While nothing can answer, that is what is next, whatever else is left.
  const next = (blocked && left.find((s) => s.key === "provider" || s.key === "agents")) || left[0];
  // A step whose read failed is not in the list, and may well be left.
  const finished = !reading && !unsure && !next;
  const hide = useRef(onHide);
  hide.current = onHide;
  // Every step done: put away for good, so it is not worked out again.
  useEffect(() => {
    if (finished && !blocked) hide.current();
  }, [finished, blocked]);

  // The guide says the same beside it, in full.
  if (reading || !next || at === "get-started") return null;
  const done = steps.length - left.length;
  const to: Route = { page: "get-started", step: next.key };
  const progress = words.progress(done, steps.length);
  const title = words[next.key].title;
  if (shape === "mark")
    return (
      <Tooltip label={words.next(title)}>
        <a
          href={href(to)}
          onClick={(event) => follow(event, () => go(to))}
          aria-label={words.next(title)}
          data-setup-tip
          className="relative mx-auto mb-1.5 flex size-9 items-center justify-center rounded-aui text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg/50"
        >
          <PLACE_ICONS.setup size={18} />
          <span aria-hidden className="absolute top-1 right-1 size-1.5 rounded-full bg-aui-muted" />
        </a>
      </Tooltip>
    );
  if (shape === "line")
    return (
      <section
        aria-label={words.title}
        data-setup-tip="line"
        className="mx-4 flex shrink-0 items-center gap-1"
      >
        <a
          href={href(to)}
          onClick={(event) => follow(event, () => go(to))}
          className="flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-aui text-aui-sm focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg/50"
        >
          <span className="min-w-0 flex-1 truncate text-aui-fg">{words.next(title)}</span>
          <span className="text-aui-muted tabular-nums">{progress}</span>
        </a>
        {!blocked && <Hide onHide={onHide} />}
      </section>
    );
  return (
    <section
      aria-label={words.title}
      data-setup-tip
      className="humagen-fade relative mx-2 mb-2 shrink-0 rounded-aui-lg border border-aui-border bg-aui-surface"
    >
      <a
        href={href(to)}
        onClick={(event) => follow(event, () => go(to))}
        className="flex flex-col gap-2 rounded-aui-lg p-3 transition-colors hover:bg-aui-hover/60 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg/50"
      >
        <span
          className={`flex items-baseline gap-2 text-aui-xs text-aui-muted ${blocked ? "" : "pr-7"}`}
        >
          <span className="min-w-0 flex-1 truncate">{words.title}</span>
          <span className="tabular-nums">{progress}</span>
        </span>
        <span className="truncate font-medium text-aui-fg text-aui-sm">{title}</span>
        <SetupProgress done={done} total={steps.length} />
      </a>
      {!blocked && <Hide onHide={onHide} className="absolute top-1 right-1" />}
    </section>
  );
}

function Hide({ onHide, className = "" }: { onHide: () => void; className?: string }) {
  return (
    <button
      type="button"
      aria-label={words.hide}
      title={words.hide}
      onClick={onHide}
      className={`${className} inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg/50 pointer-coarse:size-11`}
    >
      <XIcon size={14} />
    </button>
  );
}

/** How far along the steps are, as a bar. The count beside it says it in words. */
export function SetupProgress({ done, total }: { done: number; total: number }) {
  return (
    <span aria-hidden className="block h-1 w-full overflow-hidden rounded-full bg-aui-hover">
      <span
        className="block h-full rounded-full bg-aui-fg transition-[width] duration-200 motion-reduce:transition-none"
        style={{ width: `${total ? (done / total) * 100 : 0}%` }}
      />
    </span>
  );
}
