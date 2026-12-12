import { defaultCopy } from "@humagen/components";
import { CheckIcon, FastForwardIcon, HandIcon } from "@humagen/renderweb";
import {
  type ComponentProps,
  type KeyboardEvent,
  type ReactElement,
  useEffect,
  useId,
  useState,
} from "react";
import { ApiError, api, coworking, type Revision, type Thread } from "./api.ts";
import { floatNote } from "./Composer.tsx";
import { useConfiguredProviders } from "./configuredProviders.ts";
import { POLICY } from "./models.ts";
import type { PaneMenuRow } from "./PaneMenu.tsx";
import { button, Popover } from "./ui.tsx";

/** Keep the mode name large enough to tap at either label length. */
const pill =
  "inline-flex h-8 pointer-coarse:h-11 shrink-0 min-w-11 items-center justify-center rounded-aui px-2 text-aui-xs text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-expanded:bg-aui-hover aria-expanded:text-aui-fg";

/** Manual asks a person to approve gated actions. Auto uses the approval agent. */
export type ApprovalMode = "ask" | "auto";

/** The built-in that decides gated actions in a session set to Auto. */
const APPROVER = "approver";

export function approvalPane(
  body: ReactElement<ComponentProps<typeof ApprovalToggle>>,
): PaneMenuRow {
  const words = defaultCopy.approvals;
  const { pending, thread, savingMode, forceAsk } = body.props;
  const mode = savingMode ?? (thread ? (thread.approval ? "auto" : "ask") : pending);
  return {
    id: "approval",
    label: words.title,
    icon: <HandIcon size={16} className="shrink-0 text-aui-muted" />,
    value: forceAsk ? words.overrideSummary : mode === "auto" ? words.auto : words.ask,
    pane: { title: words.title, done: defaultCopy.chat.picker.done, body },
  };
}

let approverRead: Promise<Revision | null> | null = null;

/** Forget the approval agent read, so the next toggle reads it again. */
export function forgetApprover() {
  approverRead = null;
}

/** An available provider or workspace policy can run the approver. Null while loading. */
export function useApproverReady(): boolean | null {
  const configured = useConfiguredProviders();
  const [approver, setApprover] = useState<Revision | null | undefined>(undefined);
  useEffect(() => {
    let live = true;
    approverRead ??= api
      .agents()
      .then((all) => all.find((a) => a.spec.name === APPROVER) ?? null)
      .catch(() => {
        approverRead = null;
        return null;
      });
    approverRead.then((a) => live && setApprover(a));
    return () => {
      live = false;
    };
  }, []);
  if (configured === null || approver === undefined) return null;
  if (approver === null) return false;
  const chain = [
    { provider: approver.spec.provider, model: approver.spec.model },
    ...(approver.spec.fallbacks ?? []),
  ];
  return chain.some((m) => m.provider === POLICY || configured.some((c) => c.name === m.provider));
}

/** Shares the approval menu between the composer and mobile settings.
 * Home applies its choice when the session starts.
 */
export function ApprovalToggle({
  thread,
  me,
  nameOf = (s) => s,
  pending = "ask",
  onPending,
  onApprovalSaved,
  savingMode,
  onSavingMode,
  forceAsk,
  onForceAsk,
  disabled = false,
  inPane = false,
}: {
  inPane?: boolean;
  /** The initial mode is still loading. */
  disabled?: boolean;
  thread?: Pick<Thread, "id" | "approval">;
  me: string;
  nameOf?: (handle: string) => string;
  pending?: ApprovalMode;
  onPending?: (mode: ApprovalMode) => void;
  onApprovalSaved?: (approval: Thread["approval"]) => void;
  savingMode?: ApprovalMode;
  onSavingMode?: (mode: ApprovalMode | undefined) => void;
  forceAsk?: boolean;
  onForceAsk?: (force: boolean) => void;
}) {
  const words = defaultCopy.approvals;
  const ready = useApproverReady();
  const once = useId();
  const [localApproval, setApproval] = useState(thread?.approval);
  const [problem, setProblem] = useState("");
  useEffect(() => setApproval(thread?.approval), [thread?.approval]);

  const approval = onApprovalSaved ? thread?.approval : localApproval;
  const mode = savingMode ?? (thread ? (approval ? "auto" : "ask") : pending);
  const someoneElse = approval && thread && approval.by !== me ? nameOf(approval.by) : "";
  const label = mode === "ask" ? words.ask : someoneElse ? words.autoFor(someoneElse) : words.auto;
  const choose = (next: ApprovalMode) => {
    if (savingMode || next === mode) return;
    setProblem("");
    if (!thread) {
      onPending?.(next);
      return;
    }
    const was = approval;
    onSavingMode?.(next);
    setApproval(next === "ask" ? undefined : { mode: next, by: me, at: new Date().toISOString() });
    coworking
      .setApprovalMode(thread.id, next)
      .then(
        (t) => {
          setApproval(t.approval);
          onApprovalSaved?.(t.approval);
        },
        (e) => {
          setApproval(was);
          setProblem(e instanceof ApiError && e.status === 403 ? e.message : words.failed);
        },
      )
      .finally(() => onSavingMode?.(undefined));
  };
  const options: { mode: ApprovalMode; name: string; hint: string }[] = [
    { mode: "ask", name: words.ask, hint: words.askHint },
    { mode: "auto", name: words.auto, hint: words.autoHint },
  ];
  const keys = (close: () => void) => (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "Escape" || e.key === "Tab") {
      e.preventDefault();
      e.stopPropagation();
      close();
      return;
    }
    const rows = [...e.currentTarget.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')];
    const at = rows.indexOf(document.activeElement as HTMLButtonElement);
    const to =
      e.key === "ArrowDown"
        ? (at + 1) % rows.length
        : e.key === "ArrowUp"
          ? (at - 1 + rows.length) % rows.length
          : e.key === "Home"
            ? 0
            : e.key === "End"
              ? rows.length - 1
              : -1;
    if (to < 0) return;
    e.preventDefault();
    rows[to]?.focus();
  };

  const modeName = mode === "ask" ? words.ask : words.auto;
  if (disabled)
    return (
      <span className="inline-flex min-w-0 items-center gap-1" data-approval-mode="loading">
        <button
          type="button"
          aria-label={`${modeName}, ${words.label}`}
          aria-disabled
          className={`${pill} cursor-default opacity-60 hover:bg-aui-hover/60 hover:text-aui-muted`}
        >
          {modeName}
        </button>
      </span>
    );
  const menu = (close?: () => void) => (
    <div
      role="menu"
      aria-label={words.label}
      aria-busy={savingMode !== undefined}
      onKeyDown={close ? keys(close) : undefined}
      className="flex flex-col"
    >
      <p aria-hidden className="px-2.5 pt-1 pb-1.5 text-aui-xs text-aui-muted">
        {words.question}
      </p>
      {options.map((o) => {
        const RowIcon = o.mode === "ask" ? HandIcon : FastForwardIcon;
        const on = o.mode === mode;
        return (
          <button
            key={o.mode}
            type="button"
            role="menuitemradio"
            aria-checked={on}
            aria-disabled={savingMode !== undefined || undefined}
            // biome-ignore lint/a11y/noAutofocus: an opened menu takes focus on its current row.
            autoFocus={!inPane && on}
            data-pane-item={inPane ? "choice" : undefined}
            data-approval-option={o.mode}
            onClick={() => {
              if (savingMode) return;
              close?.();
              choose(o.mode);
            }}
            className="flex min-h-11 w-full items-start gap-2.5 rounded-aui px-2.5 py-2 text-left outline-none hover:bg-aui-hover focus-visible:bg-aui-hover"
          >
            <RowIcon
              size={16}
              className={`mt-0.5 shrink-0 ${o.mode === "auto" ? "text-aui-warn" : "text-aui-muted"}`}
            />
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="text-aui-sm text-aui-fg">{o.name}</span>
              <span className="text-aui-xs text-aui-muted">
                {o.mode === "auto" && ready === false ? words.waiting : o.hint}
              </span>
            </span>
            <CheckIcon
              size={16}
              aria-hidden
              className={`mt-0.5 shrink-0 text-aui-fg ${on ? "" : "invisible"}`}
            />
          </button>
        );
      })}
      {someoneElse && (
        <p className="mt-1 border-[var(--humagen-rule)] border-t px-2.5 pt-2 pb-1 text-aui-xs text-aui-muted">
          {words.chosenBy(someoneElse)}
        </p>
      )}
    </div>
  );
  return (
    <div
      className={inPane ? "block" : "inline-flex min-w-0 items-center gap-1"}
      data-approval-mode={mode}
    >
      {inPane ? (
        <div className="divide-y divide-aui-border px-2.5">
          <ApprovalSwitch
            scope={words.conversation}
            label={words.automatic}
            hint={mode === "ask" ? words.askHint : ready === false ? words.waiting : words.autoHint}
            checked={mode === "auto"}
            busy={savingMode !== undefined}
            onChange={(enabled) => choose(enabled ? "auto" : "ask")}
          />
          {someoneElse && (
            <p className="py-1 text-aui-xs text-aui-muted">{words.chosenBy(someoneElse)}</p>
          )}
          {onForceAsk && (
            <div className="flex flex-col items-start gap-2 py-3">
              <span id={once} className="text-aui-xs text-aui-muted">
                {words.thisMessage}
              </span>
              <button
                type="button"
                data-pane-item="action"
                className={`${button} w-full pointer-coarse:min-h-11`}
                aria-describedby={`${once} ${once}-hint`}
                onClick={() => onForceAsk(!forceAsk)}
              >
                {forceAsk ? words.undo : words.requireApproval}
              </button>
              <span id={`${once}-hint`} aria-live="polite" className="text-aui-xs text-aui-muted">
                {forceAsk ? words.overrideEnabled : words.overrideHint}
              </span>
            </div>
          )}
        </div>
      ) : (
        <Popover
          align="right"
          popup="menu"
          label={`${words.label}: ${label}`}
          className={pill}
          button={modeName}
        >
          {menu}
        </Popover>
      )}
      {problem && (
        <span role="alert" className={inPane ? "block px-2.5 text-aui-xs" : floatNote}>
          <span className="text-aui-bad">{problem}</span>
        </span>
      )}
    </div>
  );
}

/** Approval controls decide when to ask. The server decides who can answer. */
function ApprovalSwitch({
  scope,
  label,
  hint,
  checked,
  busy,
  onChange,
}: {
  scope: string;
  label: string;
  hint: string;
  checked: boolean;
  busy?: boolean;
  onChange: (enabled: boolean) => void;
}) {
  const description = useId();
  return (
    <label className="flex cursor-pointer flex-col gap-1 py-3">
      <span id={`${description}-scope`} className="text-aui-xs text-aui-muted">
        {scope}
      </span>
      <span className="flex items-center justify-between gap-3 text-aui-sm font-medium text-aui-fg">
        {label}
        <input
          type="checkbox"
          role="switch"
          aria-checked={checked}
          aria-label={label}
          aria-describedby={`${description}-scope ${description}`}
          aria-disabled={busy || undefined}
          data-pane-item="choice"
          className="humagen-switch aria-disabled:opacity-60"
          checked={checked}
          onChange={(event) => {
            if (!busy) onChange(event.target.checked);
          }}
        />
      </span>
      <span id={description} className="text-aui-xs text-aui-muted">
        {hint}
      </span>
    </label>
  );
}
