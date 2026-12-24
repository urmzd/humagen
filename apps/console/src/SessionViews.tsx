import { defaultCopy } from "@humagen/components";
import {
  CheckIcon,
  DiffIcon,
  EllipsisVerticalIcon,
  FolderIcon,
  LayersIcon,
  MonitorIcon,
  PanelRightIcon,
  ZapIcon,
} from "@humagen/renderweb";
import {
  type ComponentProps,
  type ComponentType,
  createContext,
  type ReactNode,
  useContext,
} from "react";
import type { SessionProgress } from "./ActiveRuns.tsx";
import { menuRow, Popover } from "./ui.tsx";

const words = defaultCopy.sessionPanel;

/**
 * What can be done from a session's header that is not a control of its own:
 * a row of ⋮, after the views. The header keeps its title and two controls
 * at every width (DES-096).
 */
export interface FoldedControl {
  id: string;
  label: string;
  icon: ComponentType<{ size?: number }>;
  onSelect: () => void;
  /** Keep this row out of the menu on desktop, where the header draws it. */
  phoneOnly?: boolean;
}

/** The rows ⋮ lists after the views. */
export const HeaderMenu = createContext<readonly FoldedControl[]>([]);

/**
 * What else the header holds, the open alerts while there are some, drawn
 * after Details and before ⋮: the overflow menu is the last control in its
 * row, on screen and for a keyboard alike (DES-176).
 */
export const BeforeOverflow = createContext<ReactNode>(null);

/**
 * A view of the session a person can open from its header: the panel
 * (Details), a workbench tab, a tab of the Workspace pane, the session's
 * or the background work it carries.
 */
export type SessionView =
  | "details"
  | "changes"
  | "files"
  | "computers"
  | "artifacts"
  | "background";

type Icon = ComponentType<{ size?: number }>;

const icon: Record<Exclude<SessionView, "details">, Icon> = {
  changes: DiffIcon,
  files: FolderIcon,
  computers: MonitorIcon,
  artifacts: LayersIcon,
  background: ZapIcon,
};

/** The views ⋮ lists, in order. Details is the header's own control. */
export const MENU_VIEWS = ["files", "changes", "computers", "artifacts", "background"] as const;
/** The views that are tabs of the workbench, which Details stands for. */
const WORKBENCH_VIEWS: readonly SessionView[] = ["details", "computers", "changes"];

const focus =
  "rounded-aui text-aui-muted hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-aui-accent aria-pressed:bg-aui-hover aria-pressed:text-aui-fg";
const headerIcon = `inline-flex size-9 shrink-0 pointer-coarse:size-11 items-center justify-center ${focus}`;

/**
 * Opens a session's Details, and counts the agents that have not finished
 * (DES-097): amber while one waits on the reader, which it also says, and
 * the accent while they work.
 */
export function DetailsButton({
  progress,
  mark,
  ...rest
}: {
  progress?: SessionProgress;
  mark?: ReactNode;
} & Pick<ComponentProps<"button">, "aria-pressed" | "aria-expanded" | "onClick">) {
  const open = progress?.open ?? 0;
  const label = defaultCopy.details.open(open, progress?.waiting);
  const tone = progress?.waiting ? "text-aui-warn" : progress?.working ? "text-aui-accent" : "";
  return (
    <button
      type="button"
      data-session-details
      data-working={progress?.working ? "" : undefined}
      data-waiting={progress?.waiting ? "" : undefined}
      className={`${headerIcon} gap-0.5 ${tone}`}
      aria-label={label}
      title={label}
      {...rest}
    >
      {mark ?? <PanelRightIcon size={18} />}
      {open > 0 && <span className="text-aui-xs tabular-nums">{open}</span>}
    </button>
  );
}

/**
 * The header's controls, the same at every width: Details, then the open
 * alerts while there are some, then ⋮ with every other view and People.
 * Details stands for the whole workbench, so it is pressed while any of its
 * tabs is open (the pane's own strip shows which and switches them) and
 * pressing it closes the pane. A view open with no control of its own here,
 * such as the Workspace's Files or its Artifacts, is held by More Views: it
 * reads pressed and is named for it ("More Views: Artifacts"), and its row in
 * the menu is marked current, as on a phone in the session's menu.
 */
export function SessionViews({
  active,
  progress,
  onOpen,
  onClose,
  hidden = [],
  phoneMenu,
  mark,
}: {
  /** What Details shows in place of its glyph: how full the session is, on a phone. */
  mark?: ReactNode;
  phoneMenu?: (views: (close: () => void) => ReactNode) => ReactNode;
  /** The view open beside the thread, if one of these is. */
  active?: SessionView;
  /** The agents that have not finished, counted on Details. */
  progress?: SessionProgress;
  onOpen: (view: SessionView) => void;
  onClose: () => void;
  /** Views the reader cannot use here, left out. */
  hidden?: readonly SessionView[];
}) {
  const shows = (v: SessionView) => !hidden.includes(v);
  const more = useContext(HeaderMenu);
  const before = useContext(BeforeOverflow);
  const detailsOn = !!active && WORKBENCH_VIEWS.includes(active);
  // The view open that Details does not stand for: More Views holds it.
  const held = active && active !== "details" && shows(active) && !detailsOn ? active : undefined;
  const viewRows = (close: () => void) => (
    <>
      {MENU_VIEWS.filter(shows).map((v) => {
        const Mark = icon[v];
        const body = (
          <>
            <Mark size={16} />
            <span className="flex min-w-0 flex-1 flex-col">
              <span>{words.view[v]}</span>
            </span>
            {v === held && <CheckIcon size={16} aria-hidden className="shrink-0" />}
          </>
        );
        const cls = menuRow();
        return (
          <button
            key={v}
            type="button"
            role="menuitem"
            data-session-view={v}
            className={cls}
            aria-current={v === held ? "true" : undefined}
            onClick={() => {
              close();
              onOpen(v);
            }}
          >
            {body}
          </button>
        );
      })}
      {more.map((f) => (
        <button
          key={f.id}
          type="button"
          role="menuitem"
          data-folded-control={f.id}
          className={`${menuRow()} ${f.phoneOnly ? "md:hidden" : ""}`}
          onClick={() => {
            close();
            f.onSelect();
          }}
        >
          <f.icon size={16} />
          <span className="min-w-0 flex-1">{f.label}</span>
        </button>
      ))}
    </>
  );
  return (
    // biome-ignore lint/a11y/useSemanticElements: a fieldset would restyle the header; the group names the controls
    <div
      data-session-switcher
      role="group"
      aria-label={words.views}
      className="relative flex items-center gap-0.5"
    >
      <DetailsButton
        mark={mark}
        progress={progress}
        aria-pressed={detailsOn}
        onClick={() => (detailsOn ? onClose() : onOpen("details"))}
      />
      {before}
      {phoneMenu ? (
        phoneMenu(viewRows)
      ) : (
        <Popover
          // Named and drawn pressed for the view it holds, as that view's own control would be.
          label={held ? `${words.more}: ${words.view[held]}` : words.more}
          popup="menu"
          align="right"
          narrow
          className={`${headerIcon} ${held ? "bg-aui-hover text-aui-fg" : ""}`}
          button={<EllipsisVerticalIcon size={18} />}
        >
          {(close) => (
            <div role="menu" aria-label={words.more} className="flex min-w-52 flex-col">
              {viewRows(close)}
            </div>
          )}
        </Popover>
      )}
    </div>
  );
}
