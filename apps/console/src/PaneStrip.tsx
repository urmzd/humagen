import { defaultCopy } from "@humagen/components";
import {
  BrainIcon,
  CircleIcon,
  DiffIcon,
  FileIcon,
  FolderIcon,
  ForkIcon,
  LayersIcon,
  PlusIcon,
  StickyNoteIcon,
} from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import type { ComponentType } from "react";
import { openPane, type PaneKind } from "./pane.ts";
import type { ConversationView, WorkbenchTabId } from "./route.ts";
import { StripEdges, stripFrame } from "./StripEdges.tsx";
import { moveChoice, tabItem, tabStrip, useStrip } from "./ui.tsx";
import { openBench, WORKBENCH_TABS } from "./workbench.ts";

const words = defaultCopy.workbench;

export const PANE_ICONS: Record<PaneKind, ComponentType<{ size?: number }>> = {
  sandboxes: FolderIcon,
  sandbox: FolderIcon,
  files: FileIcon,
  file: FileIcon,
  scratchpads: StickyNoteIcon,
  scratchpad: StickyNoteIcon,
  memories: BrainIcon,
  memory: BrainIcon,
  artifacts: LayersIcon,
  artifact: LayersIcon,
  issue: CircleIcon,
  pull: ForkIcon,
  review: DiffIcon,
};

/** A tab of the strip: one of the workbench's, or a section of the Workspace. */
export interface StripTab {
  id: WorkbenchTabId | PaneKind;
  label: string;
  icon: ComponentType<{ size?: number }>;
}

const benchTab = (id: WorkbenchTabId): StripTab => {
  const tab = WORKBENCH_TABS.find((t) => t.id === id);
  return { id, label: words.tab[id], icon: tab?.icon ?? FileIcon };
};
export const sectionTab = (kind: PaneKind): StripTab => ({
  id: kind,
  label: defaultCopy.workspace.pane.kind[kind],
  icon: PANE_ICONS[kind],
});

const isBench = (id: StripTab["id"]): id is WorkbenchTabId => Object.hasOwn(words.tab, id);

/** The view with the pane on one of the strip's tabs, filling the page if it did. */
export function openStripTab(view: ConversationView, id: StripTab["id"]): ConversationView {
  return isBench(id) ? openBench(view, id) : openPane(view, { kind: id });
}

/** The tabs that are always there, in order. The session's menu lists them too. */
export const stripTabs = (computer?: string): StripTab[] => [
  benchTab("details"),
  sectionTab("files"),
  benchTab("changes"),
  sectionTab("artifacts"),
  ...(computer ? [{ ...benchTab("computers"), label: computer }] : []),
];

/**
 * The one strip a session's pane has, whatever it shows (DES-188): Details,
 * Files, Changes, Artifacts and the computer, always in that order, so a tab
 * stays where it was. Anything else that is open (a scratchpad, a pull
 * request, the session's commands) is a tab after them while it is open, and
 * New Tab lists all there is.
 */
export function PaneStrip({
  current,
  computer,
  view,
  onView,
  panel,
}: {
  current: StripTab;
  /** What the computer's tab is called; absent where the reader has none here. */
  computer?: string;
  view: ConversationView;
  onView: (view: ConversationView) => void;
  /** The element the tabs show. */
  panel: string;
}) {
  const strip = useStrip<HTMLDivElement>(current.id);
  const always = stripTabs(computer);
  const tabs = always.some((tab) => tab.id === current.id) ? always : [...always, current];
  return (
    <>
      <div className={`${stripFrame} flex min-w-0 self-stretch`} data-testid="pane-tabs">
        <div
          ref={strip}
          role="tablist"
          aria-label={words.tabs}
          className={`${tabStrip} humagen-pane-strip`}
        >
          {tabs.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              id={`${panel}-${tab.id}`}
              aria-selected={tab.id === current.id}
              aria-controls={tab.id === current.id ? panel : undefined}
              data-pane-tab={tab.id}
              onKeyDown={moveChoice}
              onClick={() => onView(openStripTab(view, tab.id))}
              className={tabItem}
            >
              <span className="inline-flex" aria-hidden>
                <tab.icon size={14} />
              </span>
              {tab.label}
            </button>
          ))}
        </div>
        <StripEdges strip={strip} />
      </div>
      {current.id !== "new" && (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={words.tab.new}
          title={words.tab.new}
          data-pane-tab="new"
          onClick={() => onView(openBench(view, "new"))}
          className="my-auto shrink-0 text-aui-muted pointer-coarse:size-11"
        >
          <PlusIcon size={16} />
        </Button>
      )}
    </>
  );
}
