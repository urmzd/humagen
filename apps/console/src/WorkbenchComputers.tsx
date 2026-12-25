import { defaultCopy } from "@humagen/components";
import {
  CodeIcon,
  CopyIcon,
  FolderIcon,
  ForkIcon,
  LayersIcon,
  MonitorIcon,
  PlusIcon,
  TerminalIcon,
  XIcon,
} from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { Drawer, DrawerFooter } from "@humagen/web";
import {
  type FormEvent,
  type ReactNode,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import type {
  Computer,
  ComputerClass,
  ComputerInput,
  SessionComputers,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError, call } from "./api.ts";
import { type BrowserStep, browserSteps, callsOfResponses } from "./browserSteps.ts";
import { ComputerStream } from "./ComputerStream.tsx";
import { Pill } from "./cards.tsx";
import {
  type Connection,
  computerPath,
  computerSelection,
  connectAddress,
  connection,
  FILES,
  MINE,
  nextTab,
  sideSelection,
  sshCommand,
  validTab,
} from "./computer.ts";
import { PENDING_READ_MS, useMyWork } from "./myWork.tsx";
import { AGENT_STEP } from "./route.ts";
import { SideThreadDraft, SideThreadView } from "./SideThread.tsx";
import { useSessionOptions } from "./sessionOptions.ts";
import {
  button,
  Empty,
  field,
  Label,
  Menu,
  moveChoice,
  Problem,
  primary,
  SkeletonRows,
  tabItem,
  tabStrip,
  useStrip,
} from "./ui.tsx";
import { AgentBrowser } from "./WorkbenchBrowser.tsx";
import type { WorkbenchTabProps } from "./workbench.ts";

const words = defaultCopy.computers;
const sided = defaultCopy.sideThread;
const tool =
  "inline-flex size-10 pointer-coarse:size-11 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:text-aui-fg hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-50";
const message = (err: unknown) => (err instanceof ApiError ? err.message : words.failed);
const describe = (c: ComputerClass) =>
  words.resources(c.name, c.cpuMillis / 1000, c.memoryMiB, c.diskMiB, c.pids);
const icons = { desktop: MonitorIcon, browser: LayersIcon, terminal: TerminalIcon, ssh: CodeIcon };
const kinds: Connection[] = ["browser", "terminal", "desktop", "ssh"];
// Every computer opens with these, and they are always there to go back to.
const TERMINAL = "terminal1";
const BASE = ["browser1", TERMINAL];
const pending = (c: Computer) => c.status === "queued" || c.status === "starting";

/**
 * What the reader has of their own in the session: their computer, on from
 * when they opened it, and their side threads as tabs beside it. The browser
 * the agent used is a tab too, for anyone who can read the session.
 */
export function WorkbenchComputers({
  thread,
  canPost,
  isSession = true,
  responses,
  selection,
  onSelection,
}: WorkbenchTabProps) {
  const steps = useMemo(() => browserSteps(callsOfResponses(responses ?? [])), [responses]);
  if (!canPost || !isSession) {
    const { step } = computerSelection(selection);
    if (!steps.length && step === undefined) return <Empty inline title={words.restricted} />;
    return (
      <AgentBrowser
        steps={steps}
        selection={step}
        onSelection={(id) => onSelection(AGENT_STEP + (id ?? ""))}
      />
    );
  }
  return (
    <Mine
      key={thread}
      thread={thread}
      steps={steps}
      selection={selection}
      onSelection={onSelection}
    />
  );
}

/** The computers a person started besides the one they have by joining. */
function useOthers(thread: string) {
  const path = computerPath(thread);
  const [classes, setClasses] = useState<ComputerClass[]>([]);
  const [computers, setComputers] = useState<Computer[]>();
  const [refresh, setRefresh] = useState(0);
  const reload = useCallback(() => setRefresh((n) => n + 1), []);
  // biome-ignore lint/correctness/useExhaustiveDependencies: Refresh reads the current owner’s live leases.
  useEffect(() => {
    let current = true;
    call<SessionComputers>("GET", path).then(
      (data) => {
        if (!current) return;
        setClasses(data.classes ?? []);
        setComputers((data.computers ?? []).filter((c) => !c.automatic));
      },
      // The reader's own computer says when there are none here.
      () => current && setComputers((c) => c ?? []),
    );
    return () => {
      current = false;
    };
  }, [path, refresh]);
  // One on its way opens by itself, and one that ends leaves the list.
  const coming = !!computers?.some(pending);
  const ends = computers?.length
    ? Math.min(...computers.map((c) => Date.parse(c.expiresAt)))
    : undefined;
  // biome-ignore lint/correctness/useExhaustiveDependencies: each read sets the next one's time.
  useEffect(() => {
    if (!coming && ends === undefined) return;
    const timer = setTimeout(
      reload,
      coming ? PENDING_READ_MS : Math.max(1000, (ends ?? 0) - Date.now() + 100),
    );
    return () => clearTimeout(timer);
  }, [coming, ends, computers, reload]);
  return { path, classes, computers, setComputers, reload };
}

// Private activity never enters the conversation's manual activity store.
function Mine({
  thread,
  steps,
  selection,
  onSelection,
}: Pick<WorkbenchTabProps, "thread" | "selection" | "onSelection"> & { steps: BrowserStep[] }) {
  const work = useMyWork();
  const others = useOthers(thread);
  const container = useRef<HTMLDivElement>(null);
  const closeRef = useRef<(() => void) | null>(null);
  const [create, setCreate] = useState(false);
  const at = computerSelection(selection);

  // Opening the pane is a reason to look at once, before the session has been open for long.
  const { turnOn } = work.computer;
  useEffect(() => turnOn(), [turnOn]);

  // A link may name the computer by the ID it had, or by whose it is.
  const isMine = !at.id || at.id === MINE || at.id === work.computer.computer?.id;
  const elsewhere =
    at.step !== undefined || at.side !== undefined || at.draft !== undefined ? undefined : at;
  // The computer whose tabs the strip shows stays while a side thread is open.
  const lastMachine = useRef(MINE);
  if (elsewhere) lastMachine.current = isMine ? MINE : (at.id ?? MINE);
  const machineId = lastMachine.current;
  const machine =
    machineId === MINE ? work.computer.computer : others.computers?.find((c) => c.id === machineId);
  const tab = elsewhere ? (at.tab ?? BASE[0]) : undefined;
  const select = (key?: string, id = machineId) => onSelection(key ? `${id}.${key}` : id);

  const [extra, setExtra] = useTabs(`computer-tabs:${machine?.id ?? ""}`, validTab);
  const [sides, setSides] = useTabs(`side-tabs:${thread}`);
  const side = at.side ?? (at.draft !== undefined ? sideSelection({ turn: at.draft }) : undefined);
  const machineKey = machine?.id;
  useEffect(() => {
    if (machineKey && tab && tab !== FILES && !BASE.includes(tab))
      setExtra((old) => (old.includes(tab) ? old : [...old, tab]));
  }, [machineKey, tab, setExtra]);
  useEffect(() => {
    if (side) setSides((old) => (old.includes(side) ? old : [...old, side]));
  }, [side, setSides]);

  const sideTitle = (key: string) =>
    computerSelection(key).draft !== undefined
      ? sided.draft
      : (work.threads.find((t) => t.id === key)?.title ?? sided.open);
  const openSide = (key: string) =>
    onSelection(key.includes(":") ? key : sideSelection({ session: key }));
  const closeSide = (key: string) => {
    setSides((old) => old.filter((k) => k !== key));
    if (key === side) select();
  };
  const strip = useStrip<HTMLDivElement>(side ?? at.step ?? tab ?? "");
  const connections = [...BASE, ...extra];
  // One that did not start holds no place.
  const full = (others.computers?.filter((c) => c.status !== "failed").length ?? 0) >= 3;
  const tabs: {
    key: string;
    label: string;
    icon: typeof MonitorIcon;
    on: boolean;
    open: () => void;
    close?: () => void;
  }[] = [
    ...connections.map((key) => {
      const kind = connection(key);
      const n = key.slice(kind.length);
      return {
        key,
        label: words.tab[kind] + (n && n !== "1" ? ` ${n}` : ""),
        icon: icons[kind],
        on: tab === key,
        open: () => select(key),
        close: BASE.includes(key)
          ? undefined
          : () => {
              if (tab === key) closeRef.current?.();
              setExtra((old) => old.filter((k) => k !== key));
              if (tab === key) select();
            },
      };
    }),
    {
      key: FILES,
      label: words.files,
      icon: FolderIcon,
      on: tab === FILES,
      open: () => select(FILES),
    },
    ...(steps.length || at.step !== undefined
      ? [
          {
            key: AGENT_STEP,
            label: words.agentBrowser,
            icon: LayersIcon,
            on: at.step !== undefined,
            open: () => onSelection(AGENT_STEP),
          },
        ]
      : []),
    ...sides.map((key) => ({
      key,
      label: sideTitle(key),
      icon: ForkIcon,
      on: side === key,
      open: () => openSide(key),
      close: () => closeSide(key),
    })),
  ];
  const closed = work.threads.filter((t) => !sides.includes(t.id));
  return (
    <div ref={container} className="flex min-h-0 min-w-0 flex-1 flex-col text-aui-base">
      {!!others.computers?.length && (
        <div className="border-b border-aui-border px-2 py-1.5 max-sm:px-4">
          <NativeSelect
            aria-label={words.choose}
            value={machineId}
            onChange={(e) => select(undefined, e.target.value)}
          >
            <NativeSelectOption value={MINE}>{words.mine}</NativeSelectOption>
            {others.computers.map((c) => (
              <NativeSelectOption key={c.id} value={c.id}>
                {c.name} · {c.id.slice(-6)}
              </NativeSelectOption>
            ))}
            {machineId !== MINE && !machine && (
              <NativeSelectOption value={machineId} disabled>
                {words.choose}
              </NativeSelectOption>
            )}
          </NativeSelect>
        </div>
      )}
      <div className="flex min-w-0 items-center border-b border-aui-border px-1 max-sm:px-4">
        <div
          ref={strip}
          className={`${tabStrip} min-w-0 flex-1`}
          role="tablist"
          aria-label={words.mine}
        >
          {tabs.map((t) => (
            <button
              type="button"
              key={t.key}
              role="tab"
              className={tabItem}
              onKeyDown={moveChoice}
              aria-selected={t.on}
              onClick={t.open}
            >
              <t.icon size={16} />
              <span className="max-w-40 truncate">{t.label}</span>
            </button>
          ))}
        </div>
        {tabs.map(
          (t) =>
            t.on &&
            t.close && (
              <button
                type="button"
                key={t.key}
                className={tool}
                aria-label={words.close(t.label)}
                onClick={t.close}
              >
                <XIcon size={16} />
              </button>
            ),
        )}
        <Menu
          label={words.newTab}
          value=""
          quiet
          align="right"
          className="shrink-0 [&>button]:size-10 pointer-coarse:[&>button]:size-11"
          shows={<PlusIcon size={18} />}
          options={[
            ...kinds.flatMap((kind) => {
              const value = nextTab(kind, connections);
              const Icon = icons[kind];
              return value ? [{ value, label: words.tab[kind], mark: <Icon size={16} /> }] : [];
            }),
            ...closed.map((t) => ({
              value: t.id,
              label: t.title || sided.open,
              mark: <ForkIcon size={16} />,
            })),
            ...(full ? [] : [{ value: "add", label: words.add, mark: <PlusIcon size={16} /> }]),
          ]}
          onChange={(value) => {
            if (value === "add") setCreate(true);
            else if (validTab(value)) select(value);
            else openSide(value);
          }}
        />
      </div>
      {at.side !== undefined ? (
        <SideThreadView
          key={at.side}
          id={at.side}
          onAnother={(turn) => onSelection(sideSelection({ turn }))}
          onMissing={() => closeSide(at.side ?? "")}
        />
      ) : at.draft !== undefined ? (
        <SideThreadDraft
          key={at.draft}
          turn={at.draft}
          thread={thread}
          onOpened={(id) => {
            setSides((old) => [...old.filter((k) => k !== side && k !== id), id]);
            work.reloadThreads();
            onSelection(sideSelection({ session: id }));
          }}
        />
      ) : at.step !== undefined ? (
        <AgentBrowser
          steps={steps}
          selection={at.step}
          onSelection={(next) => onSelection(AGENT_STEP + (next ?? ""))}
        />
      ) : machineId === MINE ? (
        <MyMachine
          thread={thread}
          tab={tab ?? FILES}
          closeRef={closeRef}
          onTerminal={() => select(TERMINAL)}
        />
      ) : machine ? (
        <OtherMachine
          key={machine.id}
          thread={thread}
          computer={machine}
          tab={tab ?? FILES}
          closeRef={closeRef}
          onGone={others.reload}
          onTerminal={() => select(TERMINAL)}
          onStopped={() => {
            others.setComputers((items) => items?.filter((c) => c.id !== machine.id));
            setExtra(() => []);
            onSelection();
          }}
        />
      ) : others.computers ? (
        <div className="aui-scroll overflow-y-auto p-4">
          <Empty
            title={words.unknown}
            action={
              <button type="button" className={button} onClick={() => onSelection()}>
                {words.mine}
              </button>
            }
          />
        </div>
      ) : (
        <SkeletonRows count={4} />
      )}
      <NewComputer
        open={create}
        path={others.path}
        classes={others.classes}
        portal={() => container.current?.closest("dialog")}
        onClose={() => setCreate(false)}
        onStarted={(item) => {
          others.setComputers((items) => [...(items ?? []), item]);
          setCreate(false);
          onSelection(item.id);
        }}
      />
    </div>
  );
}

const anyTab = () => true;

/** Tabs a person opened, kept for the page's life in this window. */
function useTabs(key: string, valid: (tab: string) => boolean = anyTab) {
  const read = useCallback(() => {
    try {
      const kept: unknown = JSON.parse(sessionStorage.getItem(key) ?? "[]");
      return Array.isArray(kept)
        ? [...new Set(kept.filter((t) => typeof t === "string" && valid(t)))]
        : [];
    } catch {
      return [];
    }
  }, [key, valid]);
  const [state, setState] = useState<{ key: string; tabs: string[] }>(() => ({
    key,
    tabs: read(),
  }));
  const tabs = state.key === key ? state.tabs : read();
  const set = useCallback(
    (change: (old: string[]) => string[]) =>
      setState((s) => {
        const old = s.key === key ? s.tabs : read();
        const next = change(old);
        if (next === old && s.key === key) return s;
        try {
          if (next.length) sessionStorage.setItem(key, JSON.stringify(next));
          else sessionStorage.removeItem(key);
        } catch {
          // Storage may be disabled. The current selection lives in the URL.
        }
        return { key, tabs: next };
      }),
    [key, read],
  );
  return [tabs, set] as const;
}

type CloseRef = { current: (() => void) | null };

/** The computer the reader has by joining: a tab of it, or how far along it is. */
function MyMachine({
  thread,
  tab,
  closeRef,
  onTerminal,
}: {
  thread: string;
  tab: string;
  closeRef: CloseRef;
  onTerminal: () => void;
}) {
  const { computer: mine } = useMyWork();
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const computer = mine.computer;
  if (mine.status !== "ready" || !computer) {
    const stuck = mine.status === "failed" || mine.status === "unavailable";
    return (
      <div className="aui-scroll overflow-y-auto p-4" role="status">
        <Empty
          title={
            mine.status === "failed"
              ? words.off
              : mine.status === "unavailable"
                ? words.unavailable
                : mine.status === "queued"
                  ? words.queued
                  : words.joining
          }
          action={
            stuck ? (
              <button type="button" className={button} onClick={mine.turnOn}>
                {words.retry}
              </button>
            ) : undefined
          }
        >
          {stuck ? mine.problem : mine.status === "queued" ? words.queuedHint : words.joiningHint}
        </Empty>
      </div>
    );
  }
  const loaded = computer.loaded;
  return (
    <>
      {mine.fresh && (
        <div className="flex items-center gap-2 border-b border-aui-border py-1 pl-4 pr-1">
          <p role="status" className="min-w-0 flex-1 text-aui-sm text-aui-muted">
            {words.fresh}
          </p>
          <button
            type="button"
            className={tool}
            aria-label={words.freshClose}
            onClick={mine.seenFresh}
          >
            <XIcon size={16} />
          </button>
        </div>
      )}
      {tab !== FILES ? (
        <Connected
          thread={thread}
          computer={computer}
          tab={tab}
          closeRef={closeRef}
          onGone={mine.gone}
          onTerminal={onTerminal}
        />
      ) : (
        <div className="aui-scroll flex min-h-0 flex-col gap-6 overflow-y-auto p-4">
          <section className="flex flex-col gap-2">
            <h3 className="font-medium">{words.loaded}</h3>
            <ul className="flex flex-col">
              {loaded?.files && <Here what={words.loadedFiles} at="/work" icon={FolderIcon} />}
              {loaded?.repositories.map((r) => (
                <Here key={r.repo} what={r.repo} at={r.dir} why={r.reason} icon={CodeIcon} />
              ))}
              {loaded?.conversation && (
                <Here what={words.loadedConversation} at="/me/conversation.md" icon={FolderIcon} />
              )}
            </ul>
            {loaded?.problems.map((p) => (
              <p key={p} className="text-aui-muted">
                {p}
              </p>
            ))}
          </section>
          <About computer={computer}>
            <p className="text-aui-muted">
              {words.ends(
                new Date(computer.expiresAt).toLocaleTimeString(undefined, { timeStyle: "short" }),
              )}
            </p>
            <p>{words.private}</p>
            <p>{words.helps}</p>
            <Problem message={problem} />
            {confirm ? (
              <Ask
                text={words.overConfirm}
                busy={busy}
                act={busy ? words.starting : words.over}
                onCancel={() => setConfirm(false)}
                onAct={() => {
                  setBusy(true);
                  setProblem(null);
                  mine
                    .startOver()
                    .then(() => setConfirm(false))
                    .catch((err: unknown) => setProblem(message(err)))
                    .finally(() => setBusy(false));
                }}
              />
            ) : (
              <button
                className={`${button} self-start`}
                type="button"
                onClick={() => setConfirm(true)}
              >
                {words.over}
              </button>
            )}
          </About>
        </div>
      )}
    </>
  );
}

/** One thing a computer started with, and where it is in it. */
function Here({
  what,
  at,
  why,
  icon: Icon,
}: {
  what: string;
  at?: string;
  why?: string;
  icon: typeof FolderIcon;
}) {
  return (
    <li className="flex min-w-0 items-start gap-2 py-1.5">
      <Icon size={16} className="mt-1 shrink-0 text-aui-muted" />
      <span className="flex min-w-0 flex-col">
        <span className="break-words">{at ? what : words.notLoaded(what)}</span>
        {at ? (
          <code className="break-all text-aui-sm text-aui-muted">{at}</code>
        ) : (
          why && (
            // The server's reason goes on from a name: "it took too long".
            <span className="inline-block text-aui-sm text-aui-muted first-letter:uppercase">
              {why}
            </span>
          )
        )}
      </span>
    </li>
  );
}

/** What a computer runs, and what its owner may do about it. */
function About({ computer, children }: { computer: Computer; children: ReactNode }) {
  const options = useSessionOptions();
  return (
    <section className="flex flex-col gap-2">
      <h3 className="font-medium">{words.about}</h3>
      <div className="flex flex-wrap items-center gap-2">
        <p className="break-all">
          {options?.images.find((i) => i.id === computer.image)?.name ?? computer.image}
        </p>
        {computer.agent && <Pill tone="ok">{words.agentOn}</Pill>}
      </div>
      {computer.digest && <code className="break-all text-aui-muted">{computer.digest}</code>}
      {computer.resources && <p>{describe(computer.resources)}</p>}
      {children}
    </section>
  );
}

/** A question asked in place before something is deleted. */
function Ask({
  text,
  act,
  busy,
  onAct,
  onCancel,
}: {
  text: string;
  act: string;
  busy: boolean;
  onAct: () => void;
  onCancel: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-2">
      <p className="w-full break-words">{text}</p>
      <button className={button} type="button" disabled={busy} onClick={onCancel}>
        {words.cancel}
      </button>
      <button className={button} type="button" disabled={busy} onClick={onAct}>
        {act}
      </button>
    </div>
  );
}

/** A computer the reader started besides their own. */
function OtherMachine({
  thread,
  computer,
  tab,
  closeRef,
  onGone,
  onTerminal,
  onStopped,
}: {
  thread: string;
  computer: Computer;
  tab: string;
  closeRef: CloseRef;
  onGone: () => void;
  onTerminal: () => void;
  onStopped: () => void;
}) {
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const stop = () => {
    setBusy(true);
    setProblem(null);
    call<void>("DELETE", `${computerPath(thread)}/${encodeURIComponent(computer.id)}`)
      .then(onStopped)
      .catch((err: unknown) => {
        setProblem(message(err));
        setBusy(false);
      });
  };
  if (computer.status !== "ready")
    return (
      <div className="aui-scroll overflow-y-auto p-4" role="status">
        <Empty
          title={
            computer.status === "failed"
              ? words.unstarted
              : computer.status === "queued"
                ? words.queued
                : words.booting
          }
          action={
            <button type="button" className={button} disabled={busy} onClick={stop}>
              {computer.status === "failed" ? words.dismiss : words.leave}
            </button>
          }
        >
          {computer.status === "queued"
            ? words.queuedHint
            : computer.status === "starting"
              ? words.bootingHint
              : undefined}
        </Empty>
        <Problem message={problem} />
      </div>
    );
  if (tab !== FILES)
    return (
      <Connected
        thread={thread}
        computer={computer}
        tab={tab}
        closeRef={closeRef}
        onGone={onGone}
        onTerminal={onTerminal}
      />
    );
  return (
    <div className="aui-scroll flex min-h-0 flex-col gap-6 overflow-y-auto p-4">
      <p>{words.emptyFiles}</p>
      <About computer={computer}>
        <time className="text-aui-muted" dateTime={computer.expiresAt}>
          {words.expiry(new Date(computer.expiresAt).toLocaleString())}
        </time>
        <p>{computer.agent ? words.agentUse : words.private}</p>
        <p className="text-aui-muted">{words.shared}</p>
        {computer.agent && <CopyValue value={computer.id} />}
        <Problem message={problem} />
        {confirm ? (
          <Ask
            text={words.confirm(computer.name)}
            busy={busy}
            act={busy ? words.stopping : words.stop}
            onCancel={() => setConfirm(false)}
            onAct={stop}
          />
        ) : (
          <button className={`${button} self-start`} type="button" onClick={() => setConfirm(true)}>
            {words.stop}
          </button>
        )}
      </About>
    </div>
  );
}

/** A connection of a computer that is on. */
function Connected({
  thread,
  computer,
  tab,
  closeRef,
  onGone,
  onTerminal,
}: {
  thread: string;
  computer: Computer;
  tab: string;
  closeRef: CloseRef;
  onGone: () => void;
  onTerminal: () => void;
}) {
  if (tab !== "ssh")
    return (
      <ComputerStream
        key={`${computer.id}.${tab}`}
        closeRef={closeRef}
        onGone={onGone}
        onTerminal={onTerminal}
        tab={tab}
        address={connectAddress(thread, computer.id, tab)}
      />
    );
  const command = sshCommand(thread, computer);
  return (
    <div className="aui-scroll flex flex-col gap-4 overflow-y-auto p-4">
      {command ? (
        <>
          <p>{words.sshHelp}</p>
          <code className="break-all">{location.origin}</code>
          <CopyValue value={command} />
        </>
      ) : (
        <Empty inline title={words.sshMissing} />
      )}
    </div>
  );
}

/** One more computer: empty, and apart from the one the reader has. */
function NewComputer({
  open,
  path,
  classes,
  portal,
  onClose,
  onStarted,
}: {
  open: boolean;
  path: string;
  classes: ComputerClass[];
  portal: () => HTMLElement | null | undefined;
  onClose: () => void;
  onStarted: (computer: Computer) => void;
}) {
  const { side } = useMyWork();
  const options = useSessionOptions();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const live = useRef(true);
  useEffect(() => {
    live.current = true;
    return () => {
      live.current = false;
    };
  }, []);
  const close = () => {
    if (busy) return;
    setProblem(null);
    onClose();
  };
  const start = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const form = new FormData(e.currentTarget);
    const input: ComputerInput = {
      name: String(form.get("name") ?? "").trim(),
      image: String(form.get("image") ?? ""),
      class: String(form.get("class") ?? "") || undefined,
      agent: side && form.has("agent"),
    };
    setBusy(true);
    setProblem(null);
    try {
      const item = await call<Computer>("POST", path, input);
      if (live.current) onStarted(item);
    } catch (err) {
      setProblem(message(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Drawer portalContainer={portal()} title={words.add} open={open} onClose={close}>
      <form className="flex flex-col gap-4" onSubmit={start}>
        <p>{words.isolation}</p>
        <Label text={words.name}>
          <input className={field} name="name" maxLength={60} required />
        </Label>
        <Label text={words.environment}>
          <NativeSelect name="image">
            <NativeSelectOption value="">{words.selected}</NativeSelectOption>
            {options?.images
              .filter((i) => i.status === "ready")
              .map((i) => (
                <NativeSelectOption key={i.id} value={i.id}>
                  {i.name}
                </NativeSelectOption>
              ))}
          </NativeSelect>
        </Label>
        {classes.length > 0 && (
          <Label text={words.size}>
            <NativeSelect name="class">
              <NativeSelectOption value="">{words.standard}</NativeSelectOption>
              {classes.map((size) => (
                <NativeSelectOption key={size.name} value={size.name}>
                  {describe(size)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          </Label>
        )}
        {side && (
          <label className="flex gap-2">
            <input className="mt-1 size-4 shrink-0" name="agent" type="checkbox" />
            <span>
              {words.agent}
              <span className="mt-1 block text-aui-muted">{words.agentRisk}</span>
            </span>
          </label>
        )}
        <Problem message={problem} />
        <DrawerFooter>
          <button type="button" className={button} disabled={busy} onClick={close}>
            {words.cancel}
          </button>
          <button type="submit" className={primary} disabled={busy}>
            {busy ? words.starting : words.start}
          </button>
        </DrawerFooter>
      </form>
    </Drawer>
  );
}

function CopyValue({ value }: { value: string }) {
  const [status, setStatus] = useState<"copy" | "copied" | "copyError">("copy");
  return (
    <div className="flex flex-wrap items-center gap-2">
      <code className="select-all break-all text-aui-base">{value}</code>
      <button
        className={button}
        type="button"
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(value);
            setStatus("copied");
          } catch {
            setStatus("copyError");
          }
        }}
      >
        <CopyIcon size={14} />
        {words[status]}
      </button>
    </div>
  );
}
