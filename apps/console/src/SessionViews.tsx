import { defaultCopy } from "@humagen/components";
import { ListChecksIcon } from "@humagen/renderweb";
import type { ComponentProps, ComponentType, ReactNode } from "react";
import type { SessionProgress } from "./ActiveRuns.tsx";

/** One more row for the session's menu, such as People & Access (DES-188). */
export interface HeaderRow {
  id: string;
  label: string;
  icon: ComponentType<{ size?: number }>;
  onSelect: () => void;
  /** The header shows this itself on a wide screen. */
  phoneOnly?: boolean;
}

const focus =
  "rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-aui-accent aria-pressed:bg-aui-hover aria-pressed:text-aui-fg";
/** An icon in the header: one size, and a finger's size where there is no mouse. */
export const headerIcon = `inline-flex size-9 shrink-0 pointer-coarse:size-11 items-center justify-center ${focus}`;

/**
 * Opens a session's pane, and counts the agents that have not finished
 * (DES-097): amber while one waits on the reader, which it also says, and
 * the accent while they work. It is the one way in from the header: the pane's
 * own strip goes on to Files, Changes and the rest (PaneStrip.tsx), so it is
 * pressed while any of them is open, and pressing it then closes the pane.
 */
export function DetailsButton({
  progress,
  mark,
  ...rest
}: {
  progress?: SessionProgress;
  /** What it shows in place of its glyph: how full the session is, on a phone. */
  mark?: ReactNode;
} & Pick<ComponentProps<"button">, "aria-pressed" | "aria-expanded" | "onClick">) {
  const open = progress?.open ?? 0;
  const label = defaultCopy.details.open(open, progress?.waiting);
  const tone = progress?.waiting ? "text-aui-warn" : progress?.working ? "text-aui-accent" : "";
  return (
    <button
      type="button"
      data-session-details
      data-working={progress?.working ? "" : undefined}
      data-waiting={progress?.waiting ? "" : undefined}
      className={`${headerIcon} gap-0.5 ${tone}`}
      aria-label={label}
      title={label}
      {...rest}
    >
      {mark ?? <ListChecksIcon size={18} />}
      {open > 0 && <span className="text-aui-xs tabular-nums">{open}</span>}
    </button>
  );
}
