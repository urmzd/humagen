import { defaultCopy } from "@humagen/components";
import { XIcon } from "@humagen/renderweb";
import { Switch } from "@humagen/renderweb/ui/switch";
import { Modal } from "@humagen/web";
import { useEffect, useRef, useState } from "react";
import { ApiError, api, type Note, type Preferences } from "./api.ts";
import { agentShown } from "./branding.ts";
import { ago } from "./format.ts";
import { MemoryAsk } from "./MemoryAsk.tsx";
import { type MemoryAccess, MemoryDocument } from "./MemoryDocument.tsx";
import { href } from "./route.ts";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { boxedRows, button, FlashNote, Problem, pageTitle, SkeletonRows, useFlash } from "./ui.tsx";

const words = defaultCopy.memoryKeeping;

/**
 * Memory settings, one row a choice, built from the same rows for a person's
 * own memory (Settings > Memory) and an agent's (its Memory section).
 */

/**
 * Delete All, with a confirm step in the row itself: the button asks once,
 * then Cancel and Delete All stand in its place until one is pressed.
 */
function DeleteAllRow({
  label,
  hint,
  disabled = false,
  onDelete,
}: {
  label: string;
  hint: string;
  disabled?: boolean;
  onDelete: () => Promise<unknown>;
}) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState("");
  const flash = useFlash();
  const cancel = useRef<HTMLButtonElement>(null);
  const ask = useRef<HTMLButtonElement>(null);
  const previous = useRef(confirming);
  // Focus follows the step, so a keyboard is never left on a button that went away.
  useEffect(() => {
    if (previous.current === confirming) return;
    previous.current = confirming;
    (confirming ? cancel : ask).current?.focus();
  }, [confirming]);
  return (
    <>
      <SettingRow
        label={confirming ? words.confirm.title : label}
        hint={confirming ? words.confirm.body : hint}
        control={
          <span className="relative flex items-center gap-2">
            <FlashNote flash={flash.flash} align="right" />
            {confirming ? (
              <>
                <button
                  ref={cancel}
                  type="button"
                  className={button}
                  disabled={busy}
                  onClick={() => setConfirming(false)}
                >
                  {words.confirm.cancel}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  className={`${button} border-aui-bad/50 text-aui-bad hover:bg-aui-bad/10`}
                  onClick={() => {
                    setBusy(true);
                    setProblem("");
                    onDelete()
                      .then(() => {
                        setConfirming(false);
                        flash.say(words.deleted);
                      })
                      .catch((e: unknown) =>
                        setProblem(e instanceof ApiError ? e.message : words.confirm.failed),
                      )
                      .finally(() => setBusy(false));
                  }}
                >
                  {words.confirm.delete}
                </button>
              </>
            ) : (
              <button
                ref={ask}
                type="button"
                className={`${button} text-aui-bad`}
                disabled={disabled}
                onClick={() => setConfirming(true)}
              >
                {words.confirm.delete}
              </button>
            )}
          </span>
        }
      />
      {problem && (
        <div className="px-4 pb-3">
          <Problem message={problem} />
        </div>
      )}
    </>
  );
}

/**
 * An agent's memory settings: whether it remembers, which agent writes its
 * notes (the workspace's memory agent, chosen in Settings > Events > A turn ends), and
 * Delete All. `onWriter` is told the writer once it is read, "" for none.
 */
export function AgentMemorySettings({
  name,
  canWrite,
  onDeleted,
  onWriter,
}: {
  name: string;
  canWrite: boolean;
  /** Read the notes again after Delete All. */
  onDeleted: () => void;
  onWriter?: (writer: string) => void;
}) {
  const agent = words.agent;
  const [settings, setSettings] = useState<{ on: boolean; writer: string } | null>(null);
  const [problem, setProblem] = useState("");
  // biome-ignore lint/correctness/useExhaustiveDependencies: read again only for another agent
  useEffect(() => {
    let live = true;
    api
      .memorySettings(name)
      .then((s) => {
        if (!live) return;
        setSettings(s);
        onWriter?.(s.writer);
      })
      .catch(() => live && setProblem("The memory settings could not be read."));
    return () => {
      live = false;
    };
  }, [name]);
  const shown = agentShown(name);
  return (
    <SettingsGroup title={agent.title}>
      {!settings ? (
        <div className="px-4 py-3">
          {problem ? <Problem message={problem} /> : <SkeletonRows count={2} />}
        </div>
      ) : (
        <>
          <SettingRow
            label={agent.on}
            hint={settings.on ? agent.onHint(shown) : agent.offHint}
            muted={!settings.on}
            control={
              <Switch
                aria-label={agent.on}
                checked={settings.on}
                disabled={!canWrite}
                onCheckedChange={(on) => {
                  setProblem("");
                  setSettings({ ...settings, on });
                  api
                    .setMemoryOn(name, on)
                    .then(setSettings)
                    .catch((e: unknown) => {
                      setSettings({ ...settings });
                      setProblem(
                        e instanceof ApiError
                          ? e.message
                          : "The memory setting could not be saved.",
                      );
                    });
                }}
              />
            }
          />
          <SettingRow
            label={agent.writer}
            hint={agent.writerHint}
            control={
              <span className="flex items-center gap-3 text-aui-sm">
                <span className={settings.writer ? "text-aui-fg" : "text-aui-muted"}>
                  {settings.writer ? agentShown(settings.writer) : agent.noWriter}
                </span>
                {canWrite && (
                  <a
                    className="text-aui-muted underline hover:text-aui-fg"
                    href={href({ page: "settings", section: "workspace" })}
                  >
                    {agent.changeWriter}
                  </a>
                )}
              </span>
            }
          />
          {canWrite && (
            <DeleteAllRow
              label={agent.deleteAll}
              hint={agent.deleteHint}
              onDelete={() => api.forgetAllMemory(name).then(onDeleted)}
            />
          )}
          {problem && (
            <div className="px-4 pb-3">
              <Problem message={problem} />
            </div>
          )}
        </>
      )}
    </SettingsGroup>
  );
}

/** A person's own notes, through their routes. */
const personalAccess: MemoryAccess = {
  add: (text, kind) => api.rememberPersonal({ text, ...(kind ? { kind } : {}) }),
  edit: (n, text) => api.editPersonalMemory(n.id, { text, kind: n.kind }),
  remove: (n) => api.forgetPersonal(n.id),
  approve: (n) => api.approvePersonal([n.id]),
};

/** When a memory last changed: its newest note, kept or proposed. */
function updatedAt(notes: Note[]): string | null {
  let last = "";
  for (const n of notes)
    for (const at of [n.at, n.edited_at, n.reviewed_at]) if (at && at > last) last = at;
  return last || null;
}

/**
 * Settings > Memory: whether Humagen remembers things about the person, what
 * it remembers (Manage opens it), whether conversations that used tools may
 * add to it, whether it reaches project conversations, and Delete All.
 * Each switch saves at once.
 */
export function PersonalMemorySettings({
  prefs,
  read,
  memoryAgent,
  onPrefs,
}: {
  prefs: Preferences;
  /** The saved preferences are read: a switch saves every field, so none is shown before. */
  read: boolean;
  /** The workspace's memory agent, "" for none: without one Manage offers no Ask bar. */
  memoryAgent: string;
  onPrefs: (next: Preferences) => void;
}) {
  const personal = words.personal;
  const [notes, setNotes] = useState<Note[] | null>(null);
  const [open, setOpen] = useState(false);
  const [problem, setProblem] = useState("");
  const load = () => {
    api
      .personalMemory()
      .then(setNotes)
      .catch(() => setNotes([]));
  };
  useEffect(load, []);
  const mine = prefs.personal;
  const save = (patch: Partial<NonNullable<Preferences["personal"]>>) => {
    if (!read || !mine) return;
    setProblem("");
    // Read again first: the briefing may have been written from a session since this page was read.
    api
      .preferences()
      .then((now) =>
        api.savePreferences({
          display_name: now.display_name,
          theme: now.theme,
          accent: now.accent,
          personal: { ...(now.personal ?? mine), ...patch },
        }),
      )
      .then(onPrefs)
      .catch((e: unknown) => setProblem(e instanceof ApiError ? e.message : personal.saveFailed));
  };
  const kept = (notes ?? []).filter((n) => n.status === "approved");
  const updated = notes ? updatedAt(notes) : null;
  const remember = mine?.remember ?? false;
  return (
    <>
      <header className="pb-2">
        <h1 className={pageTitle}>{defaultCopy.navigation.memory}</h1>
      </header>
      <Problem message={problem} />
      {!read || !mine ? (
        <SkeletonRows count={4} />
      ) : (
        <section aria-label={defaultCopy.navigation.memory} className={boxedRows}>
          <SettingRow
            label={personal.remember}
            hint={personal.rememberHint}
            control={
              <Switch
                aria-label={personal.remember}
                checked={remember}
                onCheckedChange={(on) => save({ remember: on })}
              />
            }
          />
          <SettingRow
            label={personal.summary}
            hint={
              notes === null ? "…" : personal.summaryHint(kept.length, updated ? ago(updated) : "")
            }
            control={
              <button
                type="button"
                className={button}
                aria-haspopup="dialog"
                onClick={() => setOpen(true)}
              >
                {personal.manage}
              </button>
            }
          />
          <SettingRow
            label={personal.tools}
            hint={personal.toolsHint}
            muted={!remember}
            control={
              <Switch
                aria-label={personal.tools}
                checked={remember && (mine.remember_from_tools ?? false)}
                disabled={!remember}
                onCheckedChange={(on) => save({ remember_from_tools: on })}
              />
            }
          />
          <SettingRow
            label={personal.projects}
            hint={personal.projectsHint}
            control={
              <Switch
                aria-label={personal.projects}
                checked={mine.use_personal_memory_in_projects}
                onCheckedChange={(on) => save({ use_personal_memory_in_projects: on })}
              />
            }
          />
          <DeleteAllRow
            label={personal.deleteAll}
            hint={personal.deleteHint}
            disabled={notes !== null && notes.length === 0}
            onDelete={() => api.forgetAllPersonal().then(load)}
          />
        </section>
      )}
      <MemoryModal
        open={open}
        notes={notes ?? []}
        canAsk={memoryAgent !== ""}
        onClose={() => setOpen(false)}
        onChanged={load}
      />
    </>
  );
}

/**
 * A person's memory in a large modal: its title and when it last changed,
 * a close, the notes as one document to read and edit, and the Ask or update
 * bar pinned at the bottom of the modal.
 */
export function MemoryModal({
  open,
  notes,
  canAsk,
  onClose,
  onChanged,
}: {
  open: boolean;
  notes: Note[];
  /** The workspace has a memory agent to answer the bar. */
  canAsk: boolean;
  onClose: () => void;
  onChanged: () => void;
}) {
  const personal = words.personal;
  const updated = updatedAt(notes);
  return (
    <Modal fullScreenOnPhone open={open} title={personal.title} onClose={onClose}>
      <div className="flex min-h-14 shrink-0 items-center justify-between gap-3 border-aui-border border-b py-2 pr-3 pl-5">
        {/* The dialog is named by its own hidden heading; this one is what is seen. */}
        <p aria-hidden className="flex min-w-0 flex-wrap items-baseline gap-x-3">
          <span className="font-medium text-aui-base text-aui-fg">{personal.title}</span>
          {updated && (
            <span className="text-aui-xs text-aui-muted">{personal.updated(ago(updated))}</span>
          )}
        </p>
        <button
          type="button"
          aria-label={words.close}
          title={words.close}
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:size-11"
          onClick={onClose}
        >
          <XIcon size={16} />
        </button>
      </div>
      <div className="aui-scroll min-h-0 flex-1 overflow-y-auto px-5 py-5">
        {open && (
          <MemoryDocument notes={notes} canWrite access={personalAccess} onChanged={onChanged} />
        )}
      </div>
      {open && canAsk && (
        <div className="shrink-0 border-aui-border border-t px-4 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))]">
          <MemoryAsk
            ask={(text, signal) => api.askPersonalMemory(text, signal)}
            onAnswered={onChanged}
          />
        </div>
      )}
    </Modal>
  );
}
