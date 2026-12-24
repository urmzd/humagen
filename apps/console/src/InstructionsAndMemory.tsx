import { defaultCopy } from "@humagen/components";
import {
  BookmarkIcon,
  ChevronRightIcon,
  FileIcon,
  FolderIcon,
  MessageSquareIcon,
  ProjectIcon,
  UserIcon,
  XIcon,
} from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { DecisionPair, Modal } from "@humagen/web";
import {
  createContext,
  type ReactNode,
  useCallback,
  useContext,
  useEffect,
  useRef,
  useState,
} from "react";
import type { Note } from "../../../packages/client/src/generated/types.ts";
import { api, type Preferences, type ProjectContext } from "./api.ts";
import { agentShown } from "./branding.ts";
import { follow, Pill } from "./cards.tsx";
import { ago } from "./format.ts";
import {
  accessOf,
  type Instruction,
  type InstructionScope,
  instructionsOf,
  type NoteFolder,
  type NoteScope,
  noteState,
  readFolders,
  type SessionAt,
} from "./keptHere.ts";
import { commitOf, filePath, type RunGuidance } from "./RepositoryGuidance.tsx";
import { href } from "./route.ts";
import { MemoryRow, OpensInPlace, Row, ShowMoreList } from "./SessionSections.tsx";
import type { UsedItem } from "./sessionSummary.ts";
import { AgentMark, Empty, menuRow, Problem, SkeletonRows, Tabs, textAction } from "./ui.tsx";

const words = defaultCopy.keptHere;

/** Where the session is, given once by its page to whatever is drawn beside it. */
export const SessionAtContext = createContext<SessionAt | null>(null);

type Tab = "instructions" | "memory";
/** What the pop-up opens on: a tab, and one item of it. */
interface Open {
  tab: Tab;
  item?: string;
}

interface Kept {
  instructions: Instruction[] | undefined;
  instructionsFailed: boolean;
  folders: NoteFolder[] | undefined;
  hidden: number;
  prefs: Preferences | undefined;
  /** The agent's memory is switched off. Unknown is not off. */
  agentOff: boolean;
  /** Read a folder's notes again after a change. */
  reread: (folder: NoteFolder) => Promise<void>;
  reload: () => void;
}

function useKept(at: SessionAt | null, guidance: readonly RunGuidance[]): Kept {
  const { thread = "", project = "", channel = "", agent = "" } = at ?? {};
  const [context, setContext] = useState<ProjectContext>();
  const [contextRead, setContextRead] = useState(false);
  const [instructionsFailed, setFailed] = useState(false);
  const [folders, setFolders] = useState<NoteFolder[]>();
  const [hidden, setHidden] = useState(0);
  const [prefs, setPrefs] = useState<Preferences>();
  const [agentOff, setAgentOff] = useState(false);
  const [tick, setTick] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick reads it again.
  useEffect(() => {
    if (!thread) return;
    let on = true;
    setContextRead(false);
    setFailed(false);
    setFolders(undefined);
    // With no agent to answer there is no turn to compose, and nothing is guessed.
    (agent ? api.projectContext(project, agent, channel) : Promise.resolve(undefined))
      .then((next) => on && setContext(next))
      .catch(() => on && setFailed(true))
      .finally(() => on && setContextRead(true));
    readFolders({ thread, project, channel, agent }).then((next) => {
      if (!on) return;
      setFolders(next.folders);
      setHidden(next.hidden);
    });
    api.preferences().then(
      (next) => on && setPrefs(next),
      () => {},
    );
    if (agent)
      api.memorySettings(agent).then(
        (s) => on && setAgentOff(!s.on),
        () => {},
      );
    return () => {
      on = false;
    };
  }, [thread, project, channel, agent, tick]);
  const reread = useCallback(
    async (folder: NoteFolder) => {
      const notes = await accessOf(folder, thread).read();
      setFolders((all) => all?.map((f) => (f.id === folder.id ? { ...f, notes } : f)));
    },
    [thread],
  );
  return {
    instructions: contextRead
      ? instructionsOf(context, guidance, prefs?.personal?.briefing)
      : undefined,
    instructionsFailed,
    folders,
    hidden,
    prefs,
    agentOff,
    reread,
    reload: () => setTick((t) => t + 1),
  };
}

const scopeMark: Record<InstructionScope | NoteScope, (size: number) => ReactNode> = {
  workspace: (size) => <FolderIcon size={size} />,
  project: (size) => <ProjectIcon size={size} />,
  agent: (size) => <BookmarkIcon size={size} />,
  channel: (size) => <MessageSquareIcon size={size} />,
  repository: (size) => <FileIcon size={size} />,
  personal: (size) => <UserIcon size={size} />,
  session: (size) => <MessageSquareIcon size={size} />,
  person: (size) => <UserIcon size={size} />,
};

const agentOf = (owner: string) => owner.split("@")[0] ?? "";

function Mark({
  scope,
  owner,
  size = 16,
}: {
  scope: InstructionScope | NoteScope;
  owner: string;
  size?: number;
}) {
  return scope === "agent" ? (
    <AgentMark name={agentOf(owner)} size={size} />
  ) : (
    scopeMark[scope](size)
  );
}

/** What a place is called: whose it is, or its scope where there is only one. */
function placeName(scope: InstructionScope | NoteScope, owner: string): string {
  if (scope === "agent") {
    const [agent = "", project] = owner.split("@");
    return project ? `${agentShown(agent)}, ${project}` : agentShown(agent);
  }
  if (scope === "project" || scope === "repository") return owner;
  return words.scope[scope];
}

/** Its scope, beside a name that does not say it already. */
const scopeBeside = (scope: InstructionScope | NoteScope, owner: string) =>
  placeName(scope, owner) === words.scope[scope] ? undefined : words.scope[scope];

/** Where a place is opened to be changed. */
function placeHref(
  scope: InstructionScope | NoteScope,
  owner: string,
  notes = false,
): string | undefined {
  if (scope === "agent")
    return href({ page: "agent", name: agentOf(owner), tab: notes ? "memory" : "prompt" });
  if (notes) {
    if (scope === "person") return href({ page: "library", section: "memory", scope: "personal" });
    if (scope === "project")
      return href({ page: "library", section: "memory", scope: "project", owner });
    if (scope === "workspace")
      return href({ page: "library", section: "memory", scope: "workspace" });
    return undefined;
  }
  if (scope === "personal") return href({ page: "you", section: "profile" });
  if (scope === "project" || scope === "channel") return href({ page: "project", name: owner });
  if (scope === "workspace") return href({ page: "project", name: "" });
  return undefined;
}

const keptIn = (folder: NoteFolder) => folder.notes.filter((n) => noteState(n) === "kept").length;

/**
 * Environment's last two rows. Memory is the session's own, as it was, and
 * leads to the pop-up with every place notes are kept. Instructions opens to
 * one row a place, and each opens the pop-up on it.
 */
export function InstructionsAndMemory({
  thread,
  used,
  guidance = [],
}: {
  thread: string | undefined;
  /** The memory the session's calls read or wrote. */
  used?: readonly UsedItem[];
  guidance?: readonly RunGuidance[];
}) {
  const at = useContext(SessionAtContext);
  const kept = useKept(at, guidance);
  const [open, setOpen] = useState<Open>();
  // Goes up when the pop-up changed the session's notes, which the row counts.
  const [version, setVersion] = useState(0);
  if (!at) return <MemoryRow thread={thread} used={used} />;
  const { instructions, folders } = kept;
  const written = instructions?.filter((i) => i.scope !== "personal" || i.text);
  const own = folders?.find((f) => f.scope === "session");
  return (
    <>
      <MemoryRow
        thread={thread}
        used={used}
        version={version}
        // A read that fails here leaves the pop-up as it was; the row says its own.
        onChanged={() => own && void kept.reread(own).catch(() => {})}
        more={
          <button
            type="button"
            className={textAction}
            aria-haspopup="dialog"
            onClick={() => setOpen({ tab: "memory" })}
          >
            {words.allMemory}
          </button>
        }
      />
      <OpensInPlace
        testId="kept-instructions"
        mark={<FileIcon size={16} />}
        label={words.instructions}
        value={
          kept.instructionsFailed
            ? words.failed
            : written
              ? words.places(written.length)
              : undefined
        }
        flush
      >
        <ul className="flex flex-col pl-5" aria-label={words.instructions}>
          <ShowMoreList items={written ?? []}>
            {(i) => (
              <Row
                key={i.id}
                testId="kept-instruction"
                mark={<Mark scope={i.scope} owner={i.from} />}
                label={placeName(i.scope, i.from)}
                value={i.scope === "personal" ? words.personal : scopeBeside(i.scope, i.from)}
                onOpen={() => setOpen({ tab: "instructions", item: i.id })}
              />
            )}
          </ShowMoreList>
        </ul>
      </OpensInPlace>
      {open && (
        <li>
          <KeptDialog
            kept={kept}
            at={at}
            start={open}
            onSessionNotes={() => setVersion((v) => v + 1)}
            onClose={() => setOpen(undefined)}
          />
        </li>
      )}
    </>
  );
}

function Group({
  label,
  children,
  end,
}: {
  label: ReactNode;
  children: ReactNode;
  end?: ReactNode;
}) {
  return (
    <section className="flex min-w-0 flex-col">
      <h3 className="flex min-h-8 items-center gap-2 px-2 font-medium text-aui-muted text-aui-xs">
        <span className="flex min-w-0 flex-1 items-center gap-1.5 truncate">{label}</span>
        {end}
      </h3>
      <ul className="flex min-w-0 flex-col">{children}</ul>
    </section>
  );
}

function Facts({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-aui-xs">
      {rows
        .filter(([, value]) => value)
        .map(([name, value]) => (
          <div key={name} className="contents">
            <dt className="text-aui-muted">{name}</dt>
            <dd className="min-w-0 break-words">{value}</dd>
          </div>
        ))}
    </dl>
  );
}

/**
 * Everything written down for the session, to read whole and to adjust where
 * the reader may: a list on the left, one item on the right. On a narrow
 * screen the item takes the list's place, with Back.
 */
function KeptDialog({
  kept,
  at,
  start,
  onSessionNotes,
  onClose,
}: {
  kept: Kept;
  at: SessionAt;
  start: Open;
  /** Told when one of the session's own notes was changed here. */
  onSessionNotes: () => void;
  onClose: () => void;
}) {
  const [tab, setTab] = useState<Tab>(start.tab);
  const [picked, setPicked] = useState<string | undefined>(start.item);
  const [draft, setDraft] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const instructions = kept.instructions ?? [];
  const notes = (kept.folders ?? []).flatMap((folder) =>
    folder.notes.map((note) => ({ id: `${folder.id}/${note.id}`, folder, note })),
  );
  const instruction = instructions.find((i) => i.id === picked) ?? instructions[0];
  const note = notes.find((n) => n.id === picked) ?? notes[0];
  const shown = tab === "instructions" ? instruction?.id : note?.id;
  const one = picked !== undefined;
  const pick = (id: string) => {
    if (draft && !window.confirm(defaultCopy.memoryFiles.leaveDraft)) return;
    setDraft(false);
    setPicked(id);
    // Where the item takes the list's place, reading starts at its heading.
    requestAnimationFrame(() => {
      if (list.current?.offsetParent === null) heading.current?.focus();
    });
  };
  const back = () => {
    const was = shown;
    setPicked(undefined);
    requestAnimationFrame(() =>
      list.current?.querySelector<HTMLElement>(`[data-item="${CSS.escape(was ?? "")}"]`)?.focus(),
    );
  };
  const item = (id: string, body: ReactNode) => (
    <li key={id}>
      <button
        type="button"
        data-item={id}
        aria-current={id === shown || undefined}
        className={`${menuRow()} aria-[current=true]:bg-aui-hover`}
        onClick={() => pick(id)}
      >
        {body}
      </button>
    </li>
  );
  const shared = instructions.filter((i) => i.scope !== "personal");
  const personal = instructions.filter((i) => i.scope === "personal");
  return (
    <Modal title={words.title} onClose={onClose} fullScreenOnPhone>
      <div className="flex min-h-0 flex-1 flex-col" data-testid="kept-dialog" data-tab={tab}>
        <header className="flex items-center gap-2 px-4 pt-3">
          <div className="min-w-0 flex-1">
            <Tabs<Tab>
              label={words.title}
              value={tab}
              tabs={[
                { id: "instructions", label: words.instructions },
                { id: "memory", label: words.memory },
              ]}
              onChange={(next) => {
                setTab(next);
                setPicked(undefined);
                setDraft(false);
              }}
            />
          </div>
          <Button
            variant="ghost"
            size="icon"
            aria-label={words.close}
            title={words.close}
            className="shrink-0 text-aui-muted pointer-coarse:size-11"
            onClick={onClose}
          >
            <XIcon size={16} />
          </Button>
        </header>
        <div className="@container flex min-h-0 flex-1">
          <div
            ref={list}
            data-kept-list=""
            className={`aui-scroll min-h-0 w-full shrink-0 flex-col gap-3 overflow-y-auto p-2 @min-[36rem]:flex @min-[36rem]:w-64 @min-[36rem]:border-[var(--humagen-rule)] @min-[36rem]:border-r ${one ? "hidden" : "flex"}`}
          >
            {tab === "instructions" ? (
              !kept.instructions ? (
                <SkeletonRows count={4} />
              ) : (
                <>
                  <Group label={words.shared}>
                    {kept.instructionsFailed && (
                      <li className="px-2 py-1">
                        <Problem
                          message={words.failed}
                          action={
                            <button type="button" className={textAction} onClick={kept.reload}>
                              {words.retry}
                            </button>
                          }
                        />
                      </li>
                    )}
                    {!kept.instructionsFailed && shared.length === 0 && (
                      <li className="px-2">
                        <Empty inline title={words.noInstructions} />
                      </li>
                    )}
                    {shared.map((i) =>
                      item(
                        i.id,
                        <>
                          <span className="flex size-5 shrink-0 items-center justify-center text-aui-muted">
                            <Mark scope={i.scope} owner={i.from} />
                          </span>
                          <span className="min-w-0 flex-1 truncate">
                            {placeName(i.scope, i.from)}
                          </span>
                          <span className="shrink-0 text-aui-muted text-aui-xs">
                            {scopeBeside(i.scope, i.from)}
                          </span>
                        </>,
                      ),
                    )}
                  </Group>
                  {personal.length > 0 && (
                    <Group label={words.personal}>
                      {personal.map((i) =>
                        item(
                          i.id,
                          <>
                            <span className="flex size-5 shrink-0 items-center justify-center text-aui-muted">
                              <UserIcon size={16} />
                            </span>
                            <span className="min-w-0 flex-1 truncate">{words.scope.personal}</span>
                          </>,
                        ),
                      )}
                    </Group>
                  )}
                  <p className="mt-auto px-2 pt-2 text-aui-muted text-aui-xs">{words.ownRules}</p>
                </>
              )
            ) : !kept.folders ? (
              <SkeletonRows count={5} />
            ) : (
              <>
                {kept.folders.map((folder) => (
                  <Group
                    key={folder.id}
                    label={
                      <>
                        <Mark scope={folder.scope} owner={folder.owner} size={14} />
                        <span className="truncate text-aui-fg">
                          {placeName(folder.scope, folder.owner)}
                        </span>
                        <span className="font-normal">
                          {scopeBeside(folder.scope, folder.owner)}
                        </span>
                      </>
                    }
                    // What is proposed says so on its own row.
                    end={
                      <span className="shrink-0 font-normal">
                        {folder.failed ? words.failed : words.notes(keptIn(folder))}
                      </span>
                    }
                  >
                    {folder.scope === "agent" && kept.agentOff && (
                      <li className="px-2 pb-1 text-aui-muted text-aui-xs">{words.agentOff}</li>
                    )}
                    {folder.notes.length === 0 && !folder.failed && (
                      <li className="px-2">
                        <Empty inline title={words.emptyFolder} />
                      </li>
                    )}
                    <ShowMoreList items={folder.notes}>
                      {(n) => {
                        const state = noteState(n);
                        return item(
                          `${folder.id}/${n.id}`,
                          <>
                            <span className="min-w-0 flex-1 truncate">{n.text}</span>
                            {state !== "kept" && (
                              <Pill size="compact" tone={state === "proposed" ? "warn" : undefined}>
                                {words.state[state]}
                              </Pill>
                            )}
                          </>,
                        );
                      }}
                    </ShowMoreList>
                  </Group>
                ))}
                {kept.hidden > 0 && (
                  <p className="px-2 text-aui-muted text-aui-xs">{words.hidden(kept.hidden)}</p>
                )}
                {kept.prefs?.personal && (
                  <p className="mt-auto px-2 pt-2 text-aui-muted text-aui-xs">
                    {words.remembering[kept.prefs.personal.remember ? "on" : "off"]}{" "}
                    <a
                      className="text-aui-fg underline underline-offset-4"
                      href={href({ page: "settings", section: "memory" })}
                    >
                      {words.settings}
                    </a>
                  </p>
                )}
              </>
            )}
          </div>
          <div
            className={`aui-scroll min-h-0 min-w-0 flex-1 flex-col gap-4 overflow-y-auto p-4 @min-[36rem]:flex ${one ? "flex" : "hidden"}`}
          >
            <Button
              variant="ghost"
              size="sm"
              className="self-start text-aui-muted @min-[36rem]:hidden pointer-coarse:min-h-11"
              onClick={back}
            >
              <ChevronRightIcon size={12} aria-hidden className="rotate-180" />
              {words.back}
            </Button>
            {tab === "instructions"
              ? instruction && <InstructionDetail heading={heading} instruction={instruction} />
              : note && (
                  <NoteDetail
                    // Another note starts unedited.
                    key={note.id}
                    heading={heading}
                    folder={note.folder}
                    note={note.note}
                    thread={at.thread}
                    onDraft={setDraft}
                    onChanged={async (gone) => {
                      if (note.folder.scope === "session") onSessionNotes();
                      await kept.reread(note.folder);
                      if (gone) back();
                    }}
                  />
                )}
          </div>
        </div>
      </div>
    </Modal>
  );
}

const detailHeading = "flex min-w-0 items-center gap-2 font-medium text-aui-base outline-none";

function InstructionDetail({
  instruction: i,
  heading,
}: {
  instruction: Instruction;
  heading: React.RefObject<HTMLHeadingElement | null>;
}) {
  const name = placeName(i.scope, i.from);
  const commit = i.file && commitOf(i.file.repository, i.file.ref);
  const path = i.file && filePath(i.file.path);
  const link = i.file
    ? commit && path
      ? `https://github.com/${i.file.repository}/blob/${i.file.ref}/${path}`
      : undefined
    : placeHref(i.scope, i.from);
  const source = i.file ? `${i.file.repository}/${i.file.path}` : name;
  const open = i.file
    ? words.openGitHub
    : i.scope === "personal"
      ? words.editBriefing
      : words.openIn(name);
  return (
    <article className="flex min-w-0 flex-col gap-4" data-testid="kept-instruction-detail">
      <h3 ref={heading} tabIndex={-1} className={detailHeading}>
        <Mark scope={i.scope} owner={i.from} size={18} />
        <span className="min-w-0 break-words">{name}</span>
      </h3>
      <Facts
        rows={[
          [words.facts.scope, words.scope[i.scope]],
          [words.facts.source, source !== words.scope[i.scope] && source],
          [words.facts.reaches, words.reaches[i.scope]],
          [words.facts.commit, i.file?.ref.slice(0, 7)],
        ]}
      />
      {i.file?.status === "cut" && <p className="text-aui-sm text-aui-warn">{words.cut}</p>}
      {i.file?.status === "skipped" && (
        <p className="text-aui-muted text-aui-sm">{words.skipped}</p>
      )}
      {!i.file &&
        (i.text ? (
          <p className="whitespace-pre-wrap break-words text-aui-sm">{i.text}</p>
        ) : (
          <Empty inline title={words.noBriefing} />
        ))}
      {i.shortened && (
        <p className="text-aui-muted text-aui-xs">
          {words.shortened(i.shortened.toLocaleString())}
        </p>
      )}
      {link && (
        <a
          href={link}
          className={`${textAction} self-start`}
          {...(i.file ? { target: "_blank", rel: "noreferrer" } : { onClick: follow })}
        >
          {open}
        </a>
      )}
    </article>
  );
}

function NoteDetail({
  folder,
  note: n,
  thread,
  heading,
  onDraft,
  onChanged,
}: {
  folder: NoteFolder;
  note: Note;
  thread: string;
  heading: React.RefObject<HTMLHeadingElement | null>;
  /** Told whether there are words here that leaving would lose. */
  onDraft: (unsaved: boolean) => void;
  onChanged: (gone: boolean) => Promise<void>;
}) {
  const access = accessOf(folder, thread);
  const [text, setText] = useState<string>();
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const state = noteState(n);
  const place = placeName(folder.scope, folder.owner);
  const link = placeHref(folder.scope, folder.owner, true);
  const change = async (act: Promise<unknown>, gone = false) => {
    setBusy(true);
    setFailed(false);
    try {
      await act;
      setText(undefined);
      onDraft(false);
      await onChanged(gone);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  const said = (who: string | undefined, when: string | undefined) =>
    [who, when && ago(when)].filter(Boolean).join(", ");
  return (
    <article
      className="flex min-w-0 flex-col gap-4"
      data-testid="kept-note-detail"
      data-state={state}
    >
      <h3 ref={heading} tabIndex={-1} className={detailHeading}>
        <Mark scope={folder.scope} owner={folder.owner} size={18} />
        <span className="min-w-0 break-words">{place}</span>
        {state !== "kept" && (
          <Pill size="compact" tone={state === "proposed" ? "warn" : undefined}>
            {words.state[state]}
          </Pill>
        )}
      </h3>
      {text === undefined ? (
        <p className="whitespace-pre-wrap break-words text-aui-base">{n.text}</p>
      ) : (
        <form
          className="flex flex-col gap-2"
          onSubmit={(event) => {
            event.preventDefault();
            if (text.trim() && access.edit) void change(access.edit(n.id, text.trim()));
          }}
        >
          <Textarea
            aria-label={words.note}
            autoFocus
            // Editing goes on from the end of what is written.
            onFocus={(event) => {
              const end = event.target.value.length;
              event.target.setSelectionRange(end, end);
            }}
            rows={4}
            value={text}
            disabled={busy}
            onChange={(event) => {
              setText(event.target.value);
              onDraft(event.target.value !== n.text);
            }}
          />
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy}
              onClick={() => {
                setText(undefined);
                onDraft(false);
              }}
            >
              {words.cancel}
            </Button>
            <Button
              type="submit"
              size="sm"
              disabled={busy || !text.trim() || text.trim() === n.text}
            >
              {words.save}
            </Button>
          </div>
        </form>
      )}
      {state !== "kept" && <p className="text-aui-muted text-aui-sm">{words.stateHint[state]}</p>}
      <Facts
        rows={[
          [words.facts.scope, words.scope[folder.scope]],
          // What is proposed or past its date says how far it reaches in its own line.
          [words.facts.available, state === "kept" && words.noteReaches[folder.scope]],
          [words.facts.kind, n.kind && words.kind[n.kind]],
          [words.facts.by, said(n.by_name, n.at)],
          [words.facts.edited, n.edited_at && said(n.edited_by, n.edited_at)],
          [
            words.facts.from,
            n.source_name &&
              (n.source_url ? (
                <a className="underline underline-offset-4" href={n.source_url}>
                  {n.source_name}
                </a>
              ) : (
                n.source_name
              )),
          ],
          [
            words.facts.expires,
            n.expires_at && (
              <time dateTime={n.expires_at}>{new Date(n.expires_at).toLocaleDateString()}</time>
            ),
          ],
          [
            words.facts.used,
            !!n.uses && words.uses(n.uses, n.last_used_at ? ago(n.last_used_at) : ""),
          ],
        ]}
      />
      {state === "kept" && <p className="text-aui-muted text-aui-xs">{words.limit}</p>}
      {failed && <Problem message={words.changeFailed} />}
      {text === undefined && (
        <div className="flex flex-wrap items-center gap-2">
          {folder.canWrite &&
            (state === "proposed" ? (
              <DecisionPair
                about={n.text}
                busy={busy}
                onDecline={() => void change(access.remove(n.id), true)}
                onApprove={() => void change(access.keep(n.id))}
              />
            ) : asking ? (
              <>
                <span className="text-aui-sm">{words.deleteAsk}</span>
                <Button
                  size="sm"
                  variant="outline"
                  autoFocus
                  disabled={busy}
                  onClick={() => setAsking(false)}
                >
                  {words.cancel}
                </Button>
                <Button
                  size="sm"
                  variant="destructive"
                  disabled={busy}
                  onClick={() => void change(access.remove(n.id), true)}
                >
                  {words.delete}
                </Button>
              </>
            ) : (
              <>
                {folder.canEdit && access.edit && (
                  <Button size="sm" variant="outline" onClick={() => setText(n.text)}>
                    {words.edit}
                  </Button>
                )}
                <Button size="sm" variant="outline" onClick={() => setAsking(true)}>
                  {words.delete}
                </Button>
              </>
            ))}
          {link && !asking && (
            <span className="ml-auto">
              <a href={link} onClick={follow} className={textAction}>
                {words.openIn(words.memory)}
              </a>
            </span>
          )}
        </div>
      )}
    </article>
  );
}
