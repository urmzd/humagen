import { defaultCopy } from "@humagen/components/copy";
import { CopyButton, FileIcon, MessageSquareIcon, OpenMark, XIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import {
  type RefObject,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import {
  compareText,
  type PatchFile,
  parseUnifiedDiff,
  type ReviewFile,
  type ReviewPin,
  reviewFiles,
} from "./code-diff";
import { type DiffPlace, DiffTable } from "./DiffTable";
import { useMedia } from "./useMedia";

export interface ReviewComment {
  path: string;
  line: number;
  side: "old" | "new";
  text: string;
}
export interface ChangeReviewProps {
  patch?: string;
  /** Files listed one by one, as a pull request's are, in place of one patch. */
  files?: readonly PatchFile[];
  before?: string;
  after?: string;
  path?: string;
  onComment?: (comment: ReviewComment) => void;
  /**
   * Side by side or one column. "auto", the default, is side by side where
   * the review itself is wide enough, and one column in a pane or on a phone.
   */
  layout?: "auto" | "split" | "unified";
  /** Notes pinned to new-side lines, such as review findings that cite a line. */
  pins?: ReviewPin[];
  /** The place to open and bring into view. A new object asks again. */
  focus?: { path: string; line: number };
}

const words = defaultCopy.editor;
const none: ReviewPin[] = [];
/** Files are open while the lines above and in them stay under this; the rest wait to be opened. */
const OPEN_LINES = 1200;

/** The narrowest review drawn side by side, in pixels: about 45 characters a side. */
const SPLIT_WIDTH = 760;

/** Whether an element has room for two sides, kept as its pane is resized. */
function useRoom(ref: RefObject<HTMLElement | null>, asked: boolean): boolean {
  const screen = useMedia("(min-width: 1024px)");
  const [room, setRoom] = useState(true);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!asked || !el || typeof ResizeObserver === "undefined") return;
    const measure = () => {
      // Not laid out, as in a pane that is hidden: what was known still stands.
      if (el.clientWidth) setRoom(el.clientWidth >= SPLIT_WIDTH);
    };
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, [ref, asked]);
  return asked && screen && room;
}

/** Lines added and removed, as a sign and a number, and in words for a screen reader. */
export function DiffCounts({ additions, deletions }: { additions: number; deletions: number }) {
  return (
    <span className="inline-flex shrink-0 gap-1.5 font-aui-mono text-aui-xs tabular-nums">
      <span className="text-aui-ok">
        <span aria-hidden>+{additions}</span>
        <span className="sr-only">{words.additions(additions)}</span>
      </span>
      <span className="text-aui-bad">
        <span aria-hidden>−{deletions}</span>
        <span className="sr-only">{words.deletions(deletions)}</span>
      </span>
    </span>
  );
}

/** A path read name first: the file in the ink, its folder after it and muted. */
export function DiffPath({ path }: { path: string }) {
  const cut = path.lastIndexOf("/");
  return (
    <span title={path} className="flex min-w-0 items-baseline gap-2">
      <span className="min-w-0 shrink-0 truncate font-medium text-aui-fg text-aui-sm">
        {path.slice(cut + 1)}
      </span>
      {cut > 0 && (
        // The folder is cut from its start, so its nearest parts stay in view.
        <span className="min-w-0 truncate text-left text-aui-muted text-aui-xs [direction:rtl]">
          <bdi>{path.slice(0, cut)}</bdi>
        </span>
      )}
    </span>
  );
}

/** The files open at first: all of a small change, and the first of a large one. */
function openAtFirst(files: readonly ReviewFile[]): Set<string> {
  let lines = 0;
  return new Set(
    files
      .filter((file, index) => {
        lines += file.lines.length;
        return index === 0 || lines <= OPEN_LINES;
      })
      .map((file) => file.path),
  );
}

/** File and line review emits a draft comment; sending belongs to the host. */
export function ChangeReview({
  patch,
  files: listed,
  before = "",
  after = "",
  path = "file",
  onComment,
  layout = "auto",
  pins = none,
  focus,
}: ChangeReviewProps) {
  const root = useRef<HTMLElement>(null);
  const split = useRoom(root, layout === "auto") || layout === "split";
  const diff = useMemo(
    () =>
      listed
        ? reviewFiles(listed)
        : patch === undefined
          ? compareText(before, after, path)
          : parseUnifiedDiff(patch),
    [listed, patch, before, after, path],
  );
  const [open, setOpen] = useState(() => openAtFirst(diff.files));
  const [target, setTarget] = useState<(DiffPlace & { path: string }) | null>(null);
  const [notice, setNotice] = useState("");
  const compared = useRef(diff);
  useEffect(() => {
    if (compared.current === diff) return;
    // Comments belong to the precise version of the comparison they came from.
    compared.current = diff;
    setTarget(null);
    setNotice("");
    setOpen(openAtFirst(diff.files));
  }, [diff]);
  useEffect(() => {
    if (!focus) return;
    setOpen((was) => new Set(was).add(focus.path));
    // Once the file is open its line is drawn, then it can be brought into view.
    const later = setTimeout(() => {
      const file = [...(root.current?.querySelectorAll("[data-review-file]") ?? [])].find(
        (el) => el.getAttribute("data-review-file") === focus.path,
      );
      const line = file?.querySelector(`[data-review-line="${focus.line}"]`);
      (line ?? file)?.scrollIntoView?.({ block: "center" });
    }, 0);
    return () => clearTimeout(later);
  }, [focus]);
  const pinsOf = useMemo(() => {
    const by = new Map<string, ReviewPin[]>();
    for (const pin of pins) by.set(pin.path, [...(by.get(pin.path) ?? []), pin]);
    return by;
  }, [pins]);
  const several = diff.files.length > 1;
  const draw = (file: ReviewFile, index: number) => {
    const shown = !several || open.has(file.path);
    const renamed = file.oldPath !== file.path && file.oldPath !== "/dev/null";
    return (
      <section
        // A patch may name one path twice.
        key={`${index}:${file.path}`}
        aria-label={words.diffFor(file.path)}
        data-review-file={file.path}
        className="min-w-0 border-aui-border border-b last:border-b-0"
      >
        {/* The name stays in view while its lines are read. */}
        <header className="sticky top-0 z-[1] flex min-h-10 min-w-0 items-center gap-2 border-aui-border border-b bg-aui-surface px-3">
          {several ? (
            <button
              type="button"
              aria-expanded={shown}
              onClick={() =>
                setOpen((was) => {
                  const next = new Set(was);
                  if (!next.delete(file.path)) next.add(file.path);
                  return next;
                })
              }
              // Pressing anywhere on the line opens it.
              className="static flex min-h-9 min-w-0 flex-1 items-center gap-2 text-left after:absolute after:inset-0 focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11"
            >
              <FileIcon size={14} className="shrink-0 text-aui-muted" />
              <DiffPath path={file.path} />
            </button>
          ) : (
            <span className="flex min-w-0 flex-1 items-center gap-2">
              <FileIcon size={14} className="shrink-0 text-aui-muted" />
              <DiffPath path={file.path} />
            </span>
          )}
          <span className="relative z-[1] inline-flex shrink-0">
            <CopyButton text={file.path} label={words.copyPath(file.path)} />
          </span>
          {!file.binary && <DiffCounts additions={file.additions} deletions={file.deletions} />}
          {several && <OpenMark open={shown} />}
        </header>
        {shown && renamed && (
          <p className="break-all border-aui-border border-b px-3 py-1.5 text-aui-muted text-aui-xs">
            {words.renamedFrom(file.oldPath)}
          </p>
        )}
        {!shown ? null : file.binary ? (
          <p className="p-4 text-aui-muted text-aui-sm">{words.binary}</p>
        ) : (
          <DiffTable
            file={file}
            label={words.diffFor(file.path)}
            split={split}
            pins={pinsOf.get(file.path)}
            reveal={focus?.path === file.path ? focus.line : undefined}
            onPlace={
              onComment
                ? (place) => {
                    setTarget({ ...place, path: file.path });
                    setNotice("");
                  }
                : undefined
            }
            place={target?.path === file.path ? target : undefined}
            under={
              target &&
              onComment && (
                <CommentForm
                  key={`${target.side}:${target.line}`}
                  label={words.comment(target.path, target.side, target.line)}
                  onCancel={() => setTarget(null)}
                  onAdd={(text) => {
                    onComment({ ...target, text });
                    setTarget(null);
                    setNotice(words.commentPrepared);
                  }}
                />
              )
            }
          />
        )}
      </section>
    );
  };
  return (
    <section
      ref={root}
      data-slot="change-review"
      data-rows=""
      aria-label={words.review}
      // Clipped, not hidden: a hidden overflow would hold the file names from staying in view.
      className="flex min-w-0 flex-col overflow-clip rounded-aui border border-aui-border bg-aui-bg text-aui-fg"
    >
      {several && (
        // Its counts stand over the files' own, short of their eyes.
        <header className="flex min-h-10 items-center justify-between gap-3 border-aui-border border-b pr-8.5 pl-3 text-aui-sm">
          <span>{words.fileCount(diff.files.length)}</span>
          <DiffCounts
            additions={diff.files.reduce((sum, file) => sum + file.additions, 0)}
            deletions={diff.files.reduce((sum, file) => sum + file.deletions, 0)}
          />
        </header>
      )}
      {diff.error ? (
        <p role="alert" className="p-4 text-aui-sm">
          {diff.error}
        </p>
      ) : diff.files.length ? (
        diff.files.map(draw)
      ) : (
        <p className="p-4 text-aui-muted text-aui-sm">
          {patch === undefined ? words.noChanges : words.openDiff}
        </p>
      )}
      {diff.truncated && (
        <output className="border-aui-border border-t px-3 py-2 text-aui-muted text-aui-xs">
          {words.reviewTruncated}
        </output>
      )}
      <output className={notice ? "px-3 py-2 text-aui-muted text-aui-xs" : "sr-only"}>
        {notice}
      </output>
    </section>
  );
}

/** A comment on a line, written under the line it is about. */
function CommentForm({
  label,
  onAdd,
  onCancel,
}: {
  label: string;
  onAdd: (text: string) => void;
  onCancel: () => void;
}) {
  const id = useId();
  const field = useRef<HTMLTextAreaElement>(null);
  const [text, setText] = useState("");
  useEffect(() => field.current?.focus(), []);
  return (
    <form
      className="flex flex-col gap-2 border-aui-border border-y bg-aui-surface p-3"
      onSubmit={(event) => {
        event.preventDefault();
        if (text.trim()) onAdd(text.trim());
      }}
    >
      <div className="flex items-center justify-between gap-2">
        <label htmlFor={id} className="min-w-0 break-all text-aui-xs">
          {label}
        </label>
        <Button variant="ghost" size="icon-sm" aria-label={words.cancelComment} onClick={onCancel}>
          <XIcon />
        </Button>
      </div>
      <textarea
        ref={field}
        id={id}
        value={text}
        onChange={(event) => setText(event.target.value)}
        maxLength={8000}
        rows={3}
        className="min-w-0 rounded-aui-sm border border-aui-border bg-aui-bg p-2 text-base outline-aui-accent sm:text-aui-xs"
      />
      <p className="text-aui-2xs text-aui-muted">{words.commentHint}</p>
      <Button
        type="submit"
        variant="outline"
        size="sm"
        className="self-start"
        disabled={!text.trim()}
      >
        <MessageSquareIcon />
        {words.addToDraft}
      </Button>
    </form>
  );
}
