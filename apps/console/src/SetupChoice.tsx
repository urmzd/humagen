import { defaultCopy } from "@humagen/components";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import type { ReactNode } from "react";
import { boxedRow, button } from "./ui.tsx";

const words = defaultCopy.fold;
const quiet = buttonVariants({ variant: "secondary" });

/**
 * A setup list has three columns, the same at every depth and every width
 * (DES-199): a mark, then the words, then a button of one width. What opens
 * under a row starts where its words do.
 */
export const setupMark = "flex size-6 shrink-0 items-center justify-center";
export const setupBody = "min-w-0 pr-4 pl-14";
/** A row pressed as a whole, by the button at its end. */
export const setupRow = `${boxedRow} relative min-h-16 flex-nowrap rounded-aui transition-colors hover:bg-aui-hover motion-reduce:transition-none`;
export const setupButton = "min-w-22 shrink-0 pointer-coarse:min-w-22 after:absolute after:inset-0";

/** The label above a group of rows, where the rows do not say what they have in common. */
export const setupLabel = "pb-2 font-medium text-aui-muted text-aui-xs";

/** The numbered parts of a choice's form, under the choice. */
export const setupSteps = "flex flex-col divide-y divide-aui-border border-aui-border border-t";

/**
 * Rows inside `setupBody`, in a step that is open. The step is boxed already, so
 * they sit on hairlines and never in a box of their own, across its whole width.
 */
export const setupRows = `-mr-4 -ml-14 ${setupSteps}`;

/** Groups of rows that fill a step to its end, each under its `setupLabel`. */
export const setupGroups = "-mb-4 flex flex-col gap-6 pt-2";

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
    <div className={setupRow}>
      {children}
      <button
        type="button"
        aria-label={`${name}, ${verb}`}
        aria-expanded={open}
        aria-controls={controls}
        // Going on is an outlined button; Hide is a filled quiet one, so it never competes.
        className={`${open ? quiet : button} ${setupButton}`}
        onClick={onToggle}
      >
        {verb}
      </button>
    </div>
  );
}

/** What a thing to set up is: its mark and its name, with one line on it while it is open. */
export function SetupLine({ name, hint, mark }: { name: string; hint?: string; mark: ReactNode }) {
  return (
    <>
      <span aria-hidden className={setupMark}>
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
  /** One line on it, shown while it is open: a closed row is its name alone. */
  hint?: string;
  mark: ReactNode;
  open: boolean;
  onToggle: () => void;
  children: ReactNode;
}) {
  return (
    <>
      <SetupRow name={name} open={open} onToggle={onToggle}>
        <SetupLine name={name} hint={open ? hint : undefined} mark={mark} />
      </SetupRow>
      {open && children}
    </>
  );
}
