import { defaultCopy } from "@humagen/components";
import type { ResponseState } from "@humagen/core";
import {
  BrainIcon,
  ChevronDownIcon,
  ChevronRightIcon,
  DiffIcon,
  ExternalLinkIcon,
  FolderIcon,
  GaugeIcon,
  GitHubIcon,
  LayersIcon,
  PlugIcon,
  ServerIcon,
  SettingsIcon,
  WrenchIcon,
  XIcon,
} from "@humagen/renderweb";
import { DecisionPair, WordsRow } from "@humagen/web";
import { type ReactNode, useEffect, useId, useState } from "react";
import type { RunRepoCheckout } from "../../../packages/client/src/generated/types.ts";
import type { Run } from "./adapter.ts";
import { api, type Note, type ThreadUsage, type ToolCredential } from "./api.ts";
import { agentShown } from "./branding.ts";
import { ConnectionLogo } from "./ConnectionLogo.tsx";
import type { PaneTab } from "./pane.ts";
import { OriginMark } from "./refChips.tsx";
import { href, type WorkbenchTabId } from "./route.ts";
import { SessionCompact } from "./SessionCompact.tsx";
import {
  checkoutOf,
  contextUse,
  localChanges,
  type PullFacts,
  type PullRef,
  pullFacts,
  pullKey,
  pullsOf,
  repoChoice,
  reposOf,
  type SandboxState,
  sandboxState,
} from "./sessionContext.ts";
import { sessionMemory } from "./sessionMemory.ts";
import { type SessionOptions, useSessionOptions } from "./sessionOptions.ts";
import type { SessionSummary, UsedItem } from "./sessionSummary.ts";
import type { Reference as Ref } from "./trace.ts";
import { UsageMeter } from "./UsageMeter.tsx";
import { AgentMark, menuRow } from "./ui.tsx";
import { compact, costWords, count } from "./usage.ts";
import { type ConversationSandboxes, workspaceFiles } from "./workspace-files.ts";

const words = defaultCopy.sessionPanel;

const row = `${menuRow()} justify-between px-(--row-x)!`;

/** The panel's one column of marks: every row's icon, logo or agent sits in it. */
export const markSlot =
  "flex size-5 shrink-0 items-center justify-center text-aui-muted [&>svg]:max-h-5";

/**
 * One row of the panel: a mark, what it is, a short quiet value, and where it
 * leads. A row is one line; `sub` is for what a line cannot hold, such as why
 * something failed. A link out shows its mark on hover and focus, and always
 * where there is no hover.
 */
export function Row({
  mark,
  label,
  sub,
  value,
  onOpen,
  href: link,
  testId,
  expanded,
  controls,
}: {
  mark: ReactNode;
  label: ReactNode;
  /** A second line under the label, as a pull request's numbers or why a checkout failed. */
  sub?: ReactNode;
  value?: ReactNode;
  onOpen?: () => void;
  href?: string;
  testId?: string;
  /** The row opens a part of the panel in place, which is open or not. */
  expanded?: boolean;
  /** The part it opens. */
  controls?: string;
}) {
  const toggles = expanded !== undefined;
  const leaves = !!link && /^https?:/.test(link);
  const body = (
    <>
      <span className="flex min-w-0 items-center gap-2">
        <span className={markSlot}>{mark}</span>
        <span className="flex min-w-0 flex-col">
          <span className="min-w-0 truncate">{label}</span>
          {sub && (
            <span className="min-w-0 whitespace-normal text-aui-muted text-aui-xs [overflow-wrap:anywhere]">
              {sub}
            </span>
          )}
        </span>
      </span>
      <span className="flex min-w-0 max-w-[55%] shrink-0 items-center gap-1 text-aui-muted text-aui-xs">
        {value !== undefined && <span className="min-w-0 truncate">{value}</span>}
        {toggles ? (
          <ChevronDownIcon
            size={12}
            aria-hidden
            className={`shrink-0 transition-transform motion-reduce:transition-none ${expanded ? "" : "-rotate-90"}`}
          />
        ) : leaves ? (
          <ExternalLinkIcon
            size={12}
            aria-hidden
            className="shrink-0 pointer-fine:opacity-0 pointer-fine:group-hover/row:opacity-100 pointer-fine:group-focus-visible/row:opacity-100"
          />
        ) : (
          (link || onOpen) && <ChevronRightIcon size={12} aria-hidden className="shrink-0" />
        )}
      </span>
    </>
  );
  const tall = sub ? "py-1.5" : "";
  if (!link && !onOpen)
    return (
      <li
        className={`flex min-h-9 items-center justify-between gap-2 px-(--row-x) text-aui-sm ${tall}`}
        data-testid={testId}
      >
        {body}
      </li>
    );
  if (link)
    return (
      <li>
        <a
          href={link}
          {...(leaves ? { target: "_blank", rel: "noreferrer" } : {})}
          className={`group/row ${row} ${tall}`}
          data-testid={testId}
        >
          {body}
        </a>
      </li>
    );
  return (
    <li>
      <button
        type="button"
        onClick={onOpen}
        aria-expanded={toggles ? expanded : undefined}
        aria-controls={toggles ? controls : undefined}
        className={`${row} ${tall}`}
        data-testid={testId}
      >
        {body}
      </button>
    </li>
  );
}

/**
 * A titled group of rows, with a rule between it and the section before. Every
 * section of the panel is one of these, so their headings and rules match. A
 * section with nothing to say is left out by its caller.
 */
export function Section({
  label,
  children,
  testId,
  action,
  unlessEmpty,
}: {
  label: string;
  children: ReactNode;
  testId?: string;
  /** Its rows may turn out to hold nothing; it shows once one does. */
  unlessEmpty?: boolean;
  /** One control at the end of the heading, as the way to manage what is listed. */
  action?: ReactNode;
}) {
  return (
    <section
      aria-label={label}
      className={`flex flex-col border-[var(--humagen-rule)] border-t py-3 first:border-t-0 first:pt-0 last:pb-0 ${unlessEmpty ? "not-has-[li:not(:empty)]:hidden" : ""}`}
      data-testid="details-section"
      data-section={testId}
    >
      <div className="flex min-h-8 items-center justify-between gap-2">
        <h3 className="font-medium text-aui-fg text-aui-sm">{label}</h3>
        {action}
      </div>
      <ul className="humagen-rows flex flex-col">{children}</ul>
    </section>
  );
}

/**
 * An icon at the end of a row that acts on it, as Stop or Remove. Its glyph
 * ends where the row's words do; on touch it is drawn no wider than the glyph
 * and still takes 44px of the screen (styles.css).
 */
export const rowAction =
  "-mr-2 inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-60 pointer-coarse:mr-0 pointer-coarse:w-4";

/** What a heading's action looks like: an icon at the end of the heading's line. */
const headingAction =
  "-mr-2 inline-flex size-8 shrink-0 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:mr-0 pointer-coarse:w-4";

/** A row's value that is only a code, as a commit: read out with what it is, and named on hover. */
function Named({ what, children }: { what: string; children: string }) {
  return (
    <span title={`${what} ${children}`}>
      <span className="sr-only">{what} </span>
      {children}
    </span>
  );
}

/**
 * The image a session runs in, as the panel names it: the workspace image it
 * chose, or the deployment's default, with the reference it is pinned to (the
 * digest, shortened) when the options say.
 */
export function chosenImage(
  id: string | undefined,
  options: SessionOptions | null | undefined,
): { name: string; pin: string } {
  const all = options?.images ?? [];
  const img =
    all.find((i) => i.id === (id && id !== "default" ? id : "default")) ??
    all.find((i) => i.default);
  if (!img)
    return { name: id && id !== "default" ? id : defaultCopy.sessionSetup.defaultImage, pin: "" };
  const digest = img.digest?.match(/@sha256:([0-9a-f]{12})/)?.[1];
  const repo = img.ref.replace(/@.*$/, "").replace(/:[^/:]+$/, "");
  return {
    name: img.default ? defaultCopy.sessionSetup.defaultImage : img.name,
    pin: digest ? `${repo}@${digest}` : img.ref,
  };
}

/** What a session was set up with before its first message (SettingsMenu.tsx). */
export interface SessionChoice {
  /** The image's id; "default" or none is the deployment's own. */
  image?: string;
  repos?: string[];
}

/** Where the panel's rows lead: a workbench tab, or a tab of the Workspace pane. */
export interface PanelOpen {
  tab: (id: WorkbenchTabId, ref?: string) => void;
  workspace?: (tab: PaneTab) => void;
}

/** The session's sandbox as its API reports it, read again on Try Again. */
export function useSandboxes(thread: string | undefined): {
  boxes: ConversationSandboxes | undefined;
  state: SandboxState;
  retry: () => void;
} {
  const [boxes, setBoxes] = useState<ConversationSandboxes>();
  const [failed, setFailed] = useState(false);
  const [tick, setTick] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick reads it again.
  useEffect(() => {
    if (!thread) return;
    let on = true;
    setFailed(false);
    setBoxes(undefined);
    workspaceFiles
      .sandboxes(thread)
      .then((b) => on && setBoxes(b))
      .catch(() => on && setFailed(true));
    return () => {
      on = false;
    };
  }, [thread, tick]);
  return { boxes, state: sandboxState(boxes, failed), retry: () => setTick((t) => t + 1) };
}

/** Only a state someone may need to act on has a color; every state is a word. */
const stateTone: Partial<Record<SandboxState, string>> = {
  host: "text-aui-warn",
  unreachable: "text-aui-bad",
};

/** Each pull request's facts, read once per page from the GitHub API through the platform. */
function usePulls(pulls: readonly PullRef[]): Record<string, PullFacts | null | undefined> {
  const key = pulls.map(pullKey).join(",");
  const [facts, setFacts] = useState<Record<string, PullFacts | null | undefined>>({});
  // biome-ignore lint/correctness/useExhaustiveDependencies: keyed by the pulls' keys.
  useEffect(() => {
    let on = true;
    for (const p of pulls) {
      const k = pullKey(p);
      api
        .githubPull(p.repo, p.number)
        .then((pull) => on && setFacts((f) => ({ ...f, [k]: pullFacts(pull) })))
        .catch(() => on && setFacts((f) => ({ ...f, [k]: null })));
    }
    return () => {
      on = false;
    };
  }, [key]);
  return facts;
}

/**
 * Environment: where the session runs, in one row that says whether that is a
 * sandbox, then the repositories and branches it works on, its files and what
 * the caller adds. The first row opens to how its tools are isolated, what the
 * image is pinned to and Session Commands. With no sandbox the row is the
 * server's own, since the tools do not run in the image.
 */
export function EnvironmentSection({
  thread,
  pulls,
  facts,
  open,
  chosen,
  children,
}: {
  thread: string | undefined;
  pulls: readonly PullRef[];
  facts: Readonly<Record<string, PullFacts | null | undefined>>;
  open: PanelOpen;
  /** What the session was set up with before its first message. */
  chosen?: SessionChoice;
  /** Rows after Working files: Memory. */
  children?: ReactNode;
}) {
  const { boxes, state, retry } = useSandboxes(thread);
  const fromPulls = reposOf(
    pulls,
    Object.fromEntries(Object.entries(facts).map(([k, v]) => [k, v ?? undefined])),
  );
  // The repositories chosen for the session come first, then those its pull requests name.
  const repos: { repo: string; ref?: string; branches: string[] }[] = [
    ...(chosen?.repos ?? [])
      .map(repoChoice)
      .filter((c) => !fromPulls.some((p) => p.repo === c.repo))
      .map((c) => ({ ...c, branches: [] as string[] })),
    ...fromPulls,
  ];
  const files = boxes?.session.files;
  const options = useSessionOptions();
  const image = chosenImage(chosen?.image, options);
  const runtime = words.imageSub(image.pin, options?.sandbox ?? "");
  const managesImages = !!options?.imageRegistries?.length;
  return (
    <Section label={defaultCopy.details.environment} testId="environment">
      <OpensInPlace
        testId="panel-environment"
        mark={state === "host" ? <ServerIcon size={16} /> : <LayersIcon size={16} />}
        label={
          state === "host"
            ? words.thisServer
            : image.name === defaultCopy.sessionSetup.defaultImage
              ? defaultCopy.sessionSetup.defaultImageValue
              : image.name
        }
        value={
          <span data-state={state} className={stateTone[state]}>
            {words.sandboxState[state]}
          </span>
        }
      >
        <div className="flex flex-col items-start gap-1 text-aui-muted text-aui-xs">
          <p>
            {boxes
              ? boxes.session.isolated
                ? words.isolation.isolated
                : words.isolation.shared
              : state === "loading"
                ? words.isolation.checking
                : words.isolation.unknown}
          </p>
          {state === "none" && <p>{words.sandboxStarts}</p>}
          {runtime && state !== "host" && <p className="break-all">{runtime}</p>}
          {boxes?.session.commands && <p>{defaultCopy.workbenchTerminal.fresh}</p>}
          {(boxes?.session.isolated || boxes?.session.commands) && (
            <button
              type="button"
              className={`-ml-1 ${textAction}`}
              onClick={() => open.tab("terminal")}
            >
              {words.openTerminal}
            </button>
          )}
          {managesImages && state !== "host" && (
            <a
              className={`-ml-1 ${textAction}`}
              href={href({ page: "settings", section: "images" })}
            >
              {words.manageImages}
            </a>
          )}
        </div>
      </OpensInPlace>
      {state === "unreachable" && (
        <li className="flex justify-end px-(--row-x)">
          <button type="button" onClick={retry} className={textAction}>
            {words.retry}
          </button>
        </li>
      )}
      {repos.map((r) => (
        <RepoRows
          key={r.repo}
          repo={r.repo}
          pin={r.ref}
          checkout={checkoutOf(boxes, r.repo)}
          branches={r.branches}
        />
      ))}
      {open.workspace && files !== 0 && state !== "unreachable" && (
        <Row
          testId="panel-files"
          mark={<FolderIcon size={16} />}
          label={words.workingFiles}
          value={
            files === undefined ? (
              words.checking
            ) : (
              <span title={words.bytes(count(boxes?.session.bytes ?? 0))}>
                {defaultCopy.details.files(files)}
              </span>
            )
          }
          onOpen={() => open.workspace?.({ kind: "files" })}
        />
      )}
      {children}
    </Section>
  );
}

/**
 * A repository the session works on, and what its latest run did with it: the
 * commit checked out into the sandbox, or under it why it was not.
 */
function RepoRows({
  repo,
  pin,
  checkout,
  branches,
}: {
  repo: string;
  pin?: string;
  checkout?: RunRepoCheckout;
  branches: string[];
}) {
  const at = checkout?.status === "checked_out" ? checkout.commit : undefined;
  const why = checkout && !at ? words.notCheckedOut(checkout.reason ?? checkout.status) : "";
  return (
    <>
      <Row
        testId="panel-repo"
        mark={<GitHubIcon size={16} />}
        label={words.repo(repo)}
        sub={why && <span title={why}>{why}</span>}
        value={
          at ? (
            <Named what={words.checkedOut}>{at.slice(0, 7)}</Named>
          ) : !checkout && pin ? (
            <Named what={words.pinnedTo}>{pin}</Named>
          ) : undefined
        }
        href={`https://github.com/${repo}`}
      />
      {branches.map((b) => (
        <Row
          key={b}
          testId="panel-branch"
          mark={<BranchMark />}
          label={b}
          href={`https://github.com/${repo}/tree/${encodeURIComponent(b).replace(/%2F/g, "/")}`}
        />
      ))}
    </>
  );
}

/** A branch, drawn as two commits joined. */
function BranchMark() {
  return (
    <svg
      aria-hidden="true"
      focusable="false"
      width={16}
      height={16}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <circle cx="6" cy="6" r="2.5" />
      <circle cx="6" cy="18" r="2.5" />
      <circle cx="18" cy="8" r="2.5" />
      <path d="M6 8.5v7M18 10.5c0 4-6 3.5-10.5 6" />
    </svg>
  );
}

/** Only explicit MCP tool names in visible branches. Never infer a server from a connector. */
function visibleMcpTools(responses: readonly ResponseState[] | undefined) {
  const names = new Set<string>();
  function visit(blocks: ResponseState["content"]) {
    for (const block of blocks) {
      if (block?.type !== "tool" || block.hidden) continue;
      if (block.kind === "tool" && /^mcp__[^_].*__.+/.test(block.name)) names.add(block.name);
      visit(block.content);
    }
  }
  for (const reply of responses ?? []) visit(reply.content);
  return Array.from(names);
}

/**
 * Context: how full the latest call was, in words and on a bar that are always
 * in view, with Compact under it for whoever may post, then whose call it was,
 * what the session has used and the MCP tools it called. The window is one
 * agent's; the session's usage includes delegated work. The platform is told
 * one figure for a call's input, so the bar is not split into what fills it.
 * What was not reported is left out, and the section with it when that is all.
 */
export function ContextSection({
  runs,
  thread,
  responses,
  limits,
}: {
  runs: readonly Run[];
  thread?: string;
  responses?: readonly ResponseState[];
  /** The limits that hold the session, where nothing else on the page shows them (a phone). */
  limits?: ReactNode;
}) {
  const [report, setReport] = useState<ThreadUsage | null>();
  const [attempt, reload] = useState(0);
  const version = JSON.stringify(
    runs.map((r) => [r.id, r.status, r.usage, r.compactions?.length ?? 0]),
  );
  // biome-ignore lint/correctness/useExhaustiveDependencies: refresh when usage changes or the reader retries
  useEffect(() => {
    if (!thread) return;
    let live = true;
    api.threadUsage(thread).then(
      (data) => {
        if (live) setReport(data?.usage && Array.isArray(data.agents) ? data : null);
      },
      () => {
        if (live) setReport(null);
      },
    );
    return () => {
      live = false;
    };
  }, [thread, version, attempt]);
  const fallback = report ? undefined : contextUse(runs);
  const latest = report?.context;
  const visible = [...runs].reverse().find((r) => r.usage?.context);
  const current = latest ?? (report ? undefined : visible?.usage?.context);
  const agent = latest?.agent ?? (!report ? visible?.agent : undefined);
  const tokens = current?.tokens;
  const window = current?.window;
  const percent =
    tokens != null && window && window > 0
      ? Math.min(100, Math.round((100 * tokens) / window))
      : null;
  const total = report?.usage ?? fallback?.total;
  const used = !!total && Object.keys(total).length > 0;
  const tools = visibleMcpTools(responses);
  const models = new Map<string, Set<string>>();
  for (const run of runs) {
    const model = run.usage?.context?.model;
    if (!model) continue;
    const seen = models.get(run.agent) ?? new Set<string>();
    seen.add(model);
    models.set(run.agent, seen);
  }
  // The first read of a session at work; one with no answer yet has nothing to wait for.
  const reading = !!thread && report === undefined && runs.length > 0;
  const told =
    tokens != null ||
    reading ||
    !!report?.compaction ||
    used ||
    tools.length > 0 ||
    report === null;
  if (!told && !limits) return null;
  return (
    <Section label={words.context} testId="context" unlessEmpty={!told}>
      {percent !== null && window && tokens != null ? (
        <li className="px-(--row-x) pt-0.5 pb-2 text-aui-sm" data-testid="panel-context">
          <p className="flex items-baseline justify-between gap-3">
            <span className="text-aui-fg">{words.contextPercent(percent)}</span>
            <span
              className="text-aui-muted tabular-nums"
              title={words.contextUsed(count(tokens), count(window))}
            >
              {words.contextOf(compact(tokens), compact(window))}
            </span>
          </p>
          <span className="mt-1.5 flex [&>*]:w-full">
            <UsageMeter
              size="mini"
              label={words.context}
              spent={tokens}
              limit={window}
              format={count}
              testId="panel-context-meter"
            />
          </span>
        </li>
      ) : tokens != null || reading ? (
        <li
          className="flex min-h-9 items-center px-(--row-x) text-aui-muted text-aui-sm"
          data-testid="panel-context"
        >
          {tokens != null ? words.contextNoWindow(count(tokens)) : words.checking}
        </li>
      ) : null}
      {thread && report?.compaction && (
        <li className="flex flex-col justify-center px-(--row-x) [&>div]:min-h-9 [&>div]:justify-center">
          <SessionCompact
            thread={thread}
            compaction={report.compaction}
            onAsked={(compaction) => setReport((r) => r && { ...r, compaction })}
          />
        </li>
      )}
      {current && agent && (
        <Row
          testId="panel-context-agent"
          mark={<AgentMark name={agent} size={16} />}
          label={<span title={words.contextLatest}>{agentShown(agent)}</span>}
          value={current.model && <span title={current.model}>{current.model}</span>}
        />
      )}
      {used && (
        <OpensInPlace
          testId="panel-context-usage"
          mark={<GaugeIcon size={16} />}
          label={
            report
              ? report.truncated
                ? words.usageTitle.partial
                : words.usageTitle.full
              : words.usageTitle.visible
          }
          value={usedShort(total)}
        >
          <div
            data-testid="panel-context-breakdown"
            className="flex flex-col gap-2 [overflow-wrap:anywhere]"
          >
            <UsageFacts usage={total} />
            {!!report?.agents.length && (
              <div className="flex flex-col">
                <p className="text-aui-muted text-aui-xs">{words.contextByAgent}</p>
                {report.agents.map((a) => (
                  <details key={a.agent} className="group/agent">
                    {/* The console's chevron, not the browser's triangle (DES-096). */}
                    <summary
                      data-agent-usage={a.agent}
                      className="-mx-1 flex min-h-9 cursor-pointer list-none items-center justify-between gap-2 rounded-aui px-1 text-aui-sm hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden"
                    >
                      <span className="min-w-0 truncate">{agentShown(a.agent)}</span>
                      <span className="flex shrink-0 items-center gap-1 text-aui-muted text-aui-xs">
                        {usedShort(a.usage)}
                        <ChevronDownIcon
                          size={12}
                          aria-hidden
                          className="-rotate-90 shrink-0 group-open/agent:rotate-0"
                        />
                      </span>
                    </summary>
                    <div className="pb-2">
                      <UsageFacts
                        usage={a.usage}
                        models={Array.from(models.get(a.agent) ?? []).join(", ")}
                      />
                    </div>
                  </details>
                ))}
                {report.agents.length >= 20 && (
                  <p className="text-aui-muted text-aui-xs">{words.agentsCapped(20)}</p>
                )}
              </div>
            )}
          </div>
        </OpensInPlace>
      )}
      {tools.length > 0 && (
        <OpensInPlace
          testId="panel-context-tools"
          mark={<WrenchIcon size={16} />}
          label={words.contextTools}
          value={count(tools.length)}
        >
          <ul className="flex flex-col gap-1 text-aui-muted text-aui-xs [overflow-wrap:anywhere]">
            {tools.map((name) => (
              <li key={name}>{name}</li>
            ))}
          </ul>
        </OpensInPlace>
      )}
      {report === null && (
        <li className="flex min-h-9 items-center justify-between gap-2 px-(--row-x) text-aui-sm">
          <span className="text-aui-muted">{words.usageUnavailable}</span>
          <button type="button" className={textAction} onClick={() => reload((n) => n + 1)}>
            {words.retry}
          </button>
        </li>
      )}
      {limits && <li>{limits}</li>}
    </Section>
  );
}

/** A row that opens a part of the panel under itself, closed until asked for. */
export function OpensInPlace({
  mark,
  label,
  value,
  testId,
  children,
  flush = false,
}: {
  mark: ReactNode;
  label: ReactNode;
  value?: ReactNode;
  testId?: string;
  children: ReactNode;
  /** What it opens is more rows, which keep the panel's own columns. */
  flush?: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const id = useId();
  return (
    <>
      <Row
        testId={testId}
        mark={mark}
        label={label}
        value={value}
        expanded={expanded}
        controls={id}
        onOpen={() => setExpanded(!expanded)}
      />
      {expanded && (
        <li id={id} className={flush ? "" : "pr-(--row-x) pb-2 pl-[calc(var(--row-x)+1.75rem)]"}>
          {children}
        </li>
      )}
    </>
  );
}

/** What was used in the fewest words: what it cost when every call has a price, else the calls. */
function usedShort(u: ThreadUsage["usage"] | undefined): string | undefined {
  if (u?.cost && !u.unpriced_calls && !u.other_costs?.length) return costWords(u);
  return u?.model_calls != null
    ? words.contextCalls(u.model_calls, count(u.model_calls))
    : undefined;
}

function UsageFacts({ usage: t, models }: { usage: ThreadUsage["usage"]; models?: string }) {
  const r = words.contextRows;
  const rows: [string, string | undefined][] = [
    [r.model, models || undefined],
    [r.prompt, t.prompt_tokens?.toLocaleString()],
    [r.cached, t.cached_prompt_tokens?.toLocaleString()],
    [r.output, t.completion_tokens?.toLocaleString()],
    [r.calls, t.model_calls?.toLocaleString()],
    [r.cost, t.cost || t.other_costs?.length || t.unpriced_calls ? costWords(t) : undefined],
  ];
  return (
    <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-aui-xs">
      {rows.map(
        ([key, value]) =>
          value !== undefined && (
            <div key={key} className="contents">
              <dt className="text-aui-muted">{key}</dt>
              <dd className="text-right tabular-nums">{value}</dd>
            </div>
          ),
      )}
    </dl>
  );
}

/**
 * Where a session is attached, as references that open where they live: the
 * Slack thread it is, then the Slack posts and GitHub issues it made. Pull
 * requests are Changes, not here.
 */
export function attachedTo(origin: Ref | undefined, summary: SessionSummary): Ref[] {
  const out: Ref[] = [];
  if (origin && (origin.kind === "slack" || origin.kind === "github"))
    out.push({ ...origin, label: origin.kind === "slack" ? words.slackThread : origin.label });
  for (const o of summary.outputs) {
    if ((o.kind !== "slack" && o.kind !== "issue") || !o.url) continue;
    if (out.some((r) => r.url === o.url)) continue;
    out.push({ kind: o.kind === "slack" ? "slack" : "github", label: o.title, url: o.url });
  }
  return out;
}

/** How many rows of a list show before Show More. */
export const ROWS_SHOWN = 5;

/** The first rows of a list, and a Show More that shows the rest. */
export function ShowMoreList<T>({
  items,
  children,
  shown = ROWS_SHOWN,
}: {
  items: readonly T[];
  children: (item: T) => ReactNode;
  shown?: number;
}) {
  const [all, setAll] = useState(false);
  return (
    <>
      {(all ? items : items.slice(0, shown)).map(children)}
      {!all && items.length > shown && (
        <li>
          <button
            type="button"
            onClick={() => setAll(true)}
            data-testid="panel-show-more"
            className="inline-flex min-h-9 items-center rounded-aui px-(--row-x) text-aui-muted text-aui-sm hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
          >
            {words.showMore(items.length - shown)}
          </button>
        </li>
      )}
    </>
  );
}

/**
 * Connectors: where the session is attached, then the tools that act as the
 * reader, those this session used first and marked. The ones not connected
 * are one closed row, and the way to manage them is on the heading.
 */
export function ConnectorsSection({
  summary,
  origin,
}: {
  summary: SessionSummary;
  /** Where the session started, when that is a Slack thread or a GitHub item. */
  origin?: Ref;
}) {
  const attached = attachedTo(origin, summary);
  const [list, setList] = useState<ToolCredential[] | null>();
  useEffect(() => {
    let on = true;
    api
      .toolCredentials()
      .then((c) => on && setList(c.providers))
      .catch(() => on && setList(null));
    return () => {
      on = false;
    };
  }, []);
  const used = summary.used.connections.map((c) => c.label);
  const usedHere = (name: string) => used.some((u) => u.toLowerCase() === name.toLowerCase());
  const mine = list ?? [];
  // A connector the session used that is not one of the reader's own, as GitHub through the workspace's app.
  const others = used.filter(
    (u) => !mine.some((c) => c.provider.toLowerCase() === u.toLowerCase()),
  );
  const ready: { name: string; used: boolean }[] = [
    ...others.map((name) => ({ name, used: true })),
    ...mine
      .filter((c) => c.connected || usedHere(c.provider))
      .map((c) => ({ name: c.provider, used: usedHere(c.provider) }))
      .sort((a, b) => Number(b.used) - Number(a.used)),
  ];
  const off = mine.filter((c) => !c.connected && !usedHere(c.provider));
  const none = used.length === 0 && attached.length === 0;
  if (list === undefined && none) return null;
  if (list !== null && list !== undefined && list.length === 0 && none) return null;
  return (
    <Section
      label={words.connectors}
      testId="connectors"
      action={
        <a
          href={href({ page: "connections" })}
          aria-label={words.manageConnectors}
          title={words.manageConnectors}
          className={headingAction}
        >
          <SettingsIcon size={16} />
        </a>
      }
    >
      {attached.length > 0 && (
        <li>
          <ul className="flex flex-col" aria-label={words.attached} data-testid="panel-attached">
            <ShowMoreList items={attached}>
              {(r) => (
                <Row
                  key={r.url ?? r.label}
                  mark={<OriginMark kind={r.kind} size={16} />}
                  label={r.label}
                  href={r.url}
                />
              )}
            </ShowMoreList>
          </ul>
        </li>
      )}
      {list === null && (
        <li className="flex min-h-9 items-center px-(--row-x) text-aui-muted text-aui-sm">
          {words.connectorsFailed}
        </li>
      )}
      <ShowMoreList items={ready}>
        {(c) => (
          <Row
            key={c.name}
            testId="panel-connector"
            mark={<ConnectorMark name={c.name} />}
            label={<span className="capitalize">{c.name}</span>}
            value={c.used ? words.connectorUsed : undefined}
          />
        )}
      </ShowMoreList>
      {off.length > 0 && (
        <OpensInPlace
          testId="panel-connectors-off"
          mark={<PlugIcon size={16} />}
          label={words.connectorsOff(off.length)}
        >
          <ul className="flex flex-col gap-1 text-aui-muted text-aui-sm capitalize">
            {off.map((c) => (
              <li key={c.provider}>{c.provider}</li>
            ))}
          </ul>
        </OpensInPlace>
      )}
    </Section>
  );
}

/** A connector's logo, at the size of the panel's icons. */
function ConnectorMark({ name }: { name: string }) {
  return (
    <span aria-hidden className="inline-flex [&>*]:size-4 [&>span]:text-aui-2xs">
      <ConnectionLogo id={name.toLowerCase()} name={name} />
    </span>
  );
}

/** A session's own memory as the panel holds it: undefined while read, null when it could not be. */
type SessionMemory = { notes: Note[]; canWrite: boolean } | null | undefined;

const textAction =
  "inline-flex min-h-7 pointer-coarse:min-h-11 items-center rounded-aui px-1 text-aui-xs text-aui-muted underline-offset-4 hover:text-aui-fg hover:underline focus-visible:outline-2 focus-visible:outline-aui-accent disabled:opacity-50";

/**
 * Memory, in one row: how much this session keeps for every agent answering
 * in it, and how much waits on the reader. It opens to the notes, then to the
 * memory the session's calls read and wrote. Proposals from the memory agent
 * are sent to no agent until someone approves them. Nobody writes a note
 * here, and a session with none has no row.
 */
export function MemoryRow({
  thread,
  used = [],
  more,
  version = 0,
  onChanged,
}: {
  thread: string | undefined;
  /** The memory the session's calls read or wrote. */
  used?: readonly UsedItem[];
  /** The way to memory kept elsewhere, under the notes. */
  more?: ReactNode;
  /** Goes up when the notes were changed somewhere else, to read them again. */
  version?: number;
  /** Told when a note was decided or removed here. */
  onChanged?: () => void;
}) {
  const [memory, setMemory] = useState<SessionMemory>();
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  // Once something here was decided the row stays, so the last answer does not take it away.
  const [decided, setDecided] = useState(false);
  const [tick, setTick] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and version read it again.
  useEffect(() => {
    if (!thread) return;
    let on = true;
    sessionMemory
      .read(thread)
      .then((m) => on && setMemory({ notes: m.notes, canWrite: m.can_write }))
      .catch(() => on && setMemory(null));
    return () => {
      on = false;
    };
  }, [thread, tick, version]);
  if (!thread || memory === undefined) return null;
  if (memory === null)
    return (
      <li className="flex min-h-9 items-center justify-between gap-2 px-(--row-x) text-aui-sm">
        <span className="text-aui-muted">{words.memoryFailed}</span>
        <button type="button" className={textAction} onClick={() => setTick((t) => t + 1)}>
          {words.retry}
        </button>
      </li>
    );
  const change = async (act: () => Promise<unknown>) => {
    setBusy(true);
    setFailed(false);
    try {
      await act();
      setDecided(true);
      setTick((t) => t + 1);
      onChanged?.();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  // Proposals wait on a decision, so they come first and every one is shown:
  // Show More folds only kept notes, past the first three rows. Each group
  // keeps the order the server gave.
  const notes = [...memory.notes].sort(
    (a, b) => Number(b.status === "pending") - Number(a.status === "pending"),
  );
  const kept = notes.filter((n) => n.status === "approved").length;
  const proposed = notes.filter((n) => n.status === "pending").length;
  if (notes.length === 0 && used.length === 0 && !decided) return null;
  return (
    <OpensInPlace
      testId="panel-memory"
      mark={<BrainIcon size={16} />}
      label={words.memory}
      value={
        notes.length === 0 ? (
          used.length > 0 ? (
            words.connectorUsed
          ) : (
            words.memoryEmpty
          )
        ) : (
          <>
            {kept > 0 && words.memoryCount(kept)}
            {kept > 0 && proposed > 0 && ", "}
            {proposed > 0 &&
              (memory.canWrite ? (
                <span className="text-aui-warn">{words.memoryToReview(proposed)}</span>
              ) : (
                words.memoryProposals(proposed)
              ))}
          </>
        )
      }
    >
      {/* The list stands under the row's words, so its own rows add no edge. */}
      <ul className="flex flex-col [--row-x:0px]" data-testid="panel-memory-notes">
        <ShowMoreList items={notes} shown={Math.max(3, proposed)}>
          {(n) => (
            <WordsRow
              key={n.id}
              data-testid="memory-note"
              data-status={n.status}
              end={
                !memory.canWrite ? (
                  n.status === "pending" && (
                    <span className="text-aui-muted text-aui-xs">{words.memoryProposed}</span>
                  )
                ) : n.status === "pending" ? (
                  <DecisionPair
                    about={n.text}
                    busy={busy}
                    onDecline={() => void change(() => sessionMemory.forget(thread, n.id))}
                    onApprove={() => void change(() => sessionMemory.approve(thread, [n.id]))}
                  />
                ) : (
                  <button
                    type="button"
                    aria-label={words.memoryRemove}
                    title={words.memoryRemove}
                    className={rowAction}
                    disabled={busy}
                    onClick={() => void change(() => sessionMemory.forget(thread, n.id))}
                  >
                    <XIcon size={16} aria-hidden />
                  </button>
                )
              }
            >
              {n.text}
            </WordsRow>
          )}
        </ShowMoreList>
        {used.map((u) => (
          <li
            key={`${u.detail}:${u.label}`}
            data-testid="memory-used"
            className="flex gap-2 py-1 text-aui-muted text-aui-xs"
          >
            {u.detail && <span className="shrink-0">{u.detail}</span>}
            <span className="min-w-0 [overflow-wrap:anywhere]">{u.label}</span>
          </li>
        ))}
        {failed && (
          <li role="alert" className="pt-1 text-aui-bad text-aui-xs">
            {words.memorySaveFailed}
          </li>
        )}
        {more && <li className="pt-1">{more}</li>}
        <li className="sr-only" aria-live="polite">
          {words.memoryCount(kept)}
        </li>
      </ul>
    </OpensInPlace>
  );
}

/** How many pull requests show before Show More. */
export const PULLS_SHOWN = 5;

/**
 * Changes: the files the session wrote, which open the Changes tab, and the
 * pull requests it made or read, each with the lines it adds and removes and
 * how its checks stand. A pull request opens on GitHub.
 */
export function PanelChanges({
  pulls,
  facts,
  local,
  onLocal,
}: {
  pulls: readonly PullRef[];
  facts: Readonly<Record<string, PullFacts | null | undefined>>;
  local: { files: number; additions: number; deletions: number };
  onLocal: () => void;
}) {
  const [all, setAll] = useState(false);
  if (pulls.length === 0 && local.files === 0) return null;
  const shown = all ? pulls : pulls.slice(0, PULLS_SHOWN);
  return (
    <Section label={words.changes} testId="changes">
      {local.files > 0 && (
        <Row
          testId="panel-local-changes"
          mark={<DiffIcon size={16} />}
          label={words.filesChanged(local.files)}
          value={<Counts additions={local.additions} deletions={local.deletions} />}
          onOpen={onLocal}
        />
      )}
      {shown.map((p) => {
        const f = facts[pullKey(p)];
        return (
          <Row
            key={pullKey(p)}
            testId="panel-pull"
            mark={<PullMark state={f?.checks.state} />}
            label={f?.title ?? words.pull(p.repo, p.number)}
            sub={
              <span className="inline-flex items-center gap-2">
                <span>{words.pull(p.repo, p.number)}</span>
                {f && <Counts additions={f.additions} deletions={f.deletions} />}
              </span>
            }
            value={<ChecksWords facts={f} />}
            href={p.url}
          />
        );
      })}
      {!all && pulls.length > PULLS_SHOWN && (
        <li>
          <button
            type="button"
            onClick={() => setAll(true)}
            className="inline-flex min-h-9 items-center rounded-aui px-(--row-x) text-aui-muted text-aui-sm hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
          >
            {words.showMore(pulls.length - PULLS_SHOWN)}
          </button>
        </li>
      )}
    </Section>
  );
}

function Counts({ additions, deletions }: { additions: number; deletions: number }) {
  return (
    <span className="inline-flex gap-1 tabular-nums">
      <span className="text-aui-ok">+{count(additions)}</span>
      <span className="text-aui-bad">−{count(deletions)}</span>
    </span>
  );
}

function ChecksWords({ facts }: { facts: PullFacts | null | undefined }) {
  if (facts === undefined) return null;
  if (facts === null) return <span data-checks="unknown">{words.ci.unknown}</span>;
  const c = facts.checks;
  return (
    <span
      data-checks={c.state}
      className={
        c.state === "failing" ? "text-aui-bad" : c.state === "passing" ? "text-aui-ok" : ""
      }
    >
      {c.state === "failing" ? words.ci.failing(c.failing) : words.ci[c.state]}
    </span>
  );
}

function PullMark({ state }: { state: PullFacts["checks"]["state"] | undefined }) {
  return (
    <span
      className={state === "failing" ? "text-aui-bad" : state === "passing" ? "text-aui-ok" : ""}
    >
      <GitHubIcon size={16} />
    </span>
  );
}

/**
 * The session's sections: where it runs, how full it is, what it may reach and
 * what it keeps at in the background, then what it changed and made. Expanded,
 * the second group stands beside the first.
 */
export function SessionSections({
  thread,
  runs,
  responses,
  summary,
  open,
  background,
  outputs,
  agents,
  kept,
  children,
  chosen,
  origin,
  context = true,
}: {
  /** Environment's last rows, Memory and Instructions. Without it, Memory alone. */
  kept?: ReactNode;
  chosen?: SessionChoice;
  thread: string | undefined;
  runs: readonly Run[];
  responses: readonly ResponseState[] | undefined;
  summary: SessionSummary;
  open: PanelOpen;
  /** The session's background tasks, drawn after Connectors. */
  background?: ReactNode;
  /** Details' own Outputs section, drawn after Changes. */
  outputs?: ReactNode;
  /** Who coordinates and the agents called, drawn after Outputs. */
  agents?: ReactNode;
  /** What follows Agents. */
  children?: ReactNode;
  /** Where the session started, when that is a Slack thread or a GitHub item. */
  origin?: Ref;
  /** False where Context is drawn already, at the top of a phone's Details. */
  context?: boolean;
}) {
  const pulls = pullsOf(summary);
  const facts = usePulls(pulls);
  return (
    <div className="@container">
      <div className="grid min-w-0 @min-[42rem]:grid-cols-2 @min-[42rem]:gap-x-8">
        <div className="flex min-w-0 flex-col pb-3">
          <EnvironmentSection
            thread={thread}
            pulls={pulls}
            facts={facts}
            open={open}
            chosen={chosen}
          >
            {kept ?? <MemoryRow key={thread} thread={thread} used={summary.used.memory} />}
          </EnvironmentSection>
          {context && (
            <ContextSection key={thread} runs={runs} thread={thread} responses={responses} />
          )}
          <ConnectorsSection summary={summary} origin={origin} />
          {background}
        </div>
        <div className="flex min-w-0 flex-col border-[var(--humagen-rule)] border-t pt-3 empty:hidden @min-[42rem]:border-t-0 @min-[42rem]:pt-0">
          <PanelChanges
            pulls={pulls}
            facts={facts}
            local={localChanges(responses)}
            onLocal={() => open.tab("changes")}
          />
          {outputs}
          {agents}
          {children}
        </div>
      </div>
    </div>
  );
}
