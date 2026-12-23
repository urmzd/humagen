import { defaultCopy } from "@humagen/components";
import { Markdown } from "@humagen/primitives";
import {
  ChevronLeftIcon,
  DiffIcon,
  DocumentText,
  DownloadIcon,
  documentSet,
  FileIcon,
  FolderIcon,
  HistoryIcon,
  MarkdownHeadingContext,
  MessageIcon,
  PlusIcon,
  SaveIcon,
  smallButton,
  TrashIcon,
  UploadIcon,
  WebSurface,
  XIcon,
} from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Input } from "@humagen/renderweb/ui/input";
import { ChangeReview, CodeEditor, FileTree, Inspector, MoreMenu } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useId, useRef, useState } from "react";
import { ApiError, api } from "./api.ts";
import { FileBody, NativePreview, type Previewed } from "./Deliverables.tsx";
import { recordFileDelete, recordFileSave } from "./fileActivity.ts";
import { type ConversationView, href } from "./route.ts";
import { SaveToMyFiles } from "./SaveToMyFiles.tsx";
import { Empty, Segmented, SkeletonRows } from "./ui.tsx";
import { WorkspaceFileHistory } from "./WorkspaceFileHistory.tsx";
import {
  documentType,
  MAX_WORKSPACE_FILE_BYTES,
  notText,
  staticWorkspaceHTML,
  validWorkspacePath,
  type WorkspaceFileContent,
  type WorkspaceFileList,
  type WorkspaceFileRestore,
  workspaceFiles,
  workspaceFileUrl,
} from "./workspace-files.ts";
import { workspaceReviewPrompt } from "./workspace-review.ts";

const words = defaultCopy.workspaceFiles;
type Draft = WorkspaceFileContent & {
  base: string;
  conflict?: boolean;
  latest?: WorkspaceFileContent;
};
const nameOf = (path: string) => path.split("/").at(-1) || path;
/** A page to read opens as one. Code, and anything being written, opens to edit. */
const reads = (path: string) => /\.(md|markdown|mdown|html?)$/i.test(path);
const isPatch = (path: string) => /\.(diff|patch)$/i.test(path);
/** How often the files are read again while they are on screen: agents write them too. */
const AGENTS_WORKING_MS = 4_000;
const QUIET_MS = 20_000;
/** Past this many files a list is searched, not read. */
const SEARCH_FROM = 8;
const changed = (draft: Draft) => draft.content !== draft.base || !draft.revision;
const asDraft = (file: WorkspaceFileContent): Draft => ({ ...file, base: file.content });

function Preview({ path, content }: { path: string; content: string }) {
  if (content.length > 512 * 1024)
    return <p className="text-aui-muted text-aui-xs">{words.previewLarge}</p>;
  if (/\.html?$/i.test(path))
    return (
      <div className="flex min-w-0 flex-col gap-2">
        <p className="text-aui-xs text-aui-muted">{words.staticHTML}</p>
        <iframe
          title={`${words.preview}: ${path}`}
          sandbox=""
          referrerPolicy="no-referrer"
          srcDoc={staticWorkspaceHTML(content)}
          className="min-h-96 w-full rounded-aui border border-aui-border bg-white"
        />
      </div>
    );
  return (
    <WebSurface className="min-w-0 overflow-hidden py-1">
      {/\.md(?:own|arkdown)?$/i.test(path) ? (
        <MarkdownHeadingContext.Provider value={2}>
          <Markdown text={content} />
        </MarkdownHeadingContext.Provider>
      ) : (
        <DocumentText lines={content.replace(/\n$/, "").split("\n")} set={documentSet(path)} />
      )}
    </WebSurface>
  );
}

/** Asks once before something that cannot be taken back, on the line it was asked from. */
function Asked({
  words: said,
  no,
  yes,
  busy,
  onNo,
  onYes,
}: {
  words: string;
  no: string;
  yes: string;
  busy: boolean;
  onNo: () => void;
  onYes: () => void;
}) {
  return (
    <div role="alert" className="flex flex-wrap items-center justify-end gap-1.5 text-aui-xs">
      <p className="min-w-0 flex-1 basis-48">{said}</p>
      <Button variant="ghost" size="sm" className={smallButton} onClick={onNo}>
        {no}
      </Button>
      <Button
        variant="destructive"
        size="sm"
        className={smallButton}
        disabled={busy}
        onClick={onYes}
      >
        {yes}
      </Button>
    </div>
  );
}

/**
 * A working file that is not text: a document or a picture an agent wrote.
 * It is drawn by the previewer an artifact is drawn by, and can be downloaded.
 * There is nothing to edit, so it has no draft.
 */
function Document({ thread, path }: { thread: string; path: string }) {
  const [slide, setSlide] = useState(0);
  const type = documentType(path);
  const file: Previewed = {
    title: nameOf(path),
    mime: type ?? "application/octet-stream",
    content: workspaceFileUrl(thread, path),
    inline: workspaceFileUrl(thread, path, true),
    failed: words.previewFailed,
  };
  return (
    <div className="min-w-0 py-2" data-slot="workspace-document">
      {type ? (
        <FileBody file={file} slide={slide} onSlide={setSlide} />
      ) : (
        // A type with no preview is not fetched only to say so.
        <NativePreview file={file} preview={{ kind: "none" }} slide={0} onSlide={setSlide} />
      )}
    </div>
  );
}

/** The host owns saved bytes and identity; the editor and review only emit actions. */
export function WorkspaceFiles({
  thread,
  open,
  onClose,
  view,
  onView,
  onRequest,
  onPublished,
  frame,
}: {
  thread: string;
  open: boolean;
  onClose: () => void;
  view: ConversationView;
  onView: (view: ConversationView) => void;
  onRequest?: (text: string) => void;
  onPublished?: (id: string) => void;
  /** Frames the body instead of the files' own inspector. */
  frame?: (body: ReactNode) => ReactNode;
}) {
  const [listing, setListing] = useState<WorkspaceFileList | null>(null);
  const [tabs, setTabs] = useState<Record<string, Draft>>({});
  // The paths whose bytes were found not to be text, each with the revision
  // it was found at ("" when the files were not listed yet). They are
  // previewed, never edited, and not read as text again until they change.
  const [documents, setDocuments] = useState<Record<string, string>>({});
  const [selected, setSelected] = useState(view.file ?? "");
  const [filter, setFilter] = useState("");
  const [newPath, setNewPath] = useState("");
  const [creating, setCreating] = useState(false);
  const [showHistory, setShowHistory] = useState(false);
  const [loading, setLoading] = useState(false);
  const [loadingPath, setLoadingPath] = useState("");
  const [busy, setBusy] = useState("");
  const [problem, setProblem] = useState("");
  const [note, setNote] = useState("");
  const [canPublish, setCanPublish] = useState(false);
  const [keeping, setKeeping] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [published, setPublished] = useState("");
  const upload = useRef<HTMLInputElement>(null);
  const pathId = useId();
  const refreshId = useRef(0);
  const [readAttempt, setReadAttempt] = useState(0);
  const live = useRef(true);
  const drafts = useRef(tabs);
  drafts.current = tabs;
  // The files as last listed, known the moment they arrive: a refusal that
  // lands before the next render still records the revision it is about.
  const listed = useRef<WorkspaceFileList | null>(null);
  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);
  const path = view.file ?? selected;
  const shown = useRef(path);
  shown.current = path;
  const draft = tabs[path];
  const isDocument = path in documents;
  const writable = listing?.writable === true;
  const dirty = draft ? changed(draft) : false;
  const mode = view.workspaceTab ?? (reads(path) && !dirty ? "preview" : "edit");
  const failed = useCallback((error: unknown) => {
    if (live.current) setProblem(error instanceof Error ? error.message : words.failed);
  }, []);
  const choose = (next: string) => {
    setSelected(next);
    setDeleting(false);
    setKeeping(false);
    setCreating(false);
    setPublished("");
    setProblem("");
    setNote("");
    onView({ ...view, panel: "workspace", file: next || undefined, workspaceTab: undefined });
  };
  const leave = useRef(choose);
  leave.current = choose;
  const changeMode = (next: "edit" | "preview" | "changes") =>
    onView({ ...view, panel: "workspace", file: path || undefined, workspaceTab: next });
  /** Reads the files again. `quiet` is the pane keeping itself current: it says nothing. */
  const refresh = useCallback(
    async (quiet = false) => {
      const attempt = ++refreshId.current;
      if (!quiet) {
        setLoading(true);
        setProblem("");
      }
      try {
        const value = await workspaceFiles.list(thread);
        if (!live.current || attempt !== refreshId.current) return;
        listed.current = value;
        setListing(value);
        setTabs((previous) => {
          const next = { ...previous };
          for (const [name, file] of Object.entries(previous)) {
            const current = value.files.find((item) => item.path === name);
            if (!file.revision || current?.revision === file.revision) continue;
            if (changed(file)) next[name] = { ...file, conflict: true, latest: undefined };
            // Nothing of the reader's is in it, so it is read again and never a
            // conflict. The open one stays on screen until its new words are here.
            else if (!current || name !== shown.current) delete next[name];
          }
          return next;
        });
        const open = drafts.current[shown.current];
        // The file being read is gone, with nothing of the reader's in it: back to the list.
        if (
          open?.revision &&
          !changed(open) &&
          !value.files.some((item) => item.path === open.path)
        ) {
          leave.current("");
          setNote(words.gone(nameOf(open.path)));
        }
        const now = value.files.find((item) => item.path === shown.current)?.revision;
        if (open?.revision && now && now !== open.revision && !changed(open)) {
          const file = await workspaceFiles.read(thread, open.path);
          if (live.current)
            setTabs((previous) => {
              const held = previous[file.path];
              return held && !changed(held)
                ? { ...previous, [file.path]: asDraft(file) }
                : previous;
            });
        }
        // A document that changed or is gone is forgotten, so it is read again:
        // an agent may have written text at its path.
        setDocuments((known) => {
          const next: Record<string, string> = {};
          for (const [name, at] of Object.entries(known)) {
            const now = value.files.find((item) => item.path === name)?.revision;
            if (now && (!at || at === now)) next[name] = now;
          }
          return next;
        });
      } catch (error) {
        if (!quiet) failed(error);
      } finally {
        if (live.current && attempt === refreshId.current) setLoading(false);
      }
    },
    [thread, failed],
  );
  useEffect(() => {
    if (!open) return;
    void refresh();
    api
      .me()
      .then((me) => {
        if (live.current) setCanPublish(me.permissions.includes("artifacts:write"));
      })
      .catch(() => {
        if (live.current) setCanPublish(false);
      });
  }, [open, refresh]);
  // The list keeps itself current, so there is no button for it: often while
  // agents work on the files, now and then otherwise, and on coming back.
  const read = !!listing;
  useEffect(() => {
    if (!open || !read) return;
    const again = () => {
      if (document.visibilityState === "visible") void refresh(true);
    };
    const timer = setInterval(again, writable ? QUIET_MS : AGENTS_WORKING_MS);
    window.addEventListener("focus", again);
    return () => {
      clearInterval(timer);
      window.removeEventListener("focus", again);
    };
  }, [open, read, writable, refresh]);
  useEffect(() => {
    // An explicit retry changes readAttempt without replacing an existing draft.
    void readAttempt;
    // A known document is not asked for as text again: the answer is known.
    if (!open || !path || drafts.current[path] || isDocument) return;
    let current = true;
    setLoadingPath(path);
    setProblem("");
    workspaceFiles
      .read(thread, path)
      .then((file) => {
        if (current)
          setTabs((previous) =>
            previous[path] ? previous : { ...previous, [path]: asDraft(file) },
          );
      })
      .catch((error) => {
        if (!current) return;
        if (notText(error)) {
          const at = listed.current?.files.find((item) => item.path === path)?.revision ?? "";
          // Knowing it ends this read: the effect does not wait on it again.
          setLoadingPath("");
          setDocuments((known) => ({ ...known, [path]: at }));
        } else failed(error);
      })
      .finally(() => {
        if (current) setLoadingPath("");
      });
    return () => {
      current = false;
    };
  }, [open, thread, path, readAttempt, failed, isDocument]);
  const hasDrafts = Object.values(tabs).some(changed);
  useEffect(() => {
    if (!hasDrafts) return;
    const preventLoss = (event: BeforeUnloadEvent) => {
      event.preventDefault();
      event.returnValue = "";
    };
    const beforeNavigate = (event: Event) => {
      if (!window.confirm(words.leaveDrafts)) event.preventDefault();
    };
    window.addEventListener("beforeunload", preventLoss);
    window.addEventListener("humagen:before-navigate", beforeNavigate);
    return () => {
      window.removeEventListener("beforeunload", preventLoss);
      window.removeEventListener("humagen:before-navigate", beforeNavigate);
    };
  }, [hasDrafts]);
  const updateDraft = (name: string, change: (file: Draft) => Draft) =>
    setTabs((previous) =>
      previous[name] ? { ...previous, [name]: change(previous[name]) } : previous,
    );
  const save = async () => {
    if (!draft || !writable || busy || draft.conflict) return;
    const snapshot = draft;
    const name = path;
    setBusy("save");
    setProblem("");
    setNote("");
    try {
      const file = await workspaceFiles.write(thread, {
        path: name,
        content: snapshot.content,
        revision: snapshot.revision,
      });
      // What the person saved goes with their next message.
      recordFileSave(thread, name, snapshot.revision ? snapshot.base : undefined, file.content);
      if (!live.current) return;
      updateDraft(name, (current) => ({
        ...asDraft(file),
        content: current.content === snapshot.content ? file.content : current.content,
      }));
      setNote(words.saved);
      await refresh();
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        // An agent can start after the initial listing. A busy refusal does
        // not imply that the file's revision changed.
        try {
          const current = await workspaceFiles.list(thread);
          if (!live.current) return;
          listed.current = current;
          setListing(current);
          if (!current.writable) {
            setProblem(error.message);
            return;
          }
        } catch {
          // Keep the draft and the conservative conflict recovery below.
        }
        updateDraft(name, (current) => ({ ...current, conflict: true }));
        setProblem(words.conflict);
      } else failed(error);
    } finally {
      if (live.current) setBusy("");
    }
  };
  const latest = async (discard: boolean) => {
    if (!draft || busy) return;
    const name = path;
    setBusy("latest");
    setProblem("");
    try {
      const file = await workspaceFiles.read(thread, name);
      if (!live.current) return;
      if (discard) updateDraft(name, () => asDraft(file));
      else {
        updateDraft(name, (current) => ({ ...current, latest: file, conflict: true }));
        changeMode("changes");
      }
    } catch (error) {
      if (!(error instanceof ApiError && error.status === 404)) failed(error);
      else if (!live.current) return;
      // There is no saved file to go back to: the draft goes, and the file with it.
      else if (discard) forget(name);
      else setProblem(words.latestMissing);
    } finally {
      if (live.current) setBusy("");
    }
  };
  const createDraft = (name: string, content = "") => {
    if (!validWorkspacePath(name)) {
      setProblem(words.invalidPath);
      return;
    }
    if (tabs[name] || listing?.files.some((file) => file.path === name)) {
      setProblem(words.duplicate);
      return;
    }
    setTabs((previous) => ({
      ...previous,
      [name]: { path: name, content, base: "", revision: "" },
    }));
    setCreating(false);
    setNewPath("");
    choose(name);
  };
  const importFile = async (file: File | undefined) => {
    if (!file) return;
    setProblem("");
    try {
      if (file.size > MAX_WORKSPACE_FILE_BYTES) throw new Error(words.tooLarge);
      const content = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
      if (content.includes("\0")) throw new Error(words.tooLarge);
      const parts = file.name.match(/^(.*?)(\.[^.]*)?$/);
      const base = parts?.[1] || "imported";
      const extension = parts?.[2] ?? "";
      let name = file.name;
      for (let i = 2; tabs[name] || listing?.files.some((item) => item.path === name); i++)
        name = `${base}-${i}${extension}`;
      createDraft(name, content);
    } catch {
      setProblem(words.tooLarge);
    }
    if (upload.current) upload.current.value = "";
  };
  const forget = (name: string) => {
    setTabs((previous) => {
      const next = { ...previous };
      delete next[name];
      return next;
    });
    if (path === name) choose("");
  };
  const download = () => {
    if (!draft) return;
    const url = URL.createObjectURL(
      new Blob([draft.content], { type: "text/plain;charset=utf-8" }),
    );
    const link = document.createElement("a");
    link.href = url;
    link.download = nameOf(path) || "file.txt";
    link.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const publish = async () => {
    if (!draft || dirty || busy || draft.conflict || !canPublish || !writable) return;
    setBusy("publish");
    setProblem("");
    try {
      const artifact = await workspaceFiles.publish(thread, path, draft.revision);
      if (!live.current) return;
      setPublished(artifact.id);
      setNote(words.published(artifact.version));
    } catch (error) {
      failed(error);
    } finally {
      if (live.current) setBusy("");
    }
  };
  const remove = async () => {
    if (!draft || busy || !writable) return;
    setBusy("delete");
    setProblem("");
    try {
      await workspaceFiles.remove(thread, path, draft.revision);
      recordFileDelete(thread, path);
      if (!live.current) return;
      forget(path);
      setNote(words.deleted);
      setDeleting(false);
      await refresh();
    } catch (error) {
      failed(error);
    } finally {
      if (live.current) setBusy("");
    }
  };
  const restoreFile = async (file: WorkspaceFileRestore) => {
    const pending = drafts.current[file.path];
    if (pending && changed(pending)) throw new Error(words.restoreDraft);
    if (!writable || busy) throw new Error(words.readOnly);
    setBusy("restore");
    try {
      await workspaceFiles.restore(thread, file);
      if (!live.current) return;
      setTabs((previous) => {
        const open = previous[file.path];
        if (open && changed(open)) return previous;
        const next = { ...previous };
        delete next[file.path];
        return next;
      });
      setDocuments((previous) => {
        const next = { ...previous };
        delete next[file.path];
        return next;
      });
      choose(file.path);
      setReadAttempt((count) => count + 1);
      setNote(words.restoredVersion);
      await refresh();
    } finally {
      if (live.current) setBusy("");
    }
  };
  const paths = [
    ...new Set([...(listing?.files.map((file) => file.path) ?? []), ...Object.keys(tabs)]),
  ]
    .filter((name) => name.toLowerCase().includes(filter.toLowerCase()))
    .sort();
  const labels = Object.fromEntries(
    Object.entries(tabs)
      .filter(([, file]) => changed(file))
      .map(([name]) => [
        name,
        <>
          {nameOf(name)} <span className="text-aui-muted text-aui-xs">{words.dirty}</span>
        </>,
      ]),
  );
  const count = new Set([...(listing?.files.map((f) => f.path) ?? []), ...Object.keys(tabs)]).size;
  const revision = draft?.revision || documents[path] || "";
  const history = {
    label: words.history,
    icon: <HistoryIcon size={16} />,
    onSelect: () => setShowHistory((value) => !value),
  };
  // What can be added is one menu under a plus, and what else there is another
  // under ⋮, both at the end of the line, as in every list.
  const top = (
    <div className="flex min-h-9 min-w-0 items-center gap-1">
      {count >= SEARCH_FROM || filter ? (
        <Input
          aria-label={words.filter}
          placeholder={words.filter}
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          className="mr-1 h-8 min-w-0 flex-1"
        />
      ) : (
        <h3 className="min-w-0 flex-1 truncate font-medium text-aui-fg text-aui-sm">
          {words.files}
        </h3>
      )}
      <MoreMenu
        label={words.add}
        icon={<PlusIcon size={16} aria-hidden />}
        align="end"
        disabled={!writable || !!busy}
        offers={{
          choices: [
            {
              label: words.newFile,
              icon: <FileIcon size={16} />,
              onSelect: () => setCreating(true),
            },
            {
              label: words.import,
              icon: <UploadIcon size={16} />,
              onSelect: () => upload.current?.click(),
            },
          ],
        }}
      />
      <MoreMenu
        label={words.more}
        align="end"
        offers={{
          choices: [
            ...(listing?.file_history ? [history] : []),
            {
              label: defaultCopy.savedFiles.browse,
              icon: <FolderIcon size={16} />,
              href: href({ page: "files" }),
            },
          ],
        }}
      />
      <input
        ref={upload}
        type="file"
        className="sr-only"
        aria-label={words.import}
        tabIndex={-1}
        accept="text/*,.diff,.patch,.ts,.tsx,.js,.jsx,.json,.yaml,.yml,.go,.py,.rs,.css,.html,.md,.toml,.sql,.sh"
        onChange={(event) => void importFile(event.currentTarget.files?.[0])}
      />
    </div>
  );
  const list = (
    <section
      aria-label={words.files}
      className={`flex min-w-0 flex-col gap-2 ${path ? "@max-2xl/files:hidden" : ""}`}
    >
      {top}
      {creating && (
        <form
          className="flex min-w-0 items-center gap-1.5"
          onSubmit={(event) => {
            event.preventDefault();
            createDraft(newPath.trim());
          }}
        >
          <Input
            id={pathId}
            aria-label={words.path}
            value={newPath}
            onChange={(event) => setNewPath(event.target.value)}
            onKeyDown={(event) => {
              if (event.key !== "Escape") return;
              event.stopPropagation();
              setCreating(false);
            }}
            placeholder={words.pathHint}
            className="h-8 min-w-0 flex-1"
            autoFocus
          />
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className={smallButton}
            onClick={() => setCreating(false)}
          >
            {words.cancel}
          </Button>
          <Button
            type="submit"
            size="sm"
            className={smallButton}
            disabled={!writable || !newPath.trim()}
          >
            {words.create}
          </Button>
        </form>
      )}
      {loading && !listing && <SkeletonRows count={3} />}
      {listing && paths.length === 0 && (
        <Empty inline title={filter ? words.noMatches : words.empty} />
      )}
      {paths.length > 0 && (
        <div className="-mx-2">
          <FileTree paths={paths} selected={path} labels={labels} onSelect={choose} />
        </div>
      )}
      {listing && (
        <p className="text-aui-muted text-aui-xs">{words.retention(listing.retention_days ?? 7)}</p>
      )}
    </section>
  );
  // Reading or editing it, on the file's own line, which stays as it is from the first key
  // typed: Changes is in the menu. Opened, or where a patch or a conflict is all about
  // them, the three choices take a line of their own, so the name is never squeezed out.
  const comparable = draft && (draft.conflict || isPatch(path) || mode === "changes");
  // The saved file is gone, so there is nothing to compare the draft with.
  const gone = !!draft?.revision && !!listing && !listing.files.some((f) => f.path === path);
  const modes = draft && (
    <Segmented
      label={words.modes}
      value={mode}
      options={[
        { id: "preview", label: words.preview },
        { id: "edit", label: words.edit },
        ...(comparable ? [{ id: "changes" as const, label: words.changes }] : []),
      ]}
      onChange={changeMode}
    />
  );
  const opened = path && (
    <section aria-label={nameOf(path)} className="flex min-w-0 flex-col gap-2">
      {/* One line for the file: the way back, its name, Save when there is something to save, and the rest. */}
      <div className="flex min-h-9 min-w-0 items-center gap-1">
        <button
          type="button"
          aria-label={words.back}
          title={words.back}
          onClick={() => choose("")}
          className="-ml-2 inline-flex size-8 pointer-coarse:ml-0 pointer-coarse:w-5 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent @2xl/files:hidden"
        >
          <ChevronLeftIcon size={18} aria-hidden />
        </button>
        <h3 title={path} className="min-w-0 flex-1 truncate font-medium text-aui-fg text-aui-sm">
          {nameOf(path)}
        </h3>
        {draft && (dirty || busy === "save") && (
          <Button
            size="sm"
            className={smallButton}
            title={words.saveKeys}
            disabled={!writable || !!busy || draft.conflict}
            onClick={() => void save()}
          >
            {busy === "save" ? words.saving : words.save}
          </Button>
        )}
        {!comparable && modes}
        {isDocument && (
          <a
            href={workspaceFileUrl(thread, path)}
            download={nameOf(path)}
            aria-label={words.downloadFile}
            title={words.downloadFile}
            className="inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
          >
            <DownloadIcon size={16} aria-hidden />
          </a>
        )}
        <MoreMenu
          label={words.more}
          align="end"
          offers={{
            choices: [
              ...(dirty && !comparable
                ? [
                    {
                      label: words.changes,
                      icon: <DiffIcon size={16} />,
                      onSelect: () => changeMode("changes"),
                    },
                  ]
                : []),
              ...(draft && onRequest
                ? [
                    {
                      label: words.ask,
                      icon: <MessageIcon size={16} />,
                      disabled: !draft.revision || dirty || draft.conflict,
                      onSelect: () => onRequest(words.request(path)),
                    },
                  ]
                : []),
              ...(draft
                ? [{ label: words.download, icon: <DownloadIcon size={16} />, onSelect: download }]
                : []),
              ...(listing?.writable && revision
                ? [
                    {
                      label: defaultCopy.savedFiles.save,
                      icon: <FolderIcon size={16} />,
                      disabled: dirty || !!busy || draft?.conflict,
                      onSelect: () => setKeeping(true),
                    },
                  ]
                : []),
              ...(draft && canPublish
                ? [
                    {
                      label: words.publish,
                      icon: <SaveIcon size={16} />,
                      disabled: !writable || dirty || !!busy || draft.conflict,
                      onSelect: () => void publish(),
                    },
                  ]
                : []),
              ...(listing?.file_history ? [history] : []),
              ...(draft && dirty
                ? [
                    {
                      label: words.discard,
                      icon: <XIcon size={16} />,
                      destructive: true,
                      disabled: !!busy,
                      onSelect: () => (draft.revision ? void latest(true) : forget(path)),
                    },
                  ]
                : []),
              ...(draft?.revision && writable
                ? [
                    {
                      label: words.delete,
                      icon: <TrashIcon size={16} />,
                      destructive: true,
                      disabled: !!busy,
                      onSelect: () => setDeleting(true),
                    },
                  ]
                : []),
            ],
          }}
        />
      </div>
      {deleting && draft && (
        <Asked
          words={words.deleteConfirm(nameOf(path))}
          no={words.cancel}
          yes={words.delete}
          busy={!!busy}
          onNo={() => setDeleting(false)}
          onYes={() => void remove()}
        />
      )}
      {keeping && revision && (
        <div className="flex flex-wrap items-center gap-2">
          <SaveToMyFiles
            key={`${path}:${revision}`}
            name={isDocument ? nameOf(path) : path}
            source={{ kind: "working-file", thread, file: path, revision }}
            onClose={() => setKeeping(false)}
          />
        </div>
      )}
      {comparable && modes}
      {draft?.conflict && (
        <div className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1 text-aui-xs">
          <p className="min-w-0 flex-1 basis-48">{gone ? words.latestMissing : words.conflict}</p>
          {draft.latest && (
            <Button
              variant="outline"
              size="sm"
              className={smallButton}
              disabled={!!busy}
              onClick={() => {
                updateDraft(path, (current) =>
                  current.latest
                    ? {
                        ...current,
                        base: current.latest.content,
                        revision: current.latest.revision,
                        latest: undefined,
                        conflict: false,
                      }
                    : current,
                );
                setNote(words.baseUpdated);
                setProblem("");
              }}
            >
              {words.useLatestBase}
            </Button>
          )}
          {!gone && (
            <Button
              variant="outline"
              size="sm"
              className={smallButton}
              disabled={!!busy}
              onClick={() => void latest(false)}
            >
              {words.compareLatest}
            </Button>
          )}
        </div>
      )}
      {loadingPath && loadingPath === path && !draft ? (
        <SkeletonRows count={3} />
      ) : isDocument ? (
        // A changed document is forgotten and read again, which draws it anew.
        <Document key={path} thread={thread} path={path} />
      ) : (
        draft &&
        (mode === "edit" ? (
          <CodeEditor
            path={path}
            value={draft.content}
            readOnly={!writable || !!busy}
            saving={busy === "save"}
            onChange={(content) => updateDraft(path, (current) => ({ ...current, content }))}
            onSave={() => void save()}
            saveButton={false}
            onAskSelection={
              onRequest
                ? ({ text, startLine, endLine }) =>
                    onRequest(words.selectionRequest(path, startLine, endLine, text))
                : undefined
            }
          />
        ) : mode === "preview" ? (
          <Preview path={path} content={draft.content} />
        ) : (
          <div className="min-w-0">
            <ChangeReview
              key={path}
              {...(isPatch(path)
                ? { patch: draft.content }
                : {
                    before: draft.latest?.content ?? draft.base,
                    after: draft.content,
                    path,
                  })}
              onComment={
                onRequest
                  ? (comment) =>
                      onRequest(
                        workspaceReviewPrompt(
                          { ...draft, base: draft.latest?.content ?? draft.base },
                          comment,
                        ),
                      )
                  : undefined
              }
            />
            {onRequest && <p className="mt-2 text-aui-muted text-aui-xs">{words.reviewHint}</p>}
          </div>
        ))
      )}
    </section>
  );
  const body = (
    <div className="@container/files min-w-0" data-slot="workspace-files">
      <div className="flex min-w-0 flex-col gap-2">
        {listing && !writable && (
          <output className="text-aui-muted text-aui-xs">{listing.reason || words.readOnly}</output>
        )}
        {problem && (
          <div role="alert" className="flex items-center justify-between gap-3 text-aui-xs">
            <span className="min-w-0 text-aui-bad">{problem}</span>
            <Button
              variant="outline"
              size="sm"
              className={smallButton}
              onClick={() => {
                void refresh();
                setReadAttempt((value) => value + 1);
              }}
            >
              {words.retry}
            </Button>
          </div>
        )}
        {note && (
          <output className="flex items-center justify-between gap-3 text-aui-muted text-aui-xs">
            {note}
            {published && onPublished && (
              <Button
                variant="outline"
                size="sm"
                className={smallButton}
                onClick={() => onPublished(published)}
              >
                {words.openPublished}
              </Button>
            )}
          </output>
        )}
        {listing?.file_history && showHistory && (
          <WorkspaceFileHistory
            thread={thread}
            initialPath={path}
            canRestore={(name) => writable && !busy && (!tabs[name] || !changed(tabs[name]))}
            onRestore={restoreFile}
          />
        )}
        {/* The files, or the one that is open. With room for both, the list stays beside it. */}
        <div
          data-slot="file-browser"
          className={`grid min-w-0 gap-x-5 ${path ? "@2xl/files:grid-cols-[13rem_minmax(0,1fr)]" : ""}`}
        >
          {list}
          {opened}
        </div>
      </div>
    </div>
  );
  // The Workspace panel frames the body in its own inspector, with its sections.
  if (frame) return frame(body);
  return (
    <Inspector open={open} title={words.title} onClose={onClose} wide>
      {body}
    </Inspector>
  );
}
