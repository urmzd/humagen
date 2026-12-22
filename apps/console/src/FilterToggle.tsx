import { defaultCopy } from "@humagen/components";
import { SlidersIcon } from "@humagen/renderweb";

/**
 * A phone's one button for the filters that narrow a list, which stay out of
 * view until asked for. It is marked while any is on, so a short list says why.
 */
export function FilterToggle({
  on,
  open,
  onToggle,
  className = "sm:hidden",
}: {
  /** How many of the filters it opens are on. */
  on: number;
  open: boolean;
  onToggle: () => void;
  /** Where there is room for the filters themselves, and so not for this. */
  className?: string;
}) {
  return (
    <button
      type="button"
      aria-label={defaultCopy.attention.filters(on)}
      aria-expanded={open}
      className={`relative inline-flex size-9 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11 ${className} ${open ? "bg-aui-hover text-aui-fg" : ""}`}
      onClick={onToggle}
    >
      <SlidersIcon size={18} aria-hidden />
      {on > 0 && (
        <span aria-hidden className="absolute top-2 right-2 size-2 rounded-full bg-aui-accent" />
      )}
    </button>
  );
}
