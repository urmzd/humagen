import { defaultCopy } from "@humagen/components";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import type { ReactNode } from "react";

const words = defaultCopy.fold;

/** Drawn as a small button, so it reads as something to press and never as a caption. */
const foldWord = `${buttonVariants({ variant: "outline", size: "xs" })} [summary:hover>&]:bg-accent`;

/**
 * The one way a page folds something away: its name, then a small button that
 * says Show or Hide, and no arrow and no browser triangle (DES-196). Fold only what is long and that few
 * people need here (a schema, a form for the rare case). A short fact, such as
 * the model an agent runs on, is written out instead.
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
  /** The word goes to the end of the line, for a fold as wide as its box. */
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
          The summary is the control, and says whether it is open; its word is for the eye.
          Only the fold's own word changes, never one inside or around it.
        */}
        <span aria-hidden className={foldWord}>
          <span className="[details[open]>summary_&]:hidden">{words.show}</span>
          <span className="hidden [details[open]>summary_&]:inline">{words.hide}</span>
        </span>
      </summary>
      {children}
    </details>
  );
}
