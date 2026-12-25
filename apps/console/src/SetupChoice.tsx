import { defaultCopy } from "@humagen/components";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import type { ReactNode } from "react";
import { boxedRow, button } from "./ui.tsx";

const words = defaultCopy.fold;
const quiet = buttonVariants({ variant: "secondary" });

/** The numbered parts of a choice's form, under the choice. */
export const setupSteps = "flex flex-col divide-y divide-aui-border border-aui-border border-t";

/**
 * The row of something to set up: what it is, then the button that opens its
 * form under it. The button says what it does, Set Up or Change, and Hide
 * while the form is open, and looks like the button it is; the rest of the row
 * is pressed as part of it. No arrow (DES-196).
 */
export function SetupRow({
  name,
  action = words.setUp,
  open,
  controls,
  onToggle,
  children,
}: {
  /** What it sets up, read before the button's word: "Anthropic, Set Up". */
  name: string;
  action?: string;
  open: boolean;
  /** The id of the form it opens. */
  controls?: string;
  onToggle: () => void;
  /** Its mark, its name and one line. */
  children: ReactNode;
}) {
  const verb = open ? words.hide : action;
  return (
    <div
      className={`${boxedRow} relative min-h-16 flex-nowrap rounded-aui transition-colors hover:bg-aui-hover motion-reduce:transition-none`}
    >
      {children}
      <button
        type="button"
        aria-label={`${name}, ${verb}`}
        aria-expanded={open}
        aria-controls={controls}
        // Going on is an outlined button; Hide is a filled quiet one, so it never competes.
        className={`${open ? quiet : button} shrink-0 after:absolute after:inset-0`}
        onClick={onToggle}
      >
        {verb}
      </button>
    </div>
  );
}

/** What a thing to set up is: its mark, its name and one line. */
export function SetupLine({ name, hint, mark }: { name: string; hint?: string; mark: ReactNode }) {
  return (
    <>
      <span aria-hidden className="flex size-8 shrink-0 items-center justify-center">
        {mark}
      </span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="text-aui-fg text-aui-sm">{name}</span>
        {hint && <span className="text-aui-muted text-aui-xs">{hint}</span>}
      </span>
    </>
  );
}

/** One of a list of things to set up, a model provider or an integration, with its form under it. */
export function SetupChoice({
  name,
  hint,
  mark,
  open,
  onToggle,
  children,
}: {
  name: string;
  hint?: string;
  mark: ReactNode;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}) {
  return (
    <>
      <SetupRow name={name} open={open} onToggle={onToggle}>
        <SetupLine name={name} hint={hint} mark={mark} />
      </SetupRow>
      {open && children}
    </>
  );
}
