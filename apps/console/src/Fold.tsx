import { EyeIcon, EyeOffIcon } from "@humagen/renderweb";
import type { ReactNode } from "react";

/**
 * The one way a page folds something away: its name, then an eye that shows it
 * and a slashed eye that hides it, with no arrow and no browser triangle
 * (DES-196). Fold only what is long and that few people need here (a schema, a
 * form for the rare case). A short fact, such as the model an agent runs on, is
 * written out instead.
 */
export function Fold({
  label,
  meta,
  open,
  spread = false,
  className = "",
  summaryClassName = "",
  onOpen,
  children,
}: {
  label: ReactNode;
  /** A quiet word on what is inside, such as a count, after the name. */
  meta?: ReactNode;
  /** Open to begin with. */
  open?: boolean;
  /** The eye goes to the end of the line, for a fold as wide as its box. */
  spread?: boolean;
  /** On the whole, such as a box around it. */
  className?: string;
  /** On the line that is pressed, such as its text size. */
  summaryClassName?: string;
  /** Called each time it opens, to read what it holds. */
  onOpen?: () => void;
  children: ReactNode;
}) {
  return (
    <details
      data-fold
      open={open}
      className={`min-w-0 ${className}`}
      onToggle={onOpen && ((e) => e.currentTarget.open && onOpen())}
    >
      <summary
        className={`flex min-h-8 max-w-full cursor-pointer list-none items-center gap-2 rounded-aui text-aui-sm text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden ${spread ? "" : "w-fit"} ${summaryClassName}`}
      >
        <span className={`min-w-0 ${spread && !meta ? "flex-1" : ""}`}>{label}</span>
        {meta && (
          <span
            className={`min-w-0 text-aui-xs font-normal text-aui-muted ${spread ? "flex-1" : ""}`}
          >
            {meta}
          </span>
        )}
        {/*
          The summary is the control, and says whether it is open; its eye is for the eye.
          Only the fold's own eye changes, never one inside or around it.
        */}
        <span
          aria-hidden
          className="flex size-6 shrink-0 items-center justify-center text-aui-muted [summary:hover>&]:text-aui-fg"
        >
          <EyeIcon size={16} className="[details[open]>summary_&]:hidden" />
          <EyeOffIcon size={16} className="hidden [details[open]>summary_&]:block" />
        </span>
      </summary>
      {children}
    </details>
  );
}
