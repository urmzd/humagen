import { defaultCopy } from "@humagen/components";
import { EyeIcon, EyeOffIcon } from "@humagen/renderweb";
import { type ReactNode, useId } from "react";
import { boxedRow, button } from "./ui.tsx";

const words = defaultCopy.fold;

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

/** Shows and hides, in the button's column and as wide, with no box: only an action is a button. */
const setupEye =
  "flex h-9 w-22 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:h-11 after:absolute after:inset-0";

/** A form's fields, two to a row where there is room. */
export const setupFields = "grid w-full min-w-0 gap-3 sm:grid-cols-2";

/**
 * A form's actions, under its fields. They are one width: from the words to the
 * end of the button column on a phone, one under the other, and side by side
 * where there is room.
 */
export const setupActions = "grid w-full gap-2 sm:w-fit sm:auto-cols-fr sm:grid-flow-col";

/** The last part of a step, across it on a hairline: what to do with the parts above. */
export const setupEnd = "-mr-4 -ml-14 border-aui-border border-t py-4 pr-4 pl-14";

/** The numbered parts of a choice's form, under the choice. */
export const setupSteps = "flex flex-col divide-y divide-aui-border border-aui-border border-t";

/**
 * Rows inside `setupBody`, in a step that is open. The step is boxed already, so
 * they sit on hairlines and never in a box of their own, across its whole width.
 */
export const setupRows = `-mr-4 -ml-14 ${setupSteps}`;

/** The parts of a step, `SetupGroup`s, which fill it to its end. */
export const setupGroups = "-mb-4 flex min-w-0 flex-col gap-6 pt-2";

/**
 * One part of a step: a label above its rows, for what they have in common. A
 * part few people need starts hidden, with an eye in the button column.
 */
export function SetupGroup({
  label,
  open = true,
  onToggle,
  children,
}: {
  label: string;
  open?: boolean;
  onToggle?: () => void;
  children: ReactNode;
}) {
  const id = useId();
  const verb = open ? words.hide : words.show;
  return (
    <section aria-label={label}>
      <div className="relative flex items-center justify-between gap-4 pb-2">
        <h4 className="font-medium text-aui-muted text-aui-xs">{label}</h4>
        {onToggle && (
          <button
            type="button"
            aria-label={`${label}, ${verb}`}
            title={verb}
            aria-expanded={open}
            aria-controls={id}
            className={`${setupEye} -my-3`}
            onClick={onToggle}
          >
            {open ? <EyeOffIcon size={18} /> : <EyeIcon size={18} />}
          </button>
        )}
      </div>
      {open && <div id={id}>{children}</div>}
    </section>
  );
}

/**
 * The row of something to set up: what it is, then the button that opens its
 * form under it. The button says what it does, Set Up or Change. While the form
 * is open a slashed eye takes its place and hides it. The rest of the row is
 * pressed as part of it. No arrow (DES-196).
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
        title={open ? verb : undefined}
        className={open ? setupEye : `${button} ${setupButton}`}
        onClick={onToggle}
      >
        {open ? <EyeOffIcon size={18} /> : verb}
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
