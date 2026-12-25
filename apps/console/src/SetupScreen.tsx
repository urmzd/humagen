import { defaultCopy } from "@humagen/components";
import { ArrowLeftIcon, XIcon } from "@humagen/renderweb";
import { buttonVariants } from "@humagen/renderweb/ui/button";
import { ExpandButton } from "@humagen/web";
import { type ReactNode, useEffect, useId, useRef } from "react";
import type { FlowStep } from "./setupFlow.ts";
import { boxedRows, primary } from "./ui.tsx";

const words = defaultCopy.getStarted;
const fold = defaultCopy.fold;

/*
 * The screens of Get Started and of a project's setup (DES-200): one question each, in one column at one
 * place, so nothing moves from a screen to the next but what is asked. The
 * heading, the answer, then the actions, which start with Continue.
 */

/** A form's fields, two to a row where there is room. */
export const setupFields = "grid w-full min-w-0 gap-3 sm:grid-cols-2";

/**
 * A screen's actions, one width each: one under the other on a phone, side by
 * side where there is room (DES-199). They stay in view under a long screen,
 * except over a phone's keyboard, where they would cover the field.
 */
export const setupActions =
  "sticky bottom-0 -mx-4 -my-3 grid gap-2 bg-aui-bg px-4 py-3 sm:auto-cols-fr sm:grid-flow-col [[data-keyboard]_&]:static";

/**
 * The ways out of a screen: an icon alone, no box, so Continue is the one
 * button that stands out. Its drawing, not its edge, lines up with the column,
 * except under a finger, whose larger target stays clear of the screen's edge.
 */
const wayOut = `${buttonVariants({ variant: "ghost", size: "icon" })} text-aui-muted`;

/**
 * The frame every screen stands in: a left arrow back and a cross to leave at
 * the top, and at the bottom a dot for each step, which opens it.
 */
export function SetupFrame<K extends string>({
  title,
  steps,
  at,
  onStep,
  onBack,
  onLater,
  later = words.later,
  children,
}: {
  /** What is being set up, where it is not the workspace: a project's name. */
  title?: string;
  steps: FlowStep<K>[];
  at?: K;
  onStep: (step: K) => void;
  /** Without it there is nothing before this screen. */
  onBack?: () => void;
  /** Leaves the guide with steps left. */
  onLater?: () => void;
  /** Names the cross. */
  later?: string;
  children: ReactNode;
}) {
  const done = steps.filter((s) => s.done).length;
  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <header className="flex min-h-14 shrink-0 items-center justify-between gap-2 px-4 pt-[max(0.5rem,env(safe-area-inset-top))] pb-2">
        {onBack ? (
          <button
            type="button"
            aria-label={words.back}
            title={words.back}
            className={`${wayOut} -ml-3 pointer-coarse:ml-0`}
            onClick={onBack}
          >
            <ArrowLeftIcon className="size-5" />
          </button>
        ) : (
          // As wide as the arrow, so the title keeps its place.
          <span className="-ml-3 size-9 pointer-coarse:ml-0 pointer-coarse:size-11" />
        )}
        {title && (
          <p className="min-w-0 flex-1 truncate text-center text-aui-muted text-aui-sm">{title}</p>
        )}
        {onLater && (
          <button
            type="button"
            aria-label={later}
            title={later}
            className={`${wayOut} -mr-3 pointer-coarse:mr-0`}
            onClick={onLater}
          >
            <XIcon className="size-5" />
          </button>
        )}
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto w-full max-w-lg px-4 pt-8 pb-3 sm:pt-[clamp(1.5rem,8dvh,8rem)]">
          {children}
        </div>
      </div>
      {steps.length > 0 && (
        <nav
          aria-label={words.progressDone(done, steps.length)}
          className="shrink-0 px-4 pt-1 pb-[max(0.5rem,env(safe-area-inset-bottom))]"
        >
          <ol className="flex justify-center">
            {steps.map((s) => {
              const name = `${s.title}, ${s.done ? words.done : words.notDone}`;
              const here = s.key === at;
              return (
                <li key={s.key} data-step={s.key} data-done={String(s.done)}>
                  <button
                    type="button"
                    aria-label={name}
                    title={s.title}
                    aria-current={here ? "step" : undefined}
                    className="group flex h-9 min-w-7 items-center justify-center focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:h-11 pointer-coarse:min-w-9"
                    onClick={() => onStep(s.key)}
                  >
                    <span
                      aria-hidden
                      className={`block h-2 rounded-full border transition-[width] motion-reduce:transition-none ${
                        here
                          ? "w-6 border-aui-fg bg-aui-fg"
                          : `w-2 border-aui-muted group-hover:border-aui-fg ${s.done ? "bg-aui-muted" : ""}`
                      }`}
                    />
                  </button>
                </li>
              );
            })}
          </ol>
        </nav>
      )}
    </div>
  );
}

/**
 * One screen: what it asks, one line on why, then the answer. It takes the
 * focus as it opens, so a screen reader says what is asked: its first field
 * where there is a keyboard, else its heading, since a phone's keyboard would
 * cover the screen.
 */
export function SetupScreen({
  title,
  hint,
  children,
}: {
  title: string;
  hint?: string;
  children: ReactNode;
}) {
  const el = useRef<HTMLElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    const touch = window.matchMedia?.("(pointer: coarse)").matches;
    const first = touch ? null : el.current?.querySelector<HTMLElement>("[data-first]");
    (first ?? heading.current)?.focus({ preventScroll: true });
  }, []);
  const id = useId();
  return (
    <section ref={el} aria-labelledby={id} className="humagen-fade flex min-w-0 flex-col gap-6">
      <div className="flex flex-col gap-1">
        <h1
          ref={heading}
          id={id}
          tabIndex={-1}
          className="humagen-display text-balance font-semibold text-[1.875rem] text-aui-fg leading-[1.15] outline-none"
        >
          {title}
        </h1>
        {hint && <p className="text-pretty text-aui-muted text-aui-sm">{hint}</p>}
      </div>
      {children}
    </section>
  );
}

/**
 * What to do with the answer: Continue, which saves it and moves on, then what
 * else there is, then Skip where agents can do without an answer.
 */
export function SetupActions({
  label = words.proceed,
  disabled,
  onNext,
  onSkip,
  children,
}: {
  /** What Continue says while it saves, or where it does more than go on. */
  label?: string;
  disabled?: boolean;
  /** Without it, Continue submits the form it is in. */
  onNext?: () => void;
  onSkip?: () => void;
  children?: ReactNode;
}) {
  return (
    <div className={setupActions}>
      <button
        type={onNext ? "button" : "submit"}
        className={primary}
        disabled={disabled}
        onClick={onNext}
      >
        {label}
      </button>
      {children}
      {onSkip && (
        <button type="button" className={buttonVariants({ variant: "ghost" })} onClick={onSkip}>
          {words.skip}
        </button>
      )}
    </div>
  );
}

/**
 * One group of a screen: a label for what its rows have in common, then the
 * rows, in a box. A group few people need starts hidden, with an eye.
 */
export function SetupGroup({
  label,
  open = true,
  onToggle,
  children,
}: {
  label?: string;
  open?: boolean;
  onToggle?: () => void;
  /** `SetupItem`s. */
  children: ReactNode;
}) {
  const id = useId();
  const verb = open ? fold.hide : fold.show;
  return (
    <section aria-label={label} className="flex min-w-0 flex-col gap-2">
      {label && (
        <div className="flex min-h-5 items-center justify-between gap-4">
          <h2 className="font-medium text-aui-muted text-aui-xs">{label}</h2>
          {onToggle && (
            <ExpandButton
              open={open}
              controls={id}
              label={`${label}, ${verb}`}
              className="-my-1 mr-2.5 pointer-coarse:-my-3 pointer-coarse:mr-0.5"
              onClick={onToggle}
            />
          )}
        </div>
      )}
      {open && (
        <ul id={id} className={boxedRows}>
          {children}
        </ul>
      )}
    </section>
  );
}

/**
 * One row of a group, in three columns: its mark, its name and one line, and
 * the control at its end. With a `control` that is chosen, a radio button or a
 * checkbox, the whole row is its label.
 */
export function SetupItem({
  name,
  hint,
  mark,
  control,
  choice = false,
}: {
  name: string;
  hint?: ReactNode;
  mark?: ReactNode;
  control?: ReactNode;
  /** The control is a radio button or a checkbox: the row presses it. */
  choice?: boolean;
}) {
  const Row = choice ? "label" : "div";
  return (
    <li className="group/item">
      <Row
        className={`flex min-h-12 pointer-coarse:min-h-14 min-w-0 items-center gap-3 px-4 py-2.5 group-first/item:rounded-t-aui group-last/item:rounded-b-aui ${
          choice
            ? "cursor-pointer transition-colors hover:bg-aui-hover has-[[type=radio]:checked]:bg-aui-hover has-disabled:cursor-default motion-reduce:transition-none"
            : ""
        }`}
      >
        {mark && (
          <span aria-hidden className="flex size-6 shrink-0 items-center justify-center">
            {mark}
          </span>
        )}
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="text-aui-fg text-aui-sm">{name}</span>
          {hint && <span className="text-aui-muted text-aui-xs">{hint}</span>}
        </span>
        {control}
      </Row>
    </li>
  );
}

/** One choice of several, taken on by Continue. */
export function SetupPick({
  group,
  value,
  picked,
  onPick,
  ...item
}: {
  /** The name its radio buttons share. */
  group: string;
  value: string;
  picked: string | null;
  onPick: (value: string) => void;
  name: string;
  hint?: string;
  mark?: ReactNode;
}) {
  return (
    <SetupItem
      {...item}
      choice
      control={
        <input
          type="radio"
          name={group}
          value={value}
          checked={picked === value}
          onChange={() => onPick(value)}
          className="size-4 shrink-0 accent-aui-accent"
        />
      }
    />
  );
}
