import { CheckIcon, XIcon } from "@humagen/renderweb";
import { type ReactNode, useRef, useState } from "react";
import { ApiError, api, type Note } from "./api.ts";
import { ago, daysAgo } from "./format.ts";
import { boxedRows, Problem, SearchField, Section, Segmented } from "./ui.tsx";

type Kind = NonNullable<Note["kind"]>;

/** The kinds a note may be, in the order the document lists them, each with its heading. */
const KINDS: { kind: Kind | "other"; heading: string; add: string }[] = [
  { kind: "decision", heading: "Decisions", add: "Add a decision" },
  { kind: "fact", heading: "Facts", add: "Add a fact" },
  { kind: "preference", heading: "Preferences", add: "Add a preference" },
  { kind: "person", heading: "People", add: "Add a person" },
  { kind: "risk", heading: "Risks", add: "Add a risk" },
  { kind: "other", heading: "Notes", add: "Add a note" },
];

const kindOf = (n: Note): Kind | "other" => n.kind ?? "other";

/**
 * An agent's memory as one document a person reads and edits in place:
 * what it keeps, under a heading for each kind (Decisions, Facts, People...),
 * each note a line that saves when it is changed and left, and a line at the
 * end of each heading to add another. The Journal shows the same notes by
 * the day they were written. Proposals wait on top, each kept or discarded on
 * its own line. Search narrows both, since a memory grows.
 */
export function AgentMemory({
  name,
  notes,
  canWrite,
  onChanged,
}: {
  name: string;
  notes: Note[];
  canWrite: boolean;
  /** Read the notes again after a change. */
  onChanged: () => void;
}) {
  const [view, setView] = useState<"notes" | "journal">("notes");
  const [query, setQuery] = useState("");
  const [problem, setProblem] = useState("");
  const q = query.trim().toLowerCase();
  const matches = (n: Note) =>
    !q || [n.text, n.by_name ?? "", n.source_name ?? ""].join(" ").toLowerCase().includes(q);
  const kept = notes.filter((n) => n.status === "approved");
  const proposed = notes.filter((n) => n.status === "pending" && matches(n));
  const shown = kept.filter(matches);

  const failed = (what: string) => (e: unknown) =>
    setProblem(e instanceof ApiError ? e.message : what);
  /** Whether the server kept it: a refused edit or add says why, and is not shown as kept. */
  const settled = (done: Promise<unknown>, what: string) =>
    done.then(
      () => {
        onChanged();
        return true;
      },
      (e: unknown) => {
        failed(what)(e);
        // A conflict may mean another person changed the note.
        if (e instanceof ApiError && e.status === 409) onChanged();
        return false;
      },
    );
  const save = (n: Note, text: string) => {
    setProblem("");
    return settled(
      api.editMemory(name, n.id, { text, kind: n.kind }),
      "The note could not be saved.",
    );
  };
  const add = (kind: Kind | "other", text: string) => {
    setProblem("");
    return settled(
      api.addMemory(name, text, kind === "other" ? {} : { kind }),
      "The note could not be saved.",
    );
  };
  const remove = (n: Note) => {
    setProblem("");
    api.removeMemory(name, n.id).then(onChanged).catch(failed("The note could not be removed."));
  };
  const keep = (n: Note) => {
    setProblem("");
    api.approveMemory(name, [n.id]).then(onChanged).catch(failed("The note could not be kept."));
  };

  return (
    <div className="flex flex-col gap-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <SearchField
          label="Search memory"
          placeholder={kept.length ? `Search ${kept.length} notes` : "Search notes"}
          className="w-72 min-w-0 max-w-full"
          value={query}
          onChange={setQuery}
        />
        <Segmented
          label="Show"
          value={view}
          options={[
            { id: "notes", label: "Notes" },
            { id: "journal", label: "Journal" },
          ]}
          onChange={setView}
        />
      </div>
      <Problem message={problem} />

      {proposed.length > 0 && (
        <Section
          title="Proposed"
          count={proposed.length}
          hint="Written after recent conversations. Not used until someone keeps it."
        >
          <ul className={boxedRows}>
            {proposed.map((n) => (
              <li key={n.id} className="flex items-start gap-2 px-3 py-2">
                <Bullet />
                <span className="min-w-0 flex-1 text-aui-sm text-aui-fg">
                  {n.text}
                  <Meta note={n} />
                </span>
                {canWrite && (
                  <span className="flex shrink-0 gap-1">
                    <IconButton label={`Keep: ${n.text}`} onClick={() => keep(n)}>
                      <CheckIcon size={14} />
                    </IconButton>
                    <IconButton label={`Discard: ${n.text}`} onClick={() => remove(n)}>
                      <XIcon size={14} />
                    </IconButton>
                  </span>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}

      {view === "notes" ? (
        <div className="flex flex-col gap-6">
          {KINDS.map(({ kind, heading, add: addLabel }) => {
            const rows = shown.filter((n) => kindOf(n) === kind);
            // A heading with nothing under it shows only where a note can be added,
            // and never while searching.
            if (rows.length === 0 && (q || !canWrite)) return null;
            return (
              <section key={kind} aria-label={heading} className="flex flex-col gap-1">
                <h3 className="text-aui-sm font-medium text-aui-fg">{heading}</h3>
                <ul className="flex flex-col">
                  {rows.map((n) => (
                    <NoteLine
                      key={`${n.id}:${n.text}`}
                      note={n}
                      editable={canWrite}
                      onSave={(text) => save(n, text)}
                      onRemove={() => remove(n)}
                    />
                  ))}
                  {canWrite && !q && <AddLine label={addLabel} onAdd={(t) => add(kind, t)} />}
                </ul>
              </section>
            );
          })}
          {q && shown.length === 0 && proposed.length === 0 && (
            <p className="text-aui-sm text-aui-muted">No note matches “{query.trim()}”.</p>
          )}
        </div>
      ) : (
        <Journal
          notes={shown}
          query={query.trim()}
          editable={canWrite}
          onSave={save}
          onRemove={remove}
        />
      )}
    </div>
  );
}

/** Today, Yesterday, or the date, for the heading a journal entry sits under. */
function dayOf(iso: string, now: Date): string {
  const days = daysAgo(iso, now.getTime());
  if (days <= 0) return "Today";
  if (days === 1) return "Yesterday";
  return new Date(iso).toLocaleDateString(undefined, {
    month: "long",
    day: "numeric",
    ...(new Date(iso).getFullYear() === now.getFullYear() ? {} : { year: "numeric" }),
  });
}

/** The same notes by the day they were written or last changed, newest first, each with its kind. */
function Journal({
  notes,
  query,
  editable,
  onSave,
  onRemove,
}: {
  notes: Note[];
  query: string;
  editable: boolean;
  onSave: (n: Note, text: string) => Promise<boolean>;
  onRemove: (n: Note) => void;
}) {
  const now = new Date();
  // Sorted by the time it is filed under, so each day is one group.
  const when = (n: Note) => n.edited_at ?? n.at;
  const sorted = [...notes].sort((a, b) => Date.parse(when(b)) - Date.parse(when(a)));
  const days: { day: string; rows: Note[] }[] = [];
  for (const n of sorted) {
    const day = dayOf(when(n), now);
    const last = days[days.length - 1];
    if (last?.day === day) last.rows.push(n);
    else days.push({ day, rows: [n] });
  }
  if (days.length === 0)
    return (
      <p className="text-aui-sm text-aui-muted">
        {query ? `No note matches “${query}”.` : "Nothing written yet."}
      </p>
    );
  return (
    <div className="flex flex-col gap-6">
      {days.map(({ day, rows }) => (
        <section key={day} aria-label={day} className="flex flex-col gap-1">
          <h3 className="text-aui-sm font-medium text-aui-fg">{day}</h3>
          <ul className="flex flex-col">
            {rows.map((n) => (
              <NoteLine
                key={`${n.id}:${n.text}`}
                note={n}
                editable={editable}
                tag={KINDS.find((k) => k.kind === kindOf(n))?.heading}
                onSave={(text) => onSave(n, text)}
                onRemove={() => onRemove(n)}
              />
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}

/** One note as a bullet whose text is edited where it stands, saved when it is left changed. */
function NoteLine({
  note,
  editable,
  tag,
  onSave,
  onRemove,
}: {
  note: Note;
  editable: boolean;
  /** Its kind, where the list does not already say it. */
  tag?: string;
  /** Save the new text; false when the server refused it. */
  onSave: (text: string) => Promise<boolean>;
  onRemove: () => void;
}) {
  const [text, setText] = useState(note.text);
  // Escape puts the text back, and the blur that follows saves nothing.
  const cancelled = useRef(false);
  const commit = () => {
    if (cancelled.current) {
      cancelled.current = false;
      return;
    }
    const next = text.trim();
    if (!next) setText(note.text);
    else if (next !== note.text)
      // A refused edit goes back to what is kept, so the line never shows what was not saved.
      void onSave(next).then((ok) => !ok && setText(note.text));
  };
  return (
    <li className="group flex items-start gap-2 rounded-aui py-0.5 pl-1 hover:bg-aui-hover/50">
      <Bullet />
      <span className="flex min-w-0 flex-1 items-center gap-3">
        {editable ? (
          <input
            aria-label="Note"
            className="w-full min-w-0 rounded-aui-sm bg-transparent px-1 py-0.5 text-aui-sm text-aui-fg outline-none focus-visible:bg-aui-bg focus-visible:outline-2 focus-visible:outline-aui-accent"
            value={text}
            maxLength={300}
            onChange={(e) => setText(e.target.value)}
            onBlur={commit}
            onKeyDown={(e) => {
              if (e.key === "Enter") e.currentTarget.blur();
              if (e.key === "Escape") {
                cancelled.current = true;
                setText(note.text);
                e.currentTarget.blur();
              }
            }}
          />
        ) : (
          <span className="px-1 py-0.5 text-aui-sm text-aui-fg">{note.text}</span>
        )}
        {/* Who wrote it and when, at the line's end on hover or focus: the list reads as one document. */}
        <span className="shrink-0 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 motion-reduce:transition-none max-sm:hidden">
          <Meta note={note} tag={tag} />
        </span>
      </span>
      {editable && (
        <span className="opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 pointer-coarse:opacity-100">
          <IconButton label={`Forget: ${note.text}`} onClick={onRemove}>
            <XIcon size={14} />
          </IconButton>
        </span>
      )}
    </li>
  );
}

/** The last line under a heading: type a new note there and press Enter. */
function AddLine({ label, onAdd }: { label: string; onAdd: (text: string) => Promise<boolean> }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <li className="flex items-start gap-2 py-0.5 pl-1">
      <Bullet faint />
      <input
        aria-label={label}
        placeholder={label}
        className="w-full min-w-0 rounded-aui-sm bg-transparent px-1 py-0.5 text-aui-sm text-aui-fg outline-none placeholder:text-aui-muted focus-visible:bg-aui-bg focus-visible:outline-2 focus-visible:outline-aui-accent"
        value={text}
        maxLength={300}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && text.trim() && !busy) {
            // Cleared once it is kept: a refused note stays to be tried again.
            const sent = text.trim();
            setBusy(true);
            void onAdd(sent).then((ok) => {
              setBusy(false);
              if (ok) setText((now) => (now.trim() === sent ? "" : now));
            });
          }
          if (e.key === "Escape") setText("");
        }}
      />
    </li>
  );
}

/** Who wrote a note and when, and where it came from, quietly under it. */
function Meta({ note, tag }: { note: Note; tag?: string }) {
  const parts: ReactNode[] = [];
  if (tag) parts.push(tag);
  if (note.by_name) parts.push(note.by_name);
  parts.push(ago(note.edited_at ?? note.at));
  if (note.source_name)
    parts.push(
      note.source_url ? (
        <a className="underline hover:text-aui-fg" href={note.source_url}>
          {note.source_name}
        </a>
      ) : (
        note.source_name
      ),
    );
  return (
    // Each fact a field of its own, apart by spacing (DES-002).
    <span className="flex gap-x-3 whitespace-nowrap text-aui-2xs text-aui-muted">
      {parts.map((p, i) => (
        // biome-ignore lint/suspicious/noArrayIndexKey: the facts keep their order
        <span key={i}>{p}</span>
      ))}
    </span>
  );
}

function Bullet({ faint = false }: { faint?: boolean }) {
  return (
    <span
      aria-hidden
      className={`mt-[11px] size-1.5 shrink-0 rounded-full ${faint ? "bg-aui-muted/40" : "bg-aui-muted"}`}
    />
  );
}

function IconButton({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick: () => void;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      className="inline-flex size-7 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11"
      onClick={onClick}
    >
      {children}
    </button>
  );
}
