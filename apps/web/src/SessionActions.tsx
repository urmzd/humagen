import { defaultCopy } from "@humagen/components";
import { ChevronDownIcon, EllipsisIcon } from "@humagen/render-web";
import { Modal } from "@humagen/web";
import { useRef, useState } from "react";
import { coworking, type ProjectView, type Thread } from "./api.ts";
import { publishMarks } from "./marks.ts";
import { ProjectChoices } from "./ProjectPicker.tsx";
import { button, field, MenuSeparator, menuRow, Popover, Problem, primary } from "./ui.tsx";

/** The header uses the same ownership and governed deletion as the session list. */
export function SessionActions({
  thread,
  canManage,
  onChanged,
  onUpdated,
  onShare,
  onSide,
  projects,
  personalProject,
  shownTitle,
}: {
  /**
   * The session's title as the header shows it. Given, the menu opens from
   * the title itself, with a chevron, and Rename edits the title in place.
   * Without it the menu opens from a ⋯ button and Rename is a dialog.
   */
  shownTitle?: string;
  thread: Thread;
  canManage: boolean;
  onChanged: () => void;
  onUpdated: (thread: Thread) => void;
  onShare?: () => void;
  /** Opens a private side thread from the session, where it offers one. */
  onSide?: () => void;
  /** The projects the reader may file in. Given, the menu offers Move to Project. */
  projects?: ProjectView[] | null;
  personalProject?: string;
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
  const inTitle = shownTitle !== undefined;
  const save = () =>
    act(async () => {
      const next = title.trim();
      if (next && next !== (thread.title ?? "")) onUpdated(await coworking.rename(thread.id, next));
      setMode(undefined);
    });
  if (inTitle && mode === "rename")
    return (
      <form
        className="flex min-w-0 items-center"
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <input
          // biome-ignore lint/a11y/noAutofocus: Rename was just chosen; the field is where the person types.
          autoFocus
          aria-label="Session name"
          data-testid="session-title-input"
          className="min-w-0 flex-1 rounded-aui border border-aui-border bg-aui-bg px-2 py-0.5 font-semibold text-aui-base text-aui-fg leading-6 focus-visible:outline-2 focus-visible:outline-aui-accent"
          value={title}
          maxLength={200}
          disabled={busy}
          onChange={(e) => setTitle(e.target.value)}
          onFocus={(e) => e.currentTarget.select()}
          onKeyDown={(e) => {
            if (e.key === "Escape") {
              e.preventDefault();
              setMode(undefined);
            }
          }}
          onBlur={(e) => {
            if (!busy && e.currentTarget.isConnected) void save();
          }}
        />
        <Problem message={problem ?? null} />
      </form>
    );
  return (
    <>
      <Popover
        label={inTitle ? undefined : "Session actions"}
        className={
          inTitle
            ? "-ml-1.5 inline-flex min-h-8 max-w-full min-w-0 items-center gap-1 rounded-aui px-1.5 max-md:min-h-11 pointer-coarse:min-h-11 text-left hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
            : "inline-flex size-9 items-center justify-center rounded-aui hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
        }
        button={
          inTitle ? (
            <>
              <span className="min-w-0 truncate" title={shownTitle}>
                {shownTitle}
              </span>
              <ChevronDownIcon size={16} aria-hidden className="shrink-0 text-aui-muted" />
            </>
          ) : (
            <EllipsisIcon size={18} />
          )
        }
        popup={inTitle ? "menu" : undefined}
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
          <div role="menu" aria-label="Session actions" className="flex min-w-40 flex-col">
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
                Share
              </button>
            )}
            {onSide && (
              <button
                type="button"
                role="menuitem"
                className={menuRow()}
                onClick={() => {
                  close();
                  onSide();
                }}
              >
                {defaultCopy.sideThread.open}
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
                Rename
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
                Move to Project…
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
              {archived ? "Unarchive" : "Archive"}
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
                Delete
              </button>
            )}
          </div>
        )}
      </Popover>
      {(problem || archived || deleted) && (
        <div className="basis-full text-aui-xs" role="status">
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
      {mode && mode !== "move" && !(inTitle && mode === "rename") && (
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
