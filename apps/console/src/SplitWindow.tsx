import { defaultCopy } from "@humagen/components";
import { ChevronLeftIcon, XIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Modal } from "@humagen/web";
import type { ReactNode, RefObject } from "react";
import { menuRow } from "./ui.tsx";

const words = defaultCopy.sessionWindows;

/**
 * The top of a large window: what it is, a quiet fact beside it, and Close at
 * the end. The dialog is named by its own hidden heading; this is what is seen.
 */
export function WindowBar({
  title,
  note,
  onBack,
  onClose,
}: {
  title: string;
  /** A quiet fact beside the title, such as when it last changed. */
  note?: ReactNode;
  /** On a phone, back from what was picked to the list. */
  onBack?: () => void;
  onClose: () => void;
}) {
  return (
    <div className="flex min-h-14 shrink-0 items-center justify-between gap-3 border-aui-border border-b py-2 pr-4 pl-5 sm:pr-3">
      <div className="flex min-w-0 items-center gap-1">
        {onBack && (
          <Button
            variant="ghost"
            size="icon-sm"
            className="-ml-1 text-aui-muted sm:hidden pointer-coarse:size-11"
            aria-label={words.back}
            title={words.back}
            onClick={onBack}
          >
            <ChevronLeftIcon size={16} aria-hidden />
          </Button>
        )}
        <p aria-hidden className="flex min-w-0 flex-wrap items-baseline gap-x-3">
          <span className="font-medium text-aui-base text-aui-fg">{title}</span>
          {note && <span className="text-aui-xs text-aui-muted">{note}</span>}
        </p>
      </div>
      <Button
        variant="ghost"
        size="icon-sm"
        className="text-aui-muted pointer-coarse:size-11"
        aria-label={words.close}
        title={words.close}
        onClick={onClose}
      >
        <XIcon size={16} aria-hidden />
      </Button>
    </div>
  );
}

/**
 * A window with a list on the left and what is picked from it on the right. A
 * phone has room for one of them: the list, then what was picked, with a way
 * back. A session's Memory and Instructions are both one of these, so they
 * open, read and close the same way.
 */
export function SplitWindow({
  open,
  title,
  label,
  opened,
  onBack,
  onClose,
  list,
  listRef,
  said,
  children,
}: {
  open: boolean;
  title: string;
  /** What the list is of, for a screen reader. */
  label: string;
  /** Something was picked: a phone shows it in place of the list. */
  opened: boolean;
  onBack: () => void;
  onClose: () => void;
  list: ReactNode;
  /** Takes the focus where a phone shows the list again. */
  listRef?: RefObject<HTMLElement | null>;
  /** What was just done, read out wherever the reader is in the window. */
  said?: string;
  children: ReactNode;
}) {
  return (
    <Modal fullScreenOnPhone open={open} title={title} onClose={onClose}>
      <WindowBar title={title} onBack={opened ? onBack : undefined} onClose={onClose} />
      <div className="flex min-h-0 flex-1">
        <nav
          ref={listRef}
          tabIndex={-1}
          aria-label={label}
          data-testid="window-list"
          className={`aui-scroll w-full shrink-0 overflow-y-auto p-2 outline-none max-sm:px-4 pb-[max(0.5rem,env(safe-area-inset-bottom))] sm:w-60 sm:border-[var(--humagen-rule)] sm:border-r ${opened ? "max-sm:hidden" : ""}`}
        >
          {list}
        </nav>
        <div
          data-testid="window-pane"
          className={`flex min-w-0 flex-1 flex-col ${opened ? "" : "max-sm:hidden"}`}
        >
          {children}
        </div>
      </div>
      <span role="status" className="sr-only">
        {said}
      </span>
    </Modal>
  );
}

/** A named group of a window's list. */
export function WindowGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="flex flex-col pb-2 last:pb-0">
      <h3 className="px-2.5 pt-2 max-sm:px-1 pb-1 text-aui-muted text-aui-xs">{title}</h3>
      <ul className="flex flex-col gap-0.5 [--row-x:0.625rem] max-sm:[--row-x:0.25rem]">
        {children}
      </ul>
    </section>
  );
}

/** One thing to pick from a window's list, and a quieter line under it. */
export function WindowRow({
  picked,
  detail,
  onPick,
  testId,
  children,
}: {
  picked: boolean;
  detail?: ReactNode;
  onPick: () => void;
  testId?: string;
  children: ReactNode;
}) {
  return (
    <li>
      <button
        type="button"
        data-testid={testId}
        aria-current={picked ? "true" : undefined}
        onClick={onPick}
        // A phone shows the list or what was picked, never both, so nothing is marked there.
        className={`${menuRow()} py-1.5 max-sm:px-1 sm:aria-[current=true]:bg-aui-hover`}
      >
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="line-clamp-2 [overflow-wrap:anywhere]">{children}</span>
          {detail && <span className="truncate text-aui-muted text-aui-xs">{detail}</span>}
        </span>
      </button>
    </li>
  );
}

/** What was picked, which scrolls, over what can be done with it, which does not. */
export function WindowPane({
  body,
  actions,
  children,
}: {
  /** Takes the focus when what it showed is gone. */
  body?: RefObject<HTMLDivElement | null>;
  actions?: ReactNode;
  children: ReactNode;
}) {
  return (
    <>
      <div
        ref={body}
        tabIndex={-1}
        className="aui-scroll flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto p-5 outline-none"
      >
        {children}
      </div>
      {actions && (
        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-[var(--humagen-rule)] border-t px-5 pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          {actions}
        </div>
      )}
    </>
  );
}
