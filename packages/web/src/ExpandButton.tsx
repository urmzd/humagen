import { ChevronDownIcon } from "@humagen/renderweb";
import { cn } from "@humagen/renderweb/lib/utils";
import type { ButtonHTMLAttributes, ReactNode } from "react";
import { usePresence } from "./Presence.tsx";

/**
 * What opens the rest of a line: a row, a failure or a request says itself in
 * one line, and this chevron after it opens why, what to do next and its
 * facts under it (DES-176). It turns over while they show.
 */
export function ExpandButton({
  open,
  controls,
  label,
  className,
  ...rest
}: {
  open: boolean;
  /** The id of what it opens. */
  controls: string;
  /** Names it, as the chevron says nothing to a screen reader. */
  label: string;
} & Omit<ButtonHTMLAttributes<HTMLButtonElement>, "type" | "aria-label">) {
  return (
    <button
      type="button"
      aria-expanded={open}
      aria-controls={controls}
      aria-label={label}
      className={cn(
        "inline-flex size-7 shrink-0 items-center justify-center rounded-aui-sm text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11",
        className,
      )}
      {...rest}
    >
      <ChevronDownIcon
        size={16}
        className={cn(
          "transition-transform duration-(--aui-dur-row) motion-reduce:transition-none",
          open && "rotate-180",
        )}
      />
    </button>
  );
}

/**
 * What an `ExpandButton` opens. Its height eases open and shut, so the rows
 * under it slide rather than jump, and it is in the page only while it shows
 * or is on its way out.
 */
export function Expand({
  open,
  id,
  className,
  children,
}: {
  open: boolean;
  id?: string;
  /** On what it holds. */
  className?: string;
  children: ReactNode;
}) {
  const { mounted } = usePresence(open, 200);
  if (!mounted) return null;
  return (
    <div className="aui-collapse aui-expand" data-open={open}>
      <div id={id} inert={!open} className={className}>
        {children}
      </div>
    </div>
  );
}
