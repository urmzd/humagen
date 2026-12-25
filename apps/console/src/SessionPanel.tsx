import { defaultCopy } from "@humagen/components";
import { allTools, foldAll, type ResponseState } from "@humagen/core";
import {
  ArchiveIcon,
  BrainIcon,
  ChevronRightIcon,
  CodeIcon,
  DatabaseIcon,
  ExternalLinkIcon,
  FileIcon,
  GitHubIcon,
  MessageSquareIcon,
  MonitorIcon,
  PaperclipIcon,
  PlugIcon,
  SlackIcon,
  TerminalIcon,
} from "@humagen/renderweb";
import { Inspector } from "@humagen/web";
import { type ReactNode, useEffect, useState } from "react";
import type { Run } from "./adapter.ts";
import { SessionBackground } from "./Background.tsx";
import { agentShown } from "./branding.ts";
import { Reference } from "./cards.tsx";
import { guidanceOf, type RunGuidance } from "./RepositoryGuidance.tsx";
import { AgentCallLane } from "./ResponseActivity.tsx";
import { OriginMark } from "./refChips.tsx";
import {
  defaultTraceLoader,
  followTraces,
  readTrace,
  type TraceLoader,
  traceEvents,
} from "./responseSource.ts";
import { href } from "./route.ts";
import {
  ContextSection,
  InstructionsRow,
  type PanelOpen,
  Row,
  Section,
  type SessionChoice,
  SessionSections,
  ShowMoreList,
} from "./SessionSections.tsx";
import {
  type Output,
  type SavedFile,
  type SessionSummary,
  shortList,
  summarize,
  type UsedItem,
  type UsedKey,
} from "./sessionSummary.ts";
import type { Reference as Ref } from "./trace.ts";
import { AgentMark, SkeletonRows } from "./ui.tsx";
import type { WorkbenchTabProps } from "./workbench.ts";
import { workspaceFiles } from "./workspace-files.ts";

const words = defaultCopy.details;

/** The most answers whose activity the panel reads, newest kept. */
export const PANEL_RESPONSES = 20;

type SessionResponses = {
  responses?: ResponseState[];
  guidance?: RunGuidance[];
};

/** Answers and their recorded repository guidance, read once from the same trace. */
function useSessionResponses(runs: Run[], loader?: TraceLoader) {
  const answers = runs.filter((r) => !r.parent).slice(-PANEL_RESPONSES);
  const key = answers.map((r) => `${r.id}:${r.status}`).join("|");
  const [snapshot, setSnapshot] = useState<SessionResponses>({});
  // biome-ignore lint/correctness/useExhaustiveDependencies: keyed by each answer's id and status.
  useEffect(() => {
    let on = true;
    const read = () =>
      Promise.all(
        answers.map((r) =>
          readTrace(r, loader)
            .then((trace) => ({
              response: foldAll(traceEvents(trace)),
              guidance: guidanceOf(trace),
            }))
            .catch(() => undefined),
        ),
      ).then((all) => {
        if (!on) return;
        const responses = [];
        const guidance = new Map<string, RunGuidance>();
        for (const item of all) {
          if (!item) continue;
          responses.push(item.response);
          for (const entry of item.guidance) guidance.set(entry.run, entry);
        }
        setSnapshot({
          responses,
          guidance: [...guidance.values()].sort(
            (a, b) => Date.parse(b.started_at) - Date.parse(a.started_at),
          ),
        });
      });
    void read();
    // While an answer runs, its session's work is read again as it happens.
    const thread = answers.find((r) => r.thread)?.thread;
    const follow = (loader ?? defaultTraceLoader).follow;
    const stop =
      thread && follow && answers.some((r) => !ENDED_RUN.has(r.status))
        ? followTraces(thread, () => true, read, follow)
        : () => {};
    return () => {
      on = false;
      stop();
    };
  }, [key, loader]);
  return snapshot;
}

const ENDED_RUN = new Set(["completed", "failed", "stopped"]);

type View =
  | { kind: "summary" }
  | { kind: "agent"; name: string }
  | { kind: "used"; key: UsedKey | "origin" };

const coordination = defaultCopy.workbench.coordination;

const outputMark: Record<Output["kind"], ReactNode> = {
  spreadsheet: <FileIcon size={16} />,
  pdf: <FileIcon size={16} />,
  document: <FileIcon size={16} />,
  presentation: <FileIcon size={16} />,
  image: <FileIcon size={16} />,
  code: <CodeIcon size={16} />,
  html: <CodeIcon size={16} />,
  data: <DatabaseIcon size={16} />,
  archive: <ArchiveIcon size={16} />,
  pr: <GitHubIcon size={16} />,
  issue: <GitHubIcon size={16} />,
  slack: <SlackIcon size={16} />,
};

const usedMark: Record<UsedKey, ReactNode> = {
  uploads: <PaperclipIcon size={16} />,
  connections: <PlugIcon size={16} />,
  knowledge: <DatabaseIcon size={16} />,
  context: <MessageSquareIcon size={16} />,
  web: <ExternalLinkIcon size={16} />,
  memory: <BrainIcon size={16} />,
};

/** "Read · notes.md, plan.md": memory says whether it was read or written. */
function memoryValue(items: UsedItem[]): string {
  const wrote = items.filter((i) => i.detail === "Wrote");
  const read = items.filter((i) => i.detail !== "Wrote");
  return [
    read.length ? `${words.read} · ${shortList(read)}` : "",
    wrote.length ? `${words.wrote} · ${shortList(wrote)}` : "",
  ]
    .filter(Boolean)
    .join("; ");
}

/**
 * The session's Details: the agents it brought in, what it produced, where
 * it ran, and what it used. The thread itself is the progress. Each row
 * opens what it names: an agent's calls, a file or link, or the list behind a value.
 * Empty sections are left out.
 */
export function SessionPanel({
  responses,
  guidance,
  summary,
  origin,
  leaving,
  onClose,
  onOpenFile,
  messageId,
  active,
}: {
  guidance?: RunGuidance[];
  /** The agents that have not finished (ActiveRuns), above what the session did. */
  active?: ReactNode;
  responses: ResponseState[] | undefined;
  summary: SessionSummary | undefined;
  origin?: Ref;
  leaving?: boolean;
  onClose: () => void;
  onOpenFile?: (artifactId: string) => void;
  messageId?: string;
}) {
  const [view, setView] = useState<View>({ kind: "summary" });
  return (
    <Inspector open={!leaving} title={titleOf(view)} onClose={onClose}>
      {active && view.kind === "summary" && (
        <div className="humagen-details mb-3 border-[var(--humagen-rule)] border-b pb-3 empty:hidden">
          {active}
        </div>
      )}
      <SessionDetailsBody
        view={view}
        onView={setView}
        responses={responses}
        guidance={guidance}
        summary={summary}
        origin={origin}
        onOpenFile={onOpenFile}
        messageId={messageId}
      />
    </Inspector>
  );
}

/** What a view of Details is headed by: Details, or what a row opened. */
function titleOf(view: View): string {
  return view.kind === "summary"
    ? words.title
    : view.kind === "agent"
      ? view.name
      : view.key === "origin"
        ? words.used.origin
        : words.used[view.key];
}

/**
 * Where the agent that coordinates a session is set, in words: the session
 * itself, the app it came through, a project's default or the workspace's,
 * or none, so the entry agent answers. Undefined for a place it does not know.
 */
export function coordinatorFrom(from: string): string | undefined {
  const words = defaultCopy.workbench.coordination.from;
  if (from === "thread") return words.thread;
  if (from === "client") return words.client;
  if (from === "entry") return words.entry;
  if (from === "project:~") return words.workspace;
  if (from.startsWith("project:")) return words.project;
  return undefined;
}

/**
 * Details as the workbench's first tab: the same rows, with what a row
 * opened named above its Back, since the pane's header names the tab.
 */
export function DetailsTab({
  responses,
  guidance,
  summary,
  origin,
  openFile,
  openTab,
  openWorkspace,
  runs,
  thread,
  chosen,
  limits,
  active,
  specialists,
  coordinator,
  places,
}: WorkbenchTabProps) {
  const [view, setView] = useState<View>({ kind: "summary" });
  return (
    <>
      {view.kind === "summary" && (!!limits || !!active) && (
        <div className="humagen-details mb-3 flex min-w-0 flex-col border-[var(--humagen-rule)] border-b pb-3 empty:hidden">
          {/* Who is at work, and what waits on the reader, before how it is set up. */}
          {active}
          {/* A phone's Details control is a ring of the context, so its figures come first. */}
          {limits && (
            <ContextSection
              key={thread}
              runs={runs}
              thread={thread}
              responses={responses}
              limits={limits}
            />
          )}
        </div>
      )}
      <SessionDetailsBody
        view={view}
        onView={setView}
        heading={view.kind === "summary" ? undefined : titleOf(view)}
        responses={responses}
        guidance={guidance}
        summary={summary}
        origin={origin}
        onOpenFile={openFile}
        panel={{
          thread,
          runs,
          chosen,
          open: { tab: openTab, workspace: openWorkspace },
          context: !limits,
          coordinator,
          specialists,
          places,
        }}
      />
    </>
  );
}

/**
 * Each specialist session with its place among those of the same agent, from
 * 1: one agent has several while it works for several people at once.
 */
function laneOf(
  specialists: readonly { id: string; agent: string }[],
): { id: string; agent: string; lane: number }[] {
  const seen = new Map<string, number>();
  return specialists.map((s) => {
    const lane = (seen.get(s.agent) ?? 0) + 1;
    seen.set(s.agent, lane);
    return { ...s, lane };
  });
}

/** What the workbench gives Details that a session read on its own does not have. */
interface PanelSession {
  thread: string;
  runs: Run[];
  open: PanelOpen;
  chosen?: SessionChoice;
  /** False where Context is drawn above the body already. */
  context: boolean;
  /**
   * Who answers the session, as the session's view says (RFC 0019): nobody
   * is shown in its place when the view names nobody.
   */
  coordinator?: { agent: string; from: string };
  /** The agents with a thread of their own in the session. */
  specialists?: readonly { id: string; agent: string }[];
  /** The workspace, then each project down to the session's own. */
  places?: readonly { name: string; title: string }[];
}

/** The body of Details, in a view the caller holds: the summary, or what one of its rows opened. */
function SessionDetailsBody({
  view,
  onView: setView,
  heading,
  responses,
  guidance,
  summary,
  origin,
  onOpenFile,
  messageId,
  panel,
}: {
  view: View;
  onView: (view: View) => void;
  /** The workbench's own: the sections that need the session's runs and its other views. */
  panel?: PanelSession;
  heading?: string;
  guidance?: RunGuidance[];
  responses: ResponseState[] | undefined;
  summary: SessionSummary | undefined;
  origin?: Ref;
  onOpenFile?: (artifactId: string) => void;
  messageId?: string;
}) {
  const back = () => setView({ kind: "summary" });
  return (
    <div
      className={`humagen-details flex min-w-0 flex-col ${view.kind === "summary" ? "" : "gap-4"}`}
      data-testid="session-panel"
      data-view={view.kind}
    >
      {heading && <h3 className="font-medium text-aui-base text-aui-fg">{heading}</h3>}
      {view.kind !== "summary" && (
        <button
          type="button"
          onClick={back}
          className="inline-flex min-h-7 items-center gap-1 self-start rounded-aui px-1.5 text-aui-muted text-aui-xs hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
        >
          <ChevronRightIcon size={12} aria-hidden className="rotate-180" />
          {words.back}
        </button>
      )}
      {!summary || !responses ? (
        <SkeletonRows count={4} />
      ) : view.kind === "agent" ? (
        <div className="flex flex-col gap-4">
          {responses.flatMap((r) =>
            allTools(r)
              .filter((t) => t.kind === "agent" && (t.agent ?? t.name) === view.name)
              .map((t) => <AgentCallLane key={t.id} tool={t} messageId={messageId ?? r.id} />),
          )}
        </div>
      ) : view.kind === "used" ? (
        <ul className="flex flex-col gap-1.5" data-testid="used-list">
          {view.key === "origin" && origin ? (
            <li>
              <Reference
                kind={
                  origin.kind === "slack" || origin.kind === "github" || origin.kind === "schedule"
                    ? origin.kind
                    : "url"
                }
                label={origin.label}
                href={origin.url}
              />
            </li>
          ) : view.key !== "origin" ? (
            summary.used[view.key].map((item) => (
              <li key={item.label}>
                <Reference
                  kind={
                    view.key === "uploads" ? "file" : view.key === "knowledge" ? "corpus" : "url"
                  }
                  label={
                    item.detail && view.key === "memory"
                      ? `${item.detail} · ${item.label}`
                      : item.label
                  }
                  href={item.url}
                />
              </li>
            ))
          ) : null}
        </ul>
      ) : (
        <Summary
          summary={summary}
          responses={responses}
          guidance={guidance}
          origin={origin}
          onView={setView}
          onOpenFile={onOpenFile}
          panel={panel}
        />
      )}
    </div>
  );
}

function Summary({
  summary,
  responses,
  guidance,
  origin,
  onView,
  onOpenFile,
  panel,
}: {
  summary: SessionSummary;
  guidance?: RunGuidance[];
  responses: ResponseState[];
  panel?: PanelSession;
  origin?: Ref;
  onView: (v: View) => void;
  onOpenFile?: (artifactId: string) => void;
}) {
  // In the workbench, connections have a section of their own, memory a row of its own, and pull
  // requests are changes.
  const used = (Object.keys(summary.used) as UsedKey[]).filter(
    (k) => summary.used[k].length > 0 && !(panel && (k === "connections" || k === "memory")),
  );
  const outputs = panel ? summary.outputs.filter((o) => o.kind !== "pr") : summary.outputs;
  // Each agent once: who coordinates, then those with a thread of their own, then the rest called.
  const { coordinator } = panel ?? {};
  const threads = laneOf(panel?.specialists ?? []);
  const calls = new Map(summary.agents.map((a) => [a.name, a.calls]));
  const callsOf = (agent: string) => {
    const n = calls.get(agent);
    return n ? words.calls(n) : undefined;
  };
  const called = summary.agents.filter(
    (a) => a.name !== coordinator?.agent && !threads.some((t) => t.agent === a.name),
  );
  const agents = (!!coordinator || threads.length > 0 || called.length > 0) && (
    <Section label={words.agents} testId="agents">
      {coordinator && (
        <Row
          testId="details-coordinator"
          mark={<AgentMark name={coordinator.agent} size={18} />}
          label={
            <span
              title={[coordinatorFrom(coordinator.from), coordination.hint]
                .filter(Boolean)
                .join(". ")}
            >
              {agentShown(coordinator.agent)}
            </span>
          }
          onOpen={
            calls.has(coordinator.agent)
              ? () => onView({ kind: "agent", name: coordinator.agent })
              : undefined
          }
        />
      )}
      {threads.length > 0 && (
        <li>
          <ul className="flex flex-col" aria-label={coordination.specialists}>
            <ShowMoreList items={threads}>
              {({ id, agent, lane }) => (
                <Row
                  key={id}
                  testId="details-specialist"
                  mark={<AgentMark name={agent} size={18} />}
                  label={agentShown(agent)}
                  value={lane > 1 ? coordination.lane(lane) : callsOf(agent)}
                  href={href({ page: "message", id })}
                />
              )}
            </ShowMoreList>
          </ul>
        </li>
      )}
      <ShowMoreList items={called} shown={3}>
        {(a) => (
          <Row
            key={a.name}
            testId="details-agent"
            mark={<AgentMark name={a.name} size={18} />}
            label={agentShown(a.name)}
            value={words.calls(a.calls)}
            onOpen={() => onView({ kind: "agent", name: a.name })}
          />
        )}
      </ShowMoreList>
    </Section>
  );
  const made = outputs.length > 0 && (
    <Section label={words.outputs} testId="outputs">
      <ShowMoreList items={outputs} shown={panel ? undefined : outputs.length}>
        {(o) => (
          <Row
            key={o.key}
            testId="details-output"
            mark={outputMark[o.kind]}
            label={o.title}
            value={o.type}
            href={o.url}
            onOpen={
              o.artifactId && onOpenFile ? () => onOpenFile(o.artifactId as string) : undefined
            }
          />
        )}
      </ShowMoreList>
    </Section>
  );
  const drewOn = (origin || used.length > 0) && (
    <Section label={words.usedTitle} testId="used">
      {origin && (
        <Row
          testId="details-used"
          mark={<OriginMark kind={origin.kind} size={16} />}
          label={words.used.origin}
          value={origin.label}
          href={origin.url}
        />
      )}
      {used.map((k) => (
        <Row
          key={k}
          testId="details-used"
          mark={usedMark[k]}
          label={words.used[k]}
          value={k === "memory" ? memoryValue(summary.used[k]) : shortList(summary.used[k])}
          onOpen={() => onView({ kind: "used", key: k })}
        />
      ))}
    </Section>
  );
  if (panel)
    return (
      <SessionSections
        thread={panel.thread}
        runs={panel.runs}
        responses={responses}
        summary={summary}
        open={panel.open}
        chosen={panel.chosen}
        origin={origin}
        sources={{
          places: panel.places ?? [],
          // Who coordinates, then whoever else answered in it.
          agents: [
            ...new Set([
              ...(coordinator ? [coordinator.agent] : []),
              ...panel.runs.filter((r) => !r.parent).map((r) => r.agent),
            ]),
          ],
        }}
        guidance={guidance}
        context={panel.context}
        background={
          <SessionBackground
            // Its neighbors are keyed by the session too: one key drawn twice draws both twice.
            key={`background:${panel.thread}`}
            session={panel.thread}
            version={panel.runs.length}
          />
        }
        outputs={made}
        agents={agents}
      >
        {drewOn}
      </SessionSections>
    );
  return (
    <>
      {agents}
      {!!guidance?.length && (
        <Section label={defaultCopy.instructionsWindow.title} testId="instructions">
          <InstructionsRow guidance={guidance} />
        </Section>
      )}
      {made}
      {summary.environment.length > 0 && (
        <Section label={words.environment} testId="environment">
          {summary.environment.map((e) => (
            <Row
              key={e.kind}
              testId="details-environment"
              mark={e.kind === "sandbox" ? <TerminalIcon size={16} /> : <MonitorIcon size={16} />}
              label={e.detail ? `${e.label} · ${e.detail}` : e.label}
            />
          ))}
        </Section>
      )}
      {drewOn}
    </>
  );
}

/** The session's Details, loading what it needs once open: its answers' activity and its saved files. */
export function SessionDetailsPanel({
  active,
  runs,
  thread,
  uploads,
  origin,
  leaving,
  onClose,
  onOpenFile,
  loader,
  files: loadFiles,
}: {
  active?: ReactNode;
  runs: Run[];
  thread?: string;
  uploads?: string[];
  origin?: Ref;
  leaving?: boolean;
  onClose: () => void;
  onOpenFile?: (artifactId: string) => void;
  loader?: TraceLoader;
  files?: (thread: string) => Promise<{ files: SavedFile[]; sandbox?: string }>;
}) {
  const { responses, guidance, summary } = useSessionSummary({
    runs,
    thread,
    uploads,
    loader,
    files: loadFiles,
  });
  return (
    <SessionPanel
      active={active}
      responses={responses}
      guidance={guidance}
      summary={summary}
      origin={origin}
      leaving={leaving}
      onClose={onClose}
      onOpenFile={onOpenFile}
    />
  );
}

/** What Details and the workbench read once open: each answer's activity, and the session's summary. */
export function useSessionSummary({
  runs,
  thread,
  uploads,
  loader,
  files: loadFiles,
}: {
  runs: Run[];
  thread?: string;
  uploads?: string[];
  loader?: TraceLoader;
  files?: (thread: string) => Promise<{ files: SavedFile[]; sandbox?: string }>;
}): SessionResponses & { summary: SessionSummary | undefined } {
  const { responses, guidance } = useSessionResponses(runs, loader);
  const [extra, setExtra] = useState<{ files: SavedFile[]; sandbox?: string }>();
  useEffect(() => {
    let on = true;
    if (!thread || !loadFiles) {
      setExtra({ files: [] });
      return;
    }
    loadFiles(thread)
      .then((r) => on && setExtra(r))
      .catch(() => on && setExtra({ files: [] }));
    return () => {
      on = false;
    };
  }, [thread, loadFiles]);
  const summary = responses && extra ? summarize(responses, { ...extra, uploads }) : undefined;
  return { responses, guidance, summary };
}

/** A session's saved files and whether it ran in a sandbox, for its Details. */
export async function sessionFiles(
  thread: string,
): Promise<{ files: SavedFile[]; sandbox?: string }> {
  const [saved, boxes] = await Promise.all([
    workspaceFiles.artifacts(thread).catch(() => ({ artifacts: [] })),
    workspaceFiles.sandboxes(thread).catch(() => undefined),
  ]);
  const isolated = boxes && (boxes.session.isolated || boxes.runs.some((r) => r.isolated));
  return {
    files: saved.artifacts.map((a) => ({ id: a.id, title: a.title, kind: a.kind, mime: a.mime })),
    sandbox: isolated ? words.files(boxes?.session.files ?? 0) : undefined,
  };
}
