import { defaultCopy } from "@humagen/components";
import { MaximizeIcon, MinimizeIcon } from "@humagen/renderweb";
import { Inspector } from "@humagen/web";
import { type ReactNode, useId } from "react";
import type { Run } from "./adapter.ts";
import { useHumanActivity } from "./humanActivity.tsx";
import { LazyFrame } from "./lazy.tsx";
import { PaneStrip } from "./PaneStrip.tsx";
import type { PaneTab } from "./pane.ts";
import type { TraceLoader } from "./responseSource.ts";
import type { ConversationView } from "./route.ts";
import { useSessionSummary } from "./SessionPanel.tsx";
import type { SavedFile } from "./sessionSummary.ts";
import type { Reference as Ref } from "./trace.ts";
import { SkeletonRows } from "./ui.tsx";
import {
  activeBench,
  openBench,
  WORKBENCH_TABS,
  type WorkbenchSession,
  type WorkbenchTab,
  workbenchTabs,
} from "./workbench.ts";

const words = defaultCopy.workbench;

/**
 * The session's workbench: the pane Details opens, as tabs. Details is the
 * first tab and the pane's own address; each other tab is `?bench=`, with
 * what it has selected in `?benchRef=`. The strip is the pane's own
 * (PaneStrip.tsx), and goes on to the Workspace's sections.
 *
 * Docked, every tab, Details included, has the one width a session's pane
 * has (the Workspace's too), so switching tabs moves neither the pane nor the
 * conversation beside it: it is taken from the room the sidebar leaves
 * (styles.css, `--session-pane`). The pane can fill the page (`?full=1`).
 * Under 1024px it is the Inspector's sheet with the same tabs, over the
 * conversation: there `wide` still sizes it, Details reading in 24rem and
 * any other tab taking 44rem, as a terminal or a browser needs the room.
 */
export function SessionWorkbench({
  runs,
  thread,
  uploads,
  origin,
  canPost = false,
  view,
  onView,
  leaving,
  onClose,
  onOpenFile,
  onOpenWorkspace,
  chosen,
  limits,
  active: working,
  specialists,
  coordinator,
  places,
  onAsk,
  loader,
  files,
  tabs = WORKBENCH_TABS,
}: {
  runs: Run[];
  thread: string;
  uploads?: string[];
  origin?: Ref;
  /** Whether the reader may post here. */
  canPost?: boolean;
  /** The conversation's view: the open tab and its selection are read from it. */
  view: ConversationView;
  /** Shows a view of this pane: another tab, a selection, the pane filling the page. */
  onView: (view: ConversationView) => void;
  leaving?: boolean;
  onClose: () => void;
  onOpenFile?: (artifactId: string) => void;
  /** Opens a tab of the Workspace pane. */
  onOpenWorkspace?: (tab: PaneTab) => void;
  /** What the session was set up with before its first message. */
  chosen?: { image?: string; repos?: string[] };
  limits?: ReactNode;
  /** The agents that have not finished, for Details. */
  active?: ReactNode;
  specialists?: readonly { id: string; agent: string }[];
  /** Who coordinates the session, from the session's view. */
  coordinator?: { agent: string; from: string };
  /** The workspace, then each project down to the session's own. */
  places?: readonly { name: string; title: string }[];
  /** Puts words in the composer for the reader to send. */
  onAsk?: (text: string) => void;
  loader?: TraceLoader;
  files?: (thread: string) => Promise<{ files: SavedFile[]; sandbox?: string }>;
  /** The registry, for a test to stand in for. */
  tabs?: readonly WorkbenchTab[];
}) {
  const { responses, guidance, summary } = useSessionSummary({
    runs,
    thread,
    uploads,
    loader,
    files,
  });
  const { record } = useHumanActivity(thread);
  const panel = useId();
  const session: WorkbenchSession = {
    thread,
    runs,
    responses,
    guidance,
    summary,
    canPost,
    isSession: !!chosen,
  };
  const shown = workbenchTabs(session, view.bench, tabs);
  const active = activeBench(view, shown);
  if (!active) return null;
  const expanded = !!view.expanded;
  const View = active.view;
  const body = active.fill ? "flex min-h-0 min-w-0 flex-1 flex-col" : "min-w-0";
  const content = (
    <LazyFrame bare resetKey={active.id} fallback={<SkeletonRows count={4} />}>
      <View
        {...session}
        origin={origin}
        selection={view.bench === active.id ? view.benchRef : undefined}
        onSelection={(ref) => onView(openBench(view, active.id, ref))}
        openTab={(id, ref) => onView(openBench(view, id, ref))}
        openFile={onOpenFile}
        openWorkspace={onOpenWorkspace}
        chosen={chosen}
        limits={limits}
        active={working}
        specialists={specialists}
        coordinator={coordinator}
        places={places}
        record={record}
        ask={canPost ? onAsk : undefined}
        expanded={expanded}
      />
    </LazyFrame>
  );
  return (
    <Inspector
      open={!leaving}
      title={active.label}
      onClose={onClose}
      // Only the sheet under 1024px reads this; docked, every tab has one width.
      wide={active.id !== "details"}
      expanded={expanded}
      fill={!!active.fill}
      actions={
        // Below the dock's breakpoint the pane is a sheet that already has the screen.
        <button
          type="button"
          aria-label={expanded ? words.collapse : words.expand}
          title={expanded ? words.collapse : words.expand}
          aria-pressed={expanded}
          onClick={() =>
            onView({
              ...openBench(view, active.id, view.benchRef),
              expanded: !expanded || undefined,
            })
          }
          className="inline-flex size-9 items-center justify-center rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent aria-pressed:text-aui-fg max-lg:hidden"
        >
          {expanded ? <MinimizeIcon size={16} /> : <MaximizeIcon size={16} />}
        </button>
      }
      tabs={
        <PaneStrip
          current={active}
          computer={shown.find((tab) => tab.id === "computers")?.label}
          view={view}
          onView={onView}
          panel={panel}
        />
      }
    >
      <div
        id={panel}
        role="tabpanel"
        aria-labelledby={`${panel}-${active.id}`}
        data-testid="workbench-tab"
        data-bench={active.id}
        className={body}
      >
        {content}
      </div>
    </Inspector>
  );
}
