import { defaultCopy } from "@humagen/components";
import { ChevronRightIcon, smallButton, XIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Modal } from "@humagen/web";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { ApiError } from "./api.ts";
import { Confirm, Problem, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.listWindow;

/** One line of the list, and what the window shows while it is chosen. */
export interface WindowItem {
  key: string;
  /** Its one line, cut off where the column ends. */
  label: string;
  /** Before the line: whose it is, as an agent's face. */
  mark?: ReactNode;
  /** After the line: what it waits for. */
  end?: ReactNode;
  detail: ReactNode;
}

export interface WindowGroup {
  key: string;
  label: string;
  items: readonly WindowItem[];
}

/**
 * A wide window that lists what is kept on the left and shows the chosen one,
 * whole, on the right, where it is read and edited (DES-187). Memory and
 * Instructions are both one of these, opened by a row in a session's Details
 * or on a project's page, so neither is managed in the narrow pane.
 *
 * On a phone it fills the screen and shows one side at a time: the list
 * first, then the one that was pressed, with its title as the way back.
 * `picked` is that choice; with none, a wide screen shows the first.
 */
export function ListWindow({
  title,
  hint,
  open,
  onClose,
  groups,
  picked,
  onPick,
  first,
  reading = false,
  problem,
  empty,
  foot,
}: {
  title: string;
  /** One line under the title: what the list holds. */
  hint: string;
  open: boolean;
  onClose: () => void;
  groups: readonly WindowGroup[];
  picked: string | null;
  onPick: (key: string | null) => void;
  /** What a wide screen shows while nothing is picked. Left out, the first line. */
  first?: string;
  /** Nothing is read yet. */
  reading?: boolean;
  /** Part of the list could not be read, above what could. */
  problem?: ReactNode;
  /** In place of the list, when it is read and holds nothing. */
  empty: string;
  /** Under the list, behind a rule: the one thing to do that is about no single line. */
  foot?: ReactNode;
}) {
  const list = useRef<HTMLElement>(null);
  const back = useRef<HTMLButtonElement>(null);
  const shown = groups.filter((g) => g.items.length > 0);
  const items = shown.flatMap((g) => g.items);
  const chosen = items.find((i) => i.key === picked);
  const current = chosen ?? items.find((i) => i.key === first) ?? items[0];
  // A phone's list goes away as its details come, so focus goes with them, and comes back.
  const last = useRef<string | null>(null);
  useEffect(() => {
    if (!open) return;
    const was = last.current;
    last.current = picked;
    if (was === picked || !back.current) return;
    const phone = (el: HTMLElement | null | undefined) => !!el && el.getClientRects().length > 0;
    if (picked) {
      if (phone(back.current)) back.current.focus();
    } else if (was) {
      const from = list.current?.querySelector<HTMLElement>(`[data-item="${CSS.escape(was)}"]`);
      if (phone(from)) from?.focus();
    }
  }, [picked, open]);
  return (
    <Modal wide fullScreenOnPhone open={open} title={title} onClose={onClose}>
      <header className="flex shrink-0 items-start justify-between gap-4 pt-5 pr-4 pb-4 pl-6 max-sm:pt-[max(1rem,env(safe-area-inset-top))] max-sm:pl-5">
        {chosen && (
          <Button
            ref={back}
            variant="ghost"
            aria-label={words.back(title)}
            onClick={() => onPick(null)}
            className="-ml-1 min-h-11 px-0 pr-2 font-semibold text-aui-fg text-aui-lg has-[>svg]:pl-0 sm:hidden"
          >
            <ChevronRightIcon size={16} aria-hidden className="rotate-180 text-aui-muted" />
            {title}
          </Button>
        )}
        {/* The dialog is named by its own hidden heading; this one is what is seen. */}
        <div className={`flex min-w-0 flex-col gap-1 ${chosen ? "max-sm:hidden" : ""}`}>
          <p aria-hidden className="font-semibold text-aui-fg text-aui-xl">
            {title}
          </p>
          <p className="text-aui-muted text-aui-sm">{hint}</p>
        </div>
        <Button
          variant="ghost"
          size="icon"
          aria-label={words.close}
          title={words.close}
          onClick={onClose}
          className="text-aui-muted"
        >
          <XIcon className="size-[1.125rem]" />
        </Button>
      </header>
      <div className="flex min-h-0 flex-1" data-testid="list-window" data-picked={chosen?.key}>
        <nav
          ref={list}
          aria-label={title}
          className={`flex min-w-0 flex-col sm:w-[36%] sm:max-w-80 sm:shrink-0 sm:border-[var(--humagen-rule)] sm:border-r max-sm:flex-1 ${chosen ? "max-sm:hidden" : ""}`}
        >
          <div className="aui-scroll flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-3 pb-4 max-sm:px-4">
            {problem}
            {reading ? (
              <SkeletonRows count={4} className="px-3 max-sm:px-1" />
            ) : (
              items.length === 0 &&
              !problem && (
                <p className="px-3 py-1 text-aui-muted text-aui-sm max-sm:px-1">{empty}</p>
              )
            )}
            {shown.map((g) => (
              <section key={g.key} aria-label={g.label} data-group={g.key}>
                <h3 className="truncate px-3 pb-1 text-aui-muted text-aui-xs max-sm:px-1">
                  {g.label}
                </h3>
                <ul className="flex flex-col gap-px">
                  {g.items.map((i) => (
                    <li key={i.key}>
                      <Button
                        variant="ghost"
                        data-item={i.key}
                        aria-current={i === current ? "true" : undefined}
                        onClick={() => onPick(i.key)}
                        className={`w-full justify-start px-3 text-left font-normal text-aui-fg text-aui-sm max-sm:px-1 ${i === current ? "sm:bg-secondary sm:hover:bg-secondary sm:dark:hover:bg-secondary" : ""}`}
                      >
                        {i.mark && (
                          <span className="flex size-5 shrink-0 items-center justify-center text-aui-muted">
                            {i.mark}
                          </span>
                        )}
                        <span className="min-w-0 flex-1 truncate">{i.label}</span>
                        {i.end && (
                          <span className="shrink-0 text-aui-muted text-aui-xs">{i.end}</span>
                        )}
                      </Button>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </div>
          {foot && (
            <div className="mx-6 max-sm:mx-5 flex shrink-0 items-center border-[var(--humagen-rule)] border-t py-3 pb-[max(0.75rem,env(safe-area-inset-bottom))] text-aui-muted text-aui-xs">
              {foot}
            </div>
          )}
        </nav>
        <section
          aria-label={current?.label ?? title}
          data-testid="list-window-detail"
          className={`flex min-w-0 flex-1 flex-col ${chosen ? "" : "max-sm:hidden"}`}
        >
          {current && (
            <div key={current.key} className="flex min-h-0 flex-1 flex-col">
              {current.detail}
            </div>
          )}
        </section>
      </div>
    </Modal>
  );
}

/** What went wrong, in the server's words when it gave some. */
const wrong = (e: unknown, otherwise: string) => (e instanceof ApiError ? e.message : otherwise);

/**
 * The words of the chosen one: what it is, where it came from, what may be
 * done with it, then the text in a box that scrolls. Edit turns the box into
 * a field of the same size and its buttons into Save and Cancel, in the same
 * place. The draft is the window's to hold, so choosing another line, or
 * closing the window by mistake, loses nothing.
 */
export function WrittenDetail({
  title,
  facts,
  text,
  none,
  field,
  limit,
  editLabel = words.edit,
  draft,
  onDraft,
  onSave,
  onDelete,
  deleteQuestion = "",
  actions,
  shown,
  under,
  clearable = false,
}: {
  title: string;
  /** Where it belongs, when it was saved and by whom, each a fact of its own. */
  facts: readonly ReactNode[];
  text: string;
  /** Said in the box when there is no text yet. */
  none?: string;
  /** What the field is called. */
  field: string;
  /** The most characters the server keeps. */
  limit?: number;
  editLabel?: string;
  /** What is being written, or undefined while it is only read. */
  draft?: string;
  onDraft?: (text: string | undefined) => void;
  /** Left out where the reader may not change it. */
  onSave?: (text: string) => Promise<unknown>;
  onDelete?: () => Promise<unknown>;
  deleteQuestion?: string;
  /** What else may be done with it: Decline and Approve. */
  actions?: ReactNode;
  /** In the box in place of the text while it is read: what a proposal would change. */
  shown?: ReactNode;
  /** Under the box while it is read: what happened to it. */
  under?: ReactNode;
  /** It may be saved with no words in it, which clears it. */
  clearable?: boolean;
}) {
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [problem, setProblem] = useState("");
  const input = useRef<HTMLTextAreaElement>(null);
  const editing = draft !== undefined && !!onSave;
  const writing = useRef(editing);
  useEffect(() => {
    if (editing && !writing.current) input.current?.focus();
    writing.current = editing;
  }, [editing]);
  // Opened to be written, as a new one is, the field has focus from the start.
  useEffect(() => {
    if (writing.current) input.current?.focus();
  }, []);
  const run = (work: Promise<unknown>, otherwise: string) => {
    setBusy(true);
    setProblem("");
    return work
      .then(
        () => true,
        (e: unknown) => {
          setProblem(wrong(e, otherwise));
          return false;
        },
      )
      .finally(() => setBusy(false));
  };
  const next = draft?.trim() ?? "";
  const save = async () => {
    if (!onSave || busy) return;
    if (await run(onSave(next), words.saveFailed)) onDraft?.(undefined);
  };
  // As tall as its words, from a few lines up to the room there is.
  const box =
    "min-h-40 shrink rounded-aui-lg bg-[light-dark(oklch(0.07_0_0/5%),var(--aui-bg))] px-4 py-3 text-aui-fg text-aui-sm leading-relaxed";
  const buttons = editing ? (
    <>
      <Button
        size="sm"
        className={smallButton}
        disabled={busy || next === text.trim() || (!next && !clearable)}
        onClick={() => void save()}
      >
        {busy ? words.saving : words.save}
      </Button>
      <Button
        size="sm"
        variant="ghost"
        className={smallButton}
        disabled={busy}
        onClick={() => {
          setProblem("");
          onDraft?.(undefined);
        }}
      >
        {words.cancel}
      </Button>
      {limit && (
        <span className="ml-auto text-aui-muted text-aui-xs tabular-nums">
          {words.count(draft?.length ?? 0, limit)}
        </span>
      )}
    </>
  ) : asking && onDelete ? (
    <Confirm
      question={deleteQuestion}
      action={words.remove}
      onKeep={() => setAsking(false)}
      onConfirm={() => {
        setAsking(false);
        void run(onDelete(), words.removeFailed);
      }}
    />
  ) : (
    <>
      {onSave && (
        <Button
          size="sm"
          variant="secondary"
          className={smallButton}
          disabled={busy}
          onClick={() => onDraft?.(text)}
        >
          {editLabel}
        </Button>
      )}
      {onDelete && (
        <Button
          size="sm"
          variant="secondary"
          className={smallButton}
          disabled={busy}
          onClick={() => setAsking(true)}
        >
          {words.remove}
        </Button>
      )}
      {actions}
    </>
  );
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4 px-6 pb-[max(1.5rem,env(safe-area-inset-bottom))] max-sm:px-5">
      <div className="flex flex-col gap-1">
        <p className="font-medium text-aui-fg text-aui-lg [overflow-wrap:anywhere]">{title}</p>
        <p className="flex flex-wrap gap-x-3 text-aui-muted text-aui-xs">
          {facts.map((fact, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: the facts keep their order
            <span key={i} className="[overflow-wrap:anywhere]">
              {fact}
            </span>
          ))}
        </p>
      </div>
      {(onSave || onDelete || actions) && (
        <div className="flex min-h-7 flex-wrap items-center gap-2" data-testid="detail-actions">
          {buttons}
        </div>
      )}
      <Problem message={problem} />
      {editing ? (
        <textarea
          ref={input}
          aria-label={field}
          value={draft}
          maxLength={limit}
          disabled={busy}
          onChange={(e) => onDraft?.(e.target.value)}
          onKeyDown={(e) => {
            // Escape leaves the field as it was, and only then the window.
            if (e.key !== "Escape" || e.nativeEvent.isComposing) return;
            e.preventDefault();
            e.stopPropagation();
            if (draft === text) onDraft?.(undefined);
            else e.currentTarget.blur();
          }}
          // iOS zooms the page into a field whose words are smaller than 1rem.
          className={`${box} aui-scroll field-sizing-content w-full resize-none outline-none max-sm:text-[1rem]! focus-visible:outline-2 focus-visible:outline-aui-accent`}
        />
      ) : (
        // biome-ignore lint/a11y/noNoninteractiveTabindex: a long text is scrolled from the keyboard
        <div tabIndex={0} className={`${box} aui-scroll overflow-y-auto`} data-testid="detail-text">
          {shown ??
            (text ? (
              <p className="whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</p>
            ) : (
              <p className="text-aui-muted">{none}</p>
            ))}
        </div>
      )}
      {!editing && under && (
        <div className="aui-scroll min-h-7 shrink-[2] overflow-y-auto empty:hidden">{under}</div>
      )}
    </div>
  );
}
