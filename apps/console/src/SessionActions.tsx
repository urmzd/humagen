import { defaultCopy } from "@humagen/components";
import {
  ArchiveIcon,
  CopyIcon,
  EllipsisVerticalIcon,
  FolderIcon,
  PencilIcon,
  PinIcon,
  PlusIcon,
  SettingsIcon,
  ShareIcon,
  TrashIcon,
} from "@humagen/renderweb";
import { toast } from "@humagen/renderweb/ui/sonner";
import { Modal } from "@humagen/web";
import { useRef, useState } from "react";
import { coworking, type ProjectView, type Thread } from "./api.ts";
import { publishMarks } from "./marks.ts";
import { ProjectChoices } from "./ProjectPicker.tsx";
import { href } from "./route.ts";
import { type HeaderRow, headerIcon } from "./SessionViews.tsx";
import { StopMark } from "./sessionStops.tsx";
import { button, field, MenuSeparator, menuRow, Popover, Problem, primary } from "./ui.tsx";

const words = defaultCopy.sessionPanel.actions;
const enabledAction = '[role="menuitem"]:not(:disabled):not([aria-disabled="true"])';

function focusFirstAction(menu: HTMLDivElement | null) {
  menu?.querySelector<HTMLElement>(enabledAction)?.focus({ preventScroll: true });
}

/**
 * The session's name in its header. A person who may rename it picks it and
 * types over it, in place; anyone else reads it.
 */
export function SessionTitle({
  thread,
  title,
  canManage,
  onUpdated,
}: {
  thread: Thread;
  /** The title as the header shows it. */
  title: string;
  canManage: boolean;
  onUpdated: (thread: Thread) => void;
}) {
  const [draft, setDraft] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  if (!canManage)
    return (
      <span className="block truncate" title={title}>
        {title}
      </span>
    );
  if (draft === undefined)
    return (
      <button
        type="button"
        data-testid="session-title"
        title={`${title}\n${words.rename}`}
        className="-mx-1.5 block min-h-8 pointer-coarse:min-h-11 w-[calc(100%+0.75rem)] truncate rounded-aui px-1.5 text-left hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
        onClick={() => setDraft(thread.title ?? title)}
      >
        {title}
      </button>
    );
  const save = async () => {
    const next = draft.trim();
    if (!next || next === (thread.title ?? "")) return setDraft(undefined);
    setBusy(true);
    setProblem(undefined);
    try {
      onUpdated(await coworking.rename(thread.id, next));
      setDraft(undefined);
    } catch (error) {
      setProblem(error instanceof Error ? error.message : words.failed);
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      className="flex min-w-0 items-center"
      onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}
    >
      <input
        // biome-ignore lint/a11y/noAutofocus: the name was just picked; the field is where the person types.
        autoFocus
        aria-label={words.name}
        data-testid="session-title-input"
        className="min-w-0 flex-1 rounded-aui border border-aui-border bg-aui-bg px-2 py-0.5 font-semibold text-aui-base text-aui-fg leading-6 [field-sizing:content] focus-visible:outline-2 focus-visible:outline-aui-accent"
        value={draft}
        maxLength={200}
        disabled={busy}
        onChange={(e) => setDraft(e.target.value)}
        onFocus={(e) => e.currentTarget.select()}
        onKeyDown={(e) => {
          if (e.key !== "Escape") return;
          e.preventDefault();
          setDraft(undefined);
        }}
        onBlur={(e) => {
          if (!busy && e.currentTarget.isConnected) void save();
        }}
      />
      <Problem message={problem ?? null} />
    </form>
  );
}

const headerRow = (row: HeaderRow, close: () => void) => (
  <button
    key={row.id}
    type="button"
    role="menuitem"
    data-header-row={row.id}
    className={`${menuRow()} ${row.phoneOnly ? "md:hidden" : ""}`}
    onClick={() => {
      close();
      row.onSelect();
    }}
  >
    <row.icon size={16} />
    <span className="min-w-0 flex-1">{row.label}</span>
  </button>
);

/**
 * The session's one menu, the last control in its header (DES-188): what can
 * be done to the session, by the same ownership and governed deletion as the
 * session list, under the pane's tabs (DES-096).
 */
export function SessionActions({
  thread,
  canManage,
  onChanged,
  onUpdated,
  onShare,
  projects,
  personalProject,
  views = [],
  rows = [],
  canStart,
  manageEnvironments,
  pin,
  stop,
}: {
  /** What the session's pane can show, first in the menu (DES-096). */
  views?: readonly HeaderRow[];
  /** What else the header offers here, such as People & Access. */
  rows?: readonly HeaderRow[];
  /** On a phone, where New is not beside the session, the menu offers it. */
  canStart?: boolean;
  manageEnvironments?: boolean;
  pin?: { pinned: boolean; toggle: () => Promise<void> };
  thread: Thread;
  canManage: boolean;
  onChanged: () => void;
  onUpdated: (thread: Thread) => void;
  onShare?: () => void;
  /** The projects the reader may file in. Given, the menu offers Move to Project. */
  projects?: ProjectView[] | null;
  personalProject?: string;
  /** Work going in the session, for a reader who may stop it: Stop, which reads Stopping until it ends. */
  stop?: { stopping: boolean; onStop: () => void };
}) {
  const [mode, setMode] = useState<"rename" | "delete" | "move">();
  const [title, setTitle] = useState(thread.title ?? "");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string>();
  const [archived, setArchived] = useState(false);
  const [deleted, setDeleted] = useState(false);
  const marksRequest = useRef(0);
  const act = async (operation: () => Promise<unknown>) => {
    if (busy) return;
    marksRequest.current++;
    setBusy(true);
    setProblem(undefined);
    try {
      await operation();
      onChanged();
    } catch (error) {
      setProblem(error instanceof Error ? error.message : "The session could not be updated.");
    } finally {
      setBusy(false);
    }
  };
  const archive = () =>
    act(async () => {
      const marks = await coworking.markThread(thread.id, { archived: !archived });
      publishMarks(marks);
      setArchived(!archived);
    });
  return (
    <>
      <Popover
        label={words.label}
        className={`${headerIcon} aria-expanded:bg-aui-hover aria-expanded:text-aui-fg`}
        button={<EllipsisVerticalIcon size={18} />}
        popup="menu"
        align="right"
        narrow
        onOpen={() => {
          const generation = ++marksRequest.current;
          coworking.marks().then(
            (marks) => {
              if (generation === marksRequest.current)
                setArchived(marks.archived.includes(thread.id));
            },
            (error) => {
              if (generation === marksRequest.current)
                setProblem(
                  error instanceof Error ? error.message : "Archive status could not be loaded.",
                );
            },
          );
        }}
      >
        {(close) => (
          <div
            ref={focusFirstAction}
            role="menu"
            aria-label={words.label}
            className="flex min-w-52 flex-col"
            onKeyDown={(event) => {
              if (event.key === "Tab" || event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                close();
                return;
              }
              const items = Array.from(
                event.currentTarget.querySelectorAll<HTMLElement>(enabledAction),
              );
              if (!items.length) return;
              const current = items.indexOf(event.target as HTMLElement);
              const next = {
                ArrowDown: (current + 1) % items.length,
                ArrowUp: (current - 1 + items.length) % items.length,
                Home: 0,
                End: items.length - 1,
              }[event.key];
              if (next === undefined) return;
              event.preventDefault();
              items[next]?.focus();
            }}
          >
            {canStart && (
              <>
                <a
                  href={href({ page: "new" })}
                  role="menuitem"
                  className={menuRow()}
                  onClick={close}
                >
                  <PlusIcon size={16} />
                  {words.start}
                </a>
                <MenuSeparator />
              </>
            )}
            {views.length > 0 && (
              <>
                {views.map((row) => headerRow(row, close))}
                <MenuSeparator />
              </>
            )}
            {pin && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                disabled={busy}
                onClick={() => {
                  close();
                  void act(pin.toggle);
                }}
              >
                <PinIcon size={16} />
                {pin.pinned ? words.unpin : words.pin}
              </button>
            )}
            {canManage && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                disabled={busy || deleted}
                onClick={() => {
                  close();
                  setTitle(thread.title ?? "");
                  setMode("rename");
                }}
              >
                <PencilIcon size={16} />
                {words.rename}
              </button>
            )}
            {canManage && projects !== undefined && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                disabled={busy || deleted}
                onClick={() => {
                  close();
                  setMode("move");
                }}
              >
                <FolderIcon size={16} />
                {words.move}
              </button>
            )}
            {onShare && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                onClick={() => {
                  close();
                  onShare();
                }}
              >
                <ShareIcon size={16} />
                {defaultCopy.threads.share}
              </button>
            )}
            {rows.map((row) => headerRow(row, close))}
            <button
              type="button"
              role="menuitem"
              className={menuRow()}
              onClick={async () => {
                close();
                try {
                  await navigator.clipboard.writeText(thread.id);
                  toast.success(words.copiedId);
                } catch {
                  toast.error(words.copyFailed);
                }
              }}
            >
              <CopyIcon size={16} />
              {words.copyId}
            </button>
            {manageEnvironments && (
              <a
                href={href({ page: "settings", section: "images" })}
                role="menuitem"
                className={menuRow()}
                onClick={close}
              >
                <SettingsIcon size={16} />
                {words.manageEnvironments}
              </a>
            )}
            <MenuSeparator />
            {stop && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                disabled={stop.stopping}
                onClick={() => {
                  close();
                  stop.onStop();
                }}
              >
                <StopMark />
                {stop.stopping ? defaultCopy.supervision.stopping : defaultCopy.supervision.stop}
              </button>
            )}
            <button
              type="button"
              role="menuitem"
              className={menuRow()}
              disabled={busy || deleted}
              onClick={() => {
                close();
                void archive();
              }}
            >
              <ArchiveIcon size={16} />
              {archived ? words.unarchive : words.archive}
            </button>
            {canManage && <MenuSeparator />}
            {canManage && (
              <button
                type="button"
                role="menuitem"
                className={menuRow(true)}
                disabled={busy || deleted}
                onClick={() => {
                  close();
                  setMode("delete");
                }}
              >
                <TrashIcon size={16} />
                {words.remove}
              </button>
            )}
          </div>
        )}
      </Popover>
      {(problem || archived || deleted) && (
        <div
          className="absolute top-full right-4 z-30 mt-2 w-64 rounded-aui border border-aui-border bg-aui-bg px-3 py-2 text-aui-xs shadow-lg"
          role="status"
        >
          <Problem message={problem ?? null} />
          {archived && !deleted && (
            <span>
              Archived for you.{" "}
              <button
                type="button"
                disabled={busy}
                className="underline"
                onClick={() => void archive()}
              >
                Undo
              </button>
            </span>
          )}
          {deleted && <span>Deletion requested. An administrator must approve removal.</span>}
        </div>
      )}
      {mode === "move" && (
        <Modal
          title="Move to project"
          onClose={() => {
            if (!busy) setMode(undefined);
          }}
        >
          <div className="flex flex-col gap-3 p-5">
            <h3 className="text-aui-lg font-medium">Move to project</h3>
            <ProjectChoices
              projects={projects ?? null}
              value={thread.project}
              personalProject={personalProject}
              canCreate={false}
              onCreated={() => undefined}
              close={() => setMode(undefined)}
              onChange={(next) => {
                if (next === thread.project) return;
                void act(async () => onUpdated(await coworking.move(thread.id, next)));
              }}
            />
            <Problem message={problem ?? null} />
          </div>
        </Modal>
      )}
      {mode && mode !== "move" && (
        <Modal
          title={mode === "rename" ? "Rename session" : "Delete session"}
          onClose={() => {
            if (!busy) setMode(undefined);
          }}
        >
          <form
            className="flex flex-col gap-4 p-5"
            onSubmit={(event) => {
              event.preventDefault();
              void act(async () => {
                if (mode === "rename") onUpdated(await coworking.rename(thread.id, title.trim()));
                else {
                  await coworking.archive(thread.id, true);
                  setDeleted(true);
                }
                setMode(undefined);
              });
            }}
          >
            <h3 className="text-aui-lg font-medium">
              {mode === "rename" ? "Rename session" : "Delete session?"}
            </h3>
            {mode === "rename" ? (
              <label className="flex flex-col gap-2 text-aui-sm">
                Name
                <input
                  autoFocus
                  className={field}
                  value={title}
                  maxLength={200}
                  onChange={(e) => setTitle(e.target.value)}
                />
              </label>
            ) : (
              <p className="text-aui-sm">
                This session is archived now. Nothing is deleted until an administrator approves
                removal.
              </p>
            )}
            <Problem message={problem ?? null} />
            <div className="flex justify-end gap-2">
              <button
                type="button"
                className={button}
                disabled={busy}
                onClick={() => setMode(undefined)}
              >
                Cancel
              </button>
              <button
                type="submit"
                className={primary}
                disabled={busy || (mode === "rename" && !title.trim())}
              >
                {busy ? "Saving…" : mode === "rename" ? "Save name" : "Request deletion"}
              </button>
            </div>
          </form>
        </Modal>
      )}
    </>
  );
}
