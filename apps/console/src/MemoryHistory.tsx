import { defaultCopy } from "@humagen/components";
import { Expand, ExpandButton } from "@humagen/web";
import { useEffect, useId, useState } from "react";
import type { MemoryTreeRef, Note } from "./api.ts";
import { ago } from "./format.ts";
import { eventsOf, historyOf, type MemoryEvent } from "./memoryEvents.ts";

const words = defaultCopy.memoryWindow;

/** What a change takes away, in red, and what it puts in its place, in green. */
export function MemoryChange({ before, after }: { before?: string; after?: string }) {
  const line = "flex gap-2 px-2.5 py-1.5 text-aui-fg text-aui-sm";
  const text = "min-w-0 whitespace-pre-wrap no-underline [overflow-wrap:anywhere]";
  return (
    <div className="overflow-hidden rounded-aui" data-testid="memory-change">
      {before !== undefined && (
        <p className={`${line} bg-aui-bad/10`}>
          <span aria-hidden className="text-aui-bad">
            −
          </span>
          <span className="sr-only">{words.was}: </span>
          <del className={text}>{before}</del>
        </p>
      )}
      {after !== undefined && (
        <p className={`${line} bg-aui-ok/10`}>
          <span aria-hidden className="text-aui-ok">
            +
          </span>
          {before !== undefined && <span className="sr-only">{words.now}: </span>}
          <ins className={text}>{after}</ins>
        </p>
      )}
    </div>
  );
}

/**
 * What happened to a kept memory, newest first, opened from one line. With
 * the tree its place keeps, each change says the words it took away and put
 * in; without one, as for a session's own, only what the memory says of itself.
 */
export function MemoryHistory({ note, tree }: { note: Note; tree?: MemoryTreeRef }) {
  const id = useId();
  const [open, setOpen] = useState(false);
  const [read, setRead] = useState<MemoryEvent[]>();
  const said = eventsOf(note);
  // biome-ignore lint/correctness/useExhaustiveDependencies: versions are read once it is opened, and it is keyed by what the memory holds.
  useEffect(() => {
    if (!open || !tree) return;
    let on = true;
    // What the memory says of itself stands where its versions cannot be read.
    historyOf(tree, note).then(
      (events) => on && setRead(events),
      () => {},
    );
    return () => {
      on = false;
    };
  }, [open]);
  // One event is what the facts over the words say already.
  if (note.status !== "approved" || said.length < 2) return null;
  return (
    <div className="flex min-h-0 flex-col">
      <div className="flex min-h-7 shrink-0 items-center text-aui-muted text-aui-xs">
        <span aria-hidden>{words.history}</span>
        <ExpandButton
          after
          open={open}
          controls={id}
          label={words.history}
          onClick={() => setOpen(!open)}
        />
      </div>
      <Expand open={open} id={id}>
        <ol className="flex flex-col gap-3 pt-2" data-testid="memory-history">
          {(read ?? said).map((event, i) => (
            // biome-ignore lint/suspicious/noArrayIndexKey: what happened keeps its order
            <li key={i} className="flex flex-col gap-1.5">
              <span className="flex min-w-0 flex-wrap gap-x-1 text-aui-muted text-aui-xs">
                <span>{words.event[event.what]}</span>
                {event.by && <span>{words.by(event.by)}</span>}
                <time dateTime={event.at}>{ago(event.at)}</time>
              </span>
              {event.after !== undefined && (
                <MemoryChange before={event.before} after={event.after} />
              )}
            </li>
          ))}
        </ol>
      </Expand>
    </div>
  );
}
