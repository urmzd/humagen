import { defaultCopy } from "@humagen/components";
import { CompactIcon } from "@humagen/renderweb";
import { useId, useState } from "react";
import type { Run } from "./adapter.ts";
import { ApiError, api, type SessionCompaction } from "./api.ts";
import { button, Checkpoint } from "./ui.tsx";
import { compact } from "./usage.ts";

const words = defaultCopy.sessionCompact;

/**
 * Compact, and beside it what pressing it does or where the request stands:
 * a session at work is compacted at its agent's next step, any other before
 * its next answer. The button stays where it is once pressed, so it keeps
 * focus. Nothing is drawn for a reader who cannot ask, nor while there is
 * nothing to compact.
 */
export function SessionCompact({
  thread,
  compaction,
  onAsked,
  size = "sm",
}: {
  thread: string;
  compaction: SessionCompaction | undefined;
  onAsked: (next: SessionCompaction) => void;
  size?: "sm" | "xs";
}) {
  const [asking, setAsking] = useState(false);
  const [problem, setProblem] = useState("");
  // Pressed here, it stays and says where the request stands, so focus has a place to be.
  const [pressed, setPressed] = useState(false);
  const line = useId();
  if (!compaction || (compaction.status === "short" && !pressed)) return null;
  const ready = compaction.status === "ready" && !asking;
  const ask = async () => {
    if (!ready) return;
    setAsking(true);
    setPressed(true);
    setProblem("");
    try {
      onAsked(await api.compactSession(thread));
    } catch (e) {
      // Nothing left to compact since this was read, such as by someone else.
      if (e instanceof ApiError && e.status === 409) onAsked({ status: "short" });
      else setProblem(words.failed);
    } finally {
      setAsking(false);
    }
  };
  return (
    <div data-compaction={compaction.status} className="flex min-w-0 flex-col gap-1">
      <div
        className={`flex min-w-0 items-center justify-between gap-3 ${size === "xs" ? "text-aui-xs" : "text-aui-sm"}`}
      >
        <span
          id={line}
          role="status"
          className="min-w-0 text-aui-muted"
          title={compaction.by ? words.askedBy(compaction.by) : undefined}
        >
          {asking ? words.asking : words[compaction.status]}
        </span>
        <button
          type="button"
          aria-disabled={!ready}
          aria-describedby={line}
          onClick={ask}
          className={`${button} h-7 shrink-0 px-2 text-aui-xs aria-disabled:cursor-default aria-disabled:opacity-50 pointer-coarse:min-h-11`}
        >
          {words.button}
        </button>
      </div>
      {problem && (
        <p role="alert" className="text-aui-bad text-aui-xs">
          {problem}
        </p>
      )}
    </div>
  );
}

/** The one line that marks where a session was compacted, above the answer it was compacted for. */
export function CompactionMark({ run }: { run: Pick<Run, "compactions"> }) {
  const all = run.compactions ?? [];
  if (all.length === 0) return null;
  const freed = all.reduce(
    (sum, c) => sum + Math.max(0, (c.tokens_before ?? 0) - (c.tokens_after ?? 0)),
    0,
  );
  // A name only when that person asked for every one of them.
  const first = all[0]?.by;
  const by = all.every((c) => c.by === first) ? first : undefined;
  return (
    <Checkpoint icon={<CompactIcon size={12} aria-hidden />} title={words.markHint}>
      <span data-compacted={all.length}>
        {words.mark({ by, times: all.length, freed: freed ? compact(freed) : undefined })}
      </span>
    </Checkpoint>
  );
}
