import { defaultCopy } from "@humagen/components";
import {
  BrainIcon,
  CalendarIcon,
  CheckCircleIcon,
  CircleIcon,
  DatabaseIcon,
  ExternalLinkIcon,
  FileIcon,
  FolderIcon,
  FolderPlusIcon,
  LayersIcon,
  PinIcon,
  ScrollTextIcon,
  SlackIcon,
  UserIcon,
  UsersIcon,
  XIcon,
} from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import {
  ComposerDock,
  DecisionPair,
  Drawer,
  DrawerFooter,
  type MarkState,
  StateMark,
  useComposerDock,
  WordsRow,
} from "@humagen/web";
import {
  type FormEvent,
  type MouseEvent,
  type ReactNode,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  ApiError,
  api,
  type Channel,
  type Client,
  type CorpusBrief,
  coworking,
  type Note,
  type ProjectAccount,
  type ProjectAction,
  type ProjectCorpora,
  type ProjectDetail,
  type ProjectKind,
  type ProjectMembers,
  type ProjectView,
  type ProjectVisibility,
  type Revision,
  type ScheduleView,
} from "./api.ts";
import { FilterSelect, follow, itemGrid, Tag } from "./cards.tsx";
import { needsYou } from "./conversationList.ts";
import { inWords } from "./cron.ts";
import { DataTable } from "./DataTable.tsx";
import { age } from "./format.ts";
import { NewProjectForm } from "./NewProject.tsx";
import { ProjectActionItems } from "./ProjectActionItems.tsx";
import { PostUpdate, ProjectHistory, ProjectPeople } from "./ProjectTabs.tsx";
import {
  cardsOf,
  groupWord,
  isPrivate,
  kindsOf,
  lastActive,
  titleOf,
  updateOf,
  visibilityOf,
} from "./projects.ts";
import { href, type ProjectSort } from "./route.ts";
import { ScheduleForm } from "./Schedules.tsx";
import { rowAction } from "./SessionSections.tsx";
import { type SchedulePreset, scheduleList } from "./schedulePresets.ts";
import { type AgentSessionSummary, isRootSession, sessionCenter } from "./sessionCenter.ts";
import { slackChannel, slackRef } from "./slack-ref.ts";
import {
  ago,
  barHeader,
  button,
  Confirm,
  Empty,
  FlashNote,
  field,
  InBar,
  Label,
  MoreMenu,
  Page,
  type PageAction,
  Problem,
  pageLede,
  pageTitle,
  primary,
  rows,
  SearchField,
  SkeletonRows,
  textAction,
  useFlash,
} from "./ui.tsx";

const words = defaultCopy.projects;
const here = words.page;
const fail = (set: (m: string) => void, fallback: string) => (e: unknown) =>
  set(e instanceof ApiError ? e.message : fallback);

/** A plain link: a plain click goes there in place, a modified one opens a new tab. */
function Go({
  to,
  onGo,
  className,
  children,
}: {
  to: string;
  onGo: () => void;
  className?: string;
  children: ReactNode;
}) {
  const go = (e: MouseEvent<HTMLAnchorElement>) => {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onGo();
  };
  return (
    <a href={to} onClick={go} className={className}>
      {children}
    </a>
  );
}

const projectHref = (name: string) => href({ page: "project", name });

/**
 * Every project the reader has, as a grid of cards: sub-projects too, none
 * nested, and not the workspace itself. Pinned ones come first. A search, a
 * sort and, only when the workspace defines kinds of its own, a kind filter
 * narrow it. A project is opened from here, and made from here in a sheet.
 */
export function ProjectsPage({
  projects,
  root,
  q = "",
  kind,
  sort,
  onFilter,
  canCreate,
  canGovern,
  me,
  pinned = [],
  onPin,
  onOpen,
  onCreated,
}: {
  /** Null while they load. */
  projects: ProjectView[] | null;
  /** The workspace's own view, when it has been read: its kinds decide whether the kind filter shows. */
  root: ProjectView | null;
  q?: string;
  kind?: ProjectKind;
  /** Last activity when absent. */
  sort?: ProjectSort;
  onFilter: (next: { q: string; kind?: ProjectKind; sort?: ProjectSort }) => void;
  canCreate: boolean;
  /** May make company-wide projects, offered only among the workspace's kinds. */
  canGovern: boolean;
  /** The signed-in subject. With one, New Project offers Private first, and the server makes them its owner. */
  me: string;
  /** The names of the projects the reader pinned. */
  pinned?: readonly string[];
  onPin?: (project: string, pinned: boolean) => Promise<void>;
  onOpen: (name: string) => void;
  onCreated: (project: ProjectView) => void;
}) {
  const [creating, setCreating] = useState(false);
  const opener = useRef<HTMLElement | null>(null);
  const kinds = root?.kinds ?? [];
  // Kinds are the workspace's to name: without its own, there is nothing to filter by.
  const narrowed = kinds.length > 0 ? kind : undefined;
  const listed = projects?.filter((p) => p.name !== "") ?? null;
  const cards = listed
    ? cardsOf(listed, { q, kind: narrowed, sort: sort ?? "activity", pinned })
    : null;
  const empty = listed?.length === 0;
  const set = (next: { q?: string; kind?: ProjectKind; sort?: ProjectSort }) =>
    onFilter({ q, kind: narrowed, sort, ...next });
  const shownKinds = kindsOf(kinds, listed ?? []).filter(
    (k) => k === narrowed || listed?.some((p) => p.kind === k),
  );
  const create = canCreate && (
    <button
      type="button"
      className={primary}
      onClick={(e) => {
        opener.current = e.currentTarget;
        setCreating(true);
      }}
    >
      <FolderPlusIcon size={16} /> {words.newProject}
    </button>
  );

  return (
    <Page title={words.title} actions={empty ? undefined : create || undefined}>
      {!empty && (
        <div className="flex flex-wrap items-center gap-2">
          <SearchField
            label={words.search}
            value={q}
            onChange={(next) => set({ q: next })}
            className="w-full min-w-0 sm:w-auto sm:max-w-sm sm:flex-1"
          />
          <div className="flex min-w-0 flex-wrap items-center gap-2 sm:ml-auto">
            {kinds.length > 0 && (
              <FilterSelect
                label={words.kindFilter}
                value={narrowed ?? ""}
                options={[
                  { value: "", label: words.anyKind },
                  ...shownKinds.map((k) => ({ value: k, label: groupWord(k, kinds) })),
                ]}
                onChange={(next) => set({ kind: next || undefined })}
              />
            )}
            <span aria-hidden className="text-aui-xs text-aui-muted">
              {words.sort.label}
            </span>
            <FilterSelect<ProjectSort>
              label={words.sort.label}
              value={sort ?? ""}
              options={[
                { value: "", label: words.sort.activity },
                { value: "name", label: words.sort.name },
                { value: "created", label: words.sort.created },
              ]}
              onChange={(next) => set({ sort: next || undefined })}
            />
          </div>
        </div>
      )}
      {cards === null ? (
        <output data-testid="skeleton" className={`aui-skeleton-delay ${grid}`}>
          <span className="sr-only">{words.loading}</span>
          {LOADING_CARDS.map((k) => (
            <span key={k} aria-hidden className="aui-skeleton block h-32 rounded-aui-lg" />
          ))}
        </output>
      ) : empty ? (
        <Empty title={words.empty} action={create}>
          Projects group sessions, files and instructions for a team.
        </Empty>
      ) : cards.length === 0 ? (
        <Empty
          title={words.noMatch}
          action={
            <button
              type="button"
              className={button}
              onClick={() => set({ q: "", kind: undefined })}
            >
              Clear Filters
            </button>
          }
        />
      ) : (
        <DataTable
          label={words.title}
          rows={cards}
          rowKey={(p) => p.name}
          columns={[
            {
              name: "Project",
              cell: (p) => (
                <span className="flex min-w-0 items-center gap-3">
                  {pinned.includes(p.name) ? (
                    <span role="img" aria-label={words.pinned} className="inline-flex shrink-0">
                      <PinIcon size={14} fill="currentColor" />
                    </span>
                  ) : (
                    <FolderIcon size={16} className="shrink-0 text-aui-muted" />
                  )}
                  <span className="truncate">{titleOf(p)}</span>
                  {/* A personal project is always its owner's alone, so it does not say so. */}
                  {isPrivate(p) && !p.personal_owner && <Tag>{words.private}</Tag>}
                </span>
              ),
            },
            {
              name: "Updated",
              // A phone says it in the fewest characters, so the name keeps its width.
              cell: (p) => (
                <span className="inline-flex items-center gap-2">
                  <StandingDot project={p} />
                  <time dateTime={lastActive(p)} title={ago(lastActive(p))}>
                    <span className="sm:hidden">{age(lastActive(p))}</span>
                    <span className="max-sm:hidden">{ago(lastActive(p))}</span>
                  </time>
                </span>
              ),
            },
          ]}
          link={(p) => ({ href: projectHref(p.name), onOpen: () => onOpen(p.name) })}
          control={
            onPin
              ? (p) => <ProjectMenu project={p} pinned={pinned.includes(p.name)} onPin={onPin} />
              : undefined
          }
          controlLabel="More"
        />
      )}
      <Drawer
        open={creating}
        onClose={() => setCreating(false)}
        returnFocus={opener}
        title={words.form.heading}
      >
        <NewProjectForm
          canPrivate={!!me}
          kinds={kinds}
          canGovern={canGovern}
          onCancel={() => setCreating(false)}
          onCreated={(p) => {
            setCreating(false);
            onCreated(p);
          }}
        />
      </Drawer>
    </Page>
  );
}

/** The cards' grid: as many 20rem columns as fit, one on a phone. */
const grid = itemGrid;
/** The cards that stand in for the grid while it loads. */
const LOADING_CARDS = ["a", "b", "c", "d", "e", "f"];

/**
 * How a project stands, as one still dot before when it last changed: the
 * accent while runs are in flight, else the unread color while something
 * waits unread for the reader, else nothing. Its word is its title, and is
 * said to assistive technology.
 */
function StandingDot({ project: p }: { project: ProjectView }) {
  const state = p.active > 0 ? "working" : p.unread > 0 ? "unread" : null;
  if (!state) return null;
  const said = here.standing.dot[state];
  return (
    <span data-standing={state} title={said} className="inline-flex shrink-0 items-center">
      <span
        aria-hidden
        className={`size-2 rounded-full ${state === "working" ? "bg-aui-accent" : "bg-[var(--humagen-unread)]"}`}
      />
      <span className="sr-only">{said}</span>
    </span>
  );
}

/**
 * How a project stands, in words for its page: what runs now, what waits
 * unread, how many sessions it holds and how many projects sit below it.
 * Each is left out at zero, so a new project says nothing.
 */
function standingOf(p: ProjectView): string[] {
  return [
    p.active > 0 ? here.standing.running(p.active) : "",
    p.unread > 0 ? here.standing.unread(p.unread) : "",
    p.conversations > 0 ? here.standing.sessions(p.conversations) : "",
    p.children > 0 ? here.standing.subProjects(p.children) : "",
  ].filter(Boolean);
}

/** A project's ⋯ menu: Pin or Unpin, with a note when that fails. */
function ProjectMenu({
  project,
  pinned,
  onPin,
}: {
  project: ProjectView;
  pinned: boolean;
  onPin: (project: string, pinned: boolean) => Promise<void>;
}) {
  const { flash, say, clear } = useFlash();
  const pin = () => {
    clear();
    onPin(project.name, !pinned).catch(() =>
      say(pinned ? defaultCopy.pins.unpinFailed : defaultCopy.pins.pinFailed, true),
    );
  };
  return (
    <span className="relative inline-flex">
      <MoreMenu
        label={`More for ${titleOf(project)}`}
        items={[
          {
            label: pinned ? defaultCopy.pins.unpinProject : defaultCopy.pins.pinProject,
            onSelect: pin,
          },
        ]}
      />
      <FlashNote flash={flash} align="right" />
    </span>
  );
}

/** A project's title, description and, for an account, its customer, changed as a whole. */
function EditProject({
  project,
  onSaved,
  onCancel,
}: {
  project: ProjectView;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const [title, setTitle] = useState(project.title ?? "");
  const [description, setDescription] = useState(project.description ?? "");
  const [account, setAccount] = useState<ProjectAccount>(project.account ?? {});
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setProblem(null);
    api
      .updateProject(
        project.name,
        updateOf(project, {
          title,
          description,
          ...(project.kind === "account" ? { account } : {}),
        }),
      )
      .then(onSaved)
      .catch((err: unknown) => {
        fail(setProblem, words.failed.save)(err);
        if (err instanceof ApiError && err.status === 409) onSaved();
      })
      .finally(() => setSaving(false));
  };
  return (
    <form onSubmit={save} aria-label={words.editProject} className="flex min-w-0 flex-col gap-4">
      <div className="flex min-w-0 flex-col gap-4">
        <Label text={words.form.title} hint={words.form.titleHint}>
          <input
            className={field}
            value={title}
            maxLength={80}
            disabled={saving}
            onChange={(e) => setTitle(e.target.value)}
          />
        </Label>
        <Label text={words.form.name} hint={words.form.nameHint}>
          <input className={field} value={project.name} disabled readOnly />
        </Label>
      </div>
      <Label text={words.form.description}>
        <input
          className={field}
          value={description}
          maxLength={500}
          disabled={saving}
          onChange={(e) => setDescription(e.target.value)}
        />
      </Label>
      {project.kind === "account" && (
        <div className="flex min-w-0 flex-col gap-4">
          <Label text={words.form.customer}>
            <input
              className={field}
              value={account.customer ?? ""}
              maxLength={120}
              disabled={saving}
              onChange={(e) => setAccount({ ...account, customer: e.target.value })}
            />
          </Label>
          <Label text={words.form.externalId}>
            <input
              className={field}
              value={account.external_id ?? ""}
              maxLength={120}
              disabled={saving}
              onChange={(e) => setAccount({ ...account, external_id: e.target.value })}
            />
          </Label>
          <Label text={words.form.url}>
            <input
              className={field}
              type="url"
              pattern="https://.*"
              value={account.url ?? ""}
              maxLength={500}
              disabled={saving}
              onChange={(e) => setAccount({ ...account, url: e.target.value })}
            />
          </Label>
        </div>
      )}
      <Problem message={problem} />
      <DrawerFooter>
        <button type="button" className={button} disabled={saving} onClick={onCancel}>
          {words.cancel}
        </button>
        <button type="submit" className={primary} disabled={saving}>
          {saving ? words.saving : words.saveChanges}
        </button>
      </DrawerFooter>
    </form>
  );
}

/** A row's one action: quiet text, no underline, a full hit area on touch. */
const quietAction =
  "inline-flex min-h-8 pointer-coarse:min-h-11 items-center rounded-aui px-2 -mr-2 max-sm:mr-0 text-aui-sm text-aui-muted transition-colors group-hover:text-aui-fg hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent motion-reduce:transition-none";
/** Rows on hairlines, with no box round them. */
const hairlines = "divide-y divide-[var(--humagen-rule)]";

/** What a row's one action says, what a screen reader hears, and the heading of the sheet it opens. */
interface CardAction {
  text: string;
  label: string;
  heading: string;
}

/**
 * One part of a project's setup: what every session in it is given
 * (instructions, context, memory), what runs on a timer and what outside
 * Humagen it is linked to.
 */
interface SetupItem {
  key: string;
  title: string;
  icon: ReactNode;
  /** One short line on what it holds. Left out while it holds nothing: the row says Add. */
  state?: string;
  /** Whether it is set up; undefined while it is read. */
  done: boolean | undefined;
  action?: CardAction;
  sheet?: (close: () => void) => ReactNode;
  /** Whether its sheet is open, for a sheet the page's address names, with `onOpenChange`. */
  open?: boolean;
  /** Opens or closes its sheet through the address. Left out, the row keeps its own. */
  onOpenChange?: (open: boolean) => void;
}

/**
 * One row of the setup: its mark, its name, a muted line on what it holds,
 * and its one action at the right, which opens a sheet beside the page. The
 * whole row is the action's target. As a step, the mark says whether it is
 * done. A sheet with an address is open while the address names it.
 */
function SetupRow({ item, step }: { item: SetupItem; step: boolean }) {
  const [own, setOwn] = useState(false);
  const open = item.onOpenChange ? item.open === true : own;
  const setOpen = (next: boolean) => (item.onOpenChange ? item.onOpenChange(next) : setOwn(next));
  const opener = useRef<HTMLButtonElement>(null);
  const id = useId();
  const { action, sheet } = item;
  const done = item.done === true;
  return (
    <li
      aria-labelledby={id}
      data-setup={item.key}
      data-done={item.done === undefined ? undefined : String(done)}
      className="group relative flex min-h-12 min-w-0 items-center gap-3 py-2"
    >
      <span
        aria-hidden
        className={`inline-flex shrink-0 ${step && done ? "text-aui-accent" : "text-aui-muted"}`}
      >
        {step ? done ? <CheckCircleIcon size={16} /> : <CircleIcon size={16} /> : item.icon}
      </span>
      <span className="flex min-w-0 flex-1 items-baseline gap-2">
        <span id={id} className="shrink-0 text-aui-sm text-aui-fg">
          {item.title}
        </span>
        {step && item.done !== undefined && (
          <span className="sr-only">{done ? here.setup.done : here.setup.notDone}</span>
        )}
        {item.state && (
          <span className="min-w-0 truncate text-aui-xs text-aui-muted" title={item.state}>
            {item.state}
          </span>
        )}
      </span>
      {action && sheet && (
        <>
          <button
            ref={opener}
            type="button"
            aria-label={action.label}
            // The row is the target: a press anywhere on it opens the sheet.
            className={`${quietAction} shrink-0 after:absolute after:inset-0 after:content-['']`}
            onClick={() => setOpen(true)}
          >
            {action.text}
          </button>
          <Drawer
            open={open}
            onClose={() => setOpen(false)}
            returnFocus={opener}
            title={action.heading}
          >
            {open && sheet(() => setOpen(false))}
          </Drawer>
        </>
      )}
    </li>
  );
}

/**
 * Who owns a project, in words for its access line: each person by the name
 * the platform has for them, never by subject, an entry for everyone or for
 * a role's holders in words, each once.
 */
function ownerNames(owners: ProjectMembers["owners"]): string[] {
  const named = owners.map((o) =>
    o.who === "*"
      ? here.visibility.everyone
      : o.who.startsWith("role:")
        ? here.visibility.holders(o.who.slice("role:".length))
        : (o.name ?? ""),
  );
  return [...new Set(named.filter(Boolean))];
}

/**
 * Who can see the project and who owns it, as one muted line under the
 * setup, with Change for whoever may edit it.
 */
function AccessLine({
  visibility,
  owners = [],
  action,
  sheet,
}: {
  visibility: ProjectVisibility;
  /** Who owns it, in words, its own owners first. */
  owners?: string[];
  action?: CardAction;
  sheet: () => ReactNode;
}) {
  const [open, setOpen] = useState(false);
  const opener = useRef<HTMLButtonElement>(null);
  const id = useId();
  return (
    <section
      aria-labelledby={id}
      className="flex min-h-11 min-w-0 items-center justify-between gap-3"
    >
      <h3 id={id} className="sr-only">
        {here.visibility.title}
      </h3>
      <span className="inline-flex min-w-0 items-center gap-2 text-aui-xs text-aui-muted">
        <span aria-hidden className="inline-flex shrink-0">
          {VISIBILITY_ICON[visibility]}
        </span>
        {/* Separate fields with a gap between them, never a dot (DES-002). */}
        <span className="flex min-w-0 flex-wrap gap-x-2">
          <span>{here.visibility[visibility]}</span>
          {owners.length > 0 && (
            <span data-owners className="min-w-0 break-words">
              <span className="sr-only">, </span>
              {here.visibility.ownedBy(owners)}
            </span>
          )}
        </span>
      </span>
      {action && (
        <>
          <button
            ref={opener}
            type="button"
            aria-label={action.label}
            className={`${quietAction} shrink-0 text-aui-xs`}
            onClick={() => setOpen(true)}
          >
            {action.text}
          </button>
          <Drawer
            open={open}
            onClose={() => setOpen(false)}
            returnFocus={opener}
            title={action.heading}
          >
            {open && sheet()}
          </Drawer>
        </>
      )}
    </section>
  );
}

/**
 * The project's setup as rows on hairlines. A project with no sessions yet
 * leads with it as steps to get started, each marked done or not, with how
 * many are done; once it has sessions it is a summary beside them, which on
 * a phone folds away above Recents until opened.
 */
function Setup({
  items,
  steps,
  foldable,
  children,
}: {
  items: SetupItem[];
  /** Drawn as steps to get started, not as a summary. */
  steps: boolean;
  /** On a narrow page the rows fold away under the heading until opened. */
  foldable: boolean;
  /** What follows the rows: who can see the project. */
  children?: ReactNode;
}) {
  const [unfolded, setUnfolded] = useState(false);
  const id = useId();
  const list = useId();
  const done = items.filter((i) => i.done).length;
  const read = items.every((i) => i.done !== undefined);
  const progress =
    read && items.length > 0 && (steps || done < items.length)
      ? here.setup.progress(done, items.length)
      : undefined;
  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-1">
      <div className="flex min-h-8 min-w-0 items-baseline justify-between gap-3">
        <h2
          id={id}
          className={
            steps
              ? "text-aui-base font-semibold text-aui-fg"
              : "text-aui-sm font-medium text-aui-muted"
          }
        >
          {steps ? here.setup.steps : here.setup.title}
        </h2>
        <span className="flex shrink-0 items-baseline gap-3">
          {progress && (
            <span data-progress className="text-aui-xs text-aui-muted tabular-nums">
              {progress}
            </span>
          )}
          {foldable && (
            <button
              type="button"
              aria-expanded={unfolded}
              aria-controls={list}
              className={`${quietAction} @3xl:hidden`}
              onClick={() => setUnfolded((v) => !v)}
            >
              {unfolded ? here.setup.hide : here.setup.show}
            </button>
          )}
        </span>
      </div>
      <div id={list} className={foldable && !unfolded ? "hidden @3xl:block" : undefined}>
        <ul className={hairlines}>
          {items.map((item) => (
            <SetupRow key={item.key} item={item} step={steps} />
          ))}
        </ul>
        {children}
      </div>
    </section>
  );
}

/** A sheet's Cancel and its one primary action, at its foot. */
function SheetButtons({
  busy,
  label,
  disabled = false,
  onCancel,
}: {
  busy: boolean;
  label: string;
  disabled?: boolean;
  onCancel: () => void;
}) {
  return (
    <DrawerFooter>
      <button type="button" className={button} disabled={busy} onClick={onCancel}>
        {here.cancel}
      </button>
      <button type="submit" className={primary} disabled={busy || disabled}>
        {busy ? here.saving : label}
      </button>
    </DrawerFooter>
  );
}

/** How many sessions Recents reads at a time. */
const RECENT_PAGE = 20;

/**
 * One session in Recents: its title, and at the right when it last changed,
 * with its state in words before it only when it needs a look (working,
 * waiting on someone, failed). It opens the session.
 */
function SessionRow({ session: s, onOpen }: { session: AgentSessionSummary; onOpen: () => void }) {
  // What waits on the reader says so, as it does in Sessions and the sidebar.
  const notable = needsYou(s.conversation) ? "needs-you" : NOTABLE[s.status];
  return (
    <li className="min-w-0">
      <Go
        to={href({ page: "conversation", id: s.id })}
        onGo={onOpen}
        className="-mx-2 flex min-h-12 min-w-0 items-center justify-between gap-4 rounded-aui px-2 py-2.5 max-sm:mx-0 max-sm:px-0 transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-accent motion-reduce:transition-none"
      >
        <span className="min-w-0 truncate text-aui-sm text-aui-fg">{s.title || here.untitled}</span>
        <span className="flex shrink-0 items-center gap-3 text-aui-xs text-aui-muted">
          {notable && <StateMark state={notable} />}
          <time dateTime={s.updated_at}>{ago(s.updated_at)}</time>
        </span>
      </Go>
    </li>
  );
}

/** The states a row names, drawn as they are everywhere else: a session that is done says nothing. */
const NOTABLE: Record<string, MarkState> = {
  working: "working",
  waiting: "waiting",
  failed: "failed",
};

/** The project's sessions, newest first, each opening where it lives. */
function Recents({
  project,
  tick,
  onOpen,
}: {
  project: string;
  tick?: number;
  onOpen: (session: string) => void;
}) {
  const [list, setList] = useState<{ sessions: AgentSessionSummary[]; next: string } | null>(null);
  const [failed, setFailed] = useState(false);
  const [more, setMore] = useState(false);
  const [retry, setRetry] = useState(0);
  const generation = useRef(0);
  const id = useId();
  const filters = { project: project === "" ? "~" : project, roots: "true" };

  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and retry are signals to read again
  useEffect(() => {
    const current = ++generation.current;
    setFailed(false);
    sessionCenter.sessions({ ...filters, limit: String(RECENT_PAGE) }).then(
      (r) =>
        current === generation.current &&
        setList({ sessions: r.sessions.filter(isRootSession), next: r.next }),
      () => current === generation.current && setFailed(true),
    );
  }, [project, tick, retry]);

  const loadMore = () => {
    if (!list?.next || more) return;
    const current = generation.current;
    setMore(true);
    sessionCenter
      .sessions({ ...filters, limit: String(RECENT_PAGE), after: list.next })
      .then(
        (r) =>
          current === generation.current &&
          setList({
            sessions: [
              ...list.sessions,
              ...r.sessions
                .filter(isRootSession)
                .filter((s) => !list.sessions.some((t) => t.id === s.id)),
            ],
            next: r.next,
          }),
      )
      .catch(() => current === generation.current && setFailed(true))
      .finally(() => current === generation.current && setMore(false));
  };

  return (
    <section aria-labelledby={id} className="flex min-w-0 flex-col gap-1">
      <h2 id={id} className="flex min-h-8 items-baseline text-aui-sm font-medium text-aui-muted">
        {here.recents}
      </h2>
      {failed ? (
        <div className="flex flex-wrap items-center gap-3">
          <Problem message={here.sessionsFailed} />
          <button type="button" className={textAction} onClick={() => setRetry((n) => n + 1)}>
            {here.retry}
          </button>
        </div>
      ) : null}
      {list === null ? (
        !failed && <SkeletonRows count={3} />
      ) : list.sessions.length === 0 ? (
        <Empty inline title={here.noSessions} />
      ) : (
        <ul className={hairlines}>
          {list.sessions.map((s) => (
            <SessionRow key={s.id} session={s} onOpen={() => onOpen(s.id)} />
          ))}
        </ul>
      )}
      {list?.next && (
        <button
          type="button"
          className={`${button} mt-2 self-start`}
          disabled={more}
          onClick={loadMore}
        >
          {more ? here.loadingMore : here.showMore}
        </button>
      )}
    </section>
  );
}

/** The instructions every session in the project is sent, as a whole, from the version read. */
function InstructionsForm({
  project,
  onSaved,
  onCancel,
}: {
  project: ProjectView;
  onSaved: () => void;
  onCancel: () => void;
}) {
  const [draft, setDraft] = useState(project.instructions ?? "");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setProblem(null);
    api
      .updateProject(project.name, updateOf(project, { instructions: draft }))
      .then(onSaved)
      .catch((err: unknown) => {
        fail(setProblem, here.instructions.failed)(err);
        setSaving(false);
      });
  };
  return (
    <form onSubmit={save} className="flex min-w-0 flex-col gap-3">
      <textarea
        aria-label={here.instructions.title}
        // biome-ignore lint/a11y/noAutofocus: the sheet opens because the person asked to write them
        autoFocus
        className={`${field} h-auto min-h-56 py-2`}
        value={draft}
        maxLength={4000}
        disabled={saving}
        onChange={(e) => setDraft(e.target.value)}
      />
      <span className="self-end text-aui-2xs text-aui-muted tabular-nums">
        {here.instructions.count(draft.length)}
      </span>
      <Problem message={problem} />
      <SheetButtons
        busy={saving}
        label={here.save}
        disabled={draft === (project.instructions ?? "")}
        onCancel={onCancel}
      />
    </form>
  );
}

/** The one way to fill an empty sheet: a link, drawn as a button, to the page that does it. */
function fillLink(action: { text: string; to: string }) {
  return (
    <a href={action.to} onClick={(e) => follow(e)} className={button}>
      {action.text}
    </a>
  );
}

/**
 * The corpora a project attaches, chosen from those the reader may read,
 * saved as a whole. With none to choose, it offers Add Source, which opens
 * Knowledge, to whoever may add knowledge.
 */
function ContextForm({
  project,
  attached,
  corpora,
  canAddSource,
  onSaved,
  onStale,
  onCancel,
}: {
  project: string;
  attached: ProjectCorpora;
  corpora: CorpusBrief[];
  canAddSource: boolean;
  onSaved: (next: ProjectCorpora) => void;
  onStale: () => void;
  onCancel: () => void;
}) {
  const [picked, setPicked] = useState(() => attached.corpora.map((c) => c.name));
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  // One the project attaches that the list leaves out stays offered, so it is not dropped unseen.
  const offered = [
    ...corpora,
    ...attached.corpora.filter((a) => !corpora.some((c) => c.name === a.name)),
  ];
  const same =
    picked.length === attached.corpora.length &&
    picked.every((name) => attached.corpora.some((c) => c.name === name));
  const save = (e: FormEvent) => {
    e.preventDefault();
    if (saving) return;
    setSaving(true);
    setProblem(null);
    api
      .setProjectCorpora(project, attached.version, picked)
      .then(onSaved)
      .catch((err: unknown) => {
        setSaving(false);
        if (err instanceof ApiError && err.status === 409) {
          setProblem(here.context.stale);
          onStale();
          return;
        }
        fail(setProblem, here.context.failed)(err);
      });
  };
  if (offered.length === 0)
    return (
      <Empty
        inline
        title={here.context.noCorpora}
        action={
          canAddSource
            ? fillLink({ text: here.context.addSource, to: href({ page: "knowledge" }) })
            : undefined
        }
      />
    );
  return (
    <form onSubmit={save} className="flex min-w-0 flex-col gap-4">
      <fieldset disabled={saving} className="flex min-w-0 flex-col gap-1">
        <legend className="sr-only">{here.context.title}</legend>
        {offered.map((c) => (
          <label
            key={c.name}
            className="flex min-h-11 cursor-pointer items-center gap-3 rounded-aui px-2 text-aui-sm text-aui-fg hover:bg-aui-hover has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-aui-accent"
          >
            <input
              type="checkbox"
              className="size-4 shrink-0 accent-[var(--aui-accent)] outline-none"
              checked={picked.includes(c.name)}
              onChange={(e) =>
                setPicked((now) =>
                  e.target.checked ? [...now, c.name] : now.filter((name) => name !== c.name),
                )
              }
            />
            <span className="min-w-0 break-words">{c.title || c.name}</span>
          </label>
        ))}
      </fieldset>
      <Problem message={problem} />
      <SheetButtons busy={saving} label={here.save} disabled={same} onCancel={onCancel} />
    </form>
  );
}

/**
 * What every session in the project is sent: its notes, and those waiting to
 * become notes. Whoever decides the project's notes keeps or discards what
 * waits and forgets what is kept; whoever may propose adds one.
 */
function MemorySheet({
  project,
  canDecide,
  canPropose,
  onChanged,
}: {
  project: string;
  canDecide: boolean;
  canPropose: boolean;
  onChanged: () => void;
}) {
  const [notes, setNotes] = useState<Note[] | null>(null);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const read = () =>
    api
      .projectMemory(project)
      .then(setNotes)
      .catch(() => setNotes([]));
  // biome-ignore lint/correctness/useExhaustiveDependencies: read once per project
  useEffect(() => {
    void read();
  }, [project]);
  const act = (work: Promise<unknown>) => {
    setBusy(true);
    setProblem(null);
    work
      .then(() => {
        onChanged();
        return read();
      })
      .catch(fail(setProblem, here.memory.failed))
      .finally(() => setBusy(false));
  };
  if (notes === null) return <SkeletonRows count={3} />;
  const kept = notes.filter((n) => n.status === "approved");
  const waiting = notes.filter((n) => n.status === "pending");
  const noteRow = (n: Note, controls: ReactNode) => (
    <WordsRow key={n.id} end={controls}>
      {n.text}
    </WordsRow>
  );
  return (
    <div className="flex min-w-0 flex-col gap-5">
      <Problem message={problem} />
      {waiting.length > 0 && (
        <section aria-label={here.memory.waiting} className="flex min-w-0 flex-col gap-1">
          <h3 className="text-aui-xs font-medium text-aui-muted">{here.memory.waiting}</h3>
          <ul className={rows}>
            {waiting.map((n) =>
              noteRow(
                n,
                canDecide && (
                  <DecisionPair
                    about={n.text}
                    busy={busy}
                    onDecline={() => act(api.removeProjectMemory(project, n.id))}
                    onApprove={() => act(api.approveProjectMemory(project, [n.id]))}
                  />
                ),
              ),
            )}
          </ul>
        </section>
      )}
      <section aria-label={here.memory.kept} className="flex min-w-0 flex-col gap-1">
        {waiting.length > 0 && (
          <h3 className="text-aui-xs font-medium text-aui-muted">{here.memory.kept}</h3>
        )}
        {kept.length === 0 ? (
          <Empty inline title={here.memory.none} />
        ) : (
          <ul className={rows}>
            {kept.map((n) =>
              noteRow(
                n,
                canDecide && (
                  <button
                    type="button"
                    className={rowAction}
                    disabled={busy}
                    aria-label={here.memory.forgetLabel(n.text)}
                    title={here.memory.forget}
                    onClick={() => act(api.removeProjectMemory(project, n.id))}
                  >
                    <XIcon size={16} aria-hidden />
                  </button>
                ),
              ),
            )}
          </ul>
        )}
      </section>
      {(canDecide || canPropose) && (
        <form
          className="flex min-w-0 flex-col gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!text.trim()) return;
            act(api.addProjectMemory(project, text.trim()).then(() => setText("")));
          }}
        >
          <Label text={here.memory.note}>
            <textarea
              className={`${field} h-auto min-h-20 py-2`}
              value={text}
              maxLength={300}
              disabled={busy}
              onChange={(e) => setText(e.target.value)}
            />
          </Label>
          <button type="submit" className={`${button} self-end`} disabled={busy || !text.trim()}>
            {here.memory.add}
          </button>
        </form>
      )}
    </div>
  );
}

/**
 * Links a Slack channel to the project: a project channel bound to it, named
 * for it, so a session started there is filed here. The channel is its id, or
 * an address copied from Slack, which becomes the id as it is pasted.
 */
function SlackForm({
  project,
  clients,
  onLinked,
  onCancel,
}: {
  project: string;
  clients: Client[];
  onLinked: () => void;
  onCancel: () => void;
}) {
  const [client, setClient] = useState(clients[0]?.id ?? "");
  const [channel, setChannel] = useState("");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const words = here.slack;
  // Only someone who may link channels sees this, and they may connect Slack in Apps.
  if (clients.length === 0)
    return (
      <Empty
        inline
        title={words.noClients}
        action={fillLink({
          text: words.connect,
          to: href({ page: "connections", scope: "apps", provider: "slack" }),
        })}
      />
    );
  const link = (e: FormEvent) => {
    e.preventDefault();
    if (saving) return;
    const read = slackChannel(channel, clients, client);
    if ("problem" in read) {
      setProblem(words[read.problem]);
      return;
    }
    setSaving(true);
    setProblem(null);
    coworking
      .createChannel(project, {
        name: `slack-${read.channel.toLowerCase()}`,
        slack: { client: read.client ?? client, channel: read.channel },
      })
      .then(onLinked)
      .catch((err: unknown) => {
        fail(setProblem, words.failed)(err);
        setSaving(false);
      });
  };
  const enter = (text: string) => {
    setChannel(text);
    if (!slackRef(text)) return;
    const read = slackChannel(text, clients, client);
    setProblem("problem" in read ? words[read.problem] : null);
    if ("problem" in read) return;
    setChannel(read.channel);
    setClient(read.client ?? client);
  };
  return (
    <form onSubmit={link} className="flex min-w-0 flex-col gap-4">
      <Label text={words.client}>
        <NativeSelect value={client} disabled={saving} onChange={(e) => setClient(e.target.value)}>
          {clients.map((c) => (
            <NativeSelectOption key={c.id} value={c.id}>
              {c.name || c.id}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </Label>
      <Label text={words.channel} hint={words.channelHint}>
        <input
          // biome-ignore lint/a11y/noAutofocus: the sheet opens because the person asked to link one
          autoFocus
          className={`${field} font-aui-mono`}
          value={channel}
          required
          autoComplete="off"
          spellCheck={false}
          disabled={saving}
          onChange={(e) => enter(e.target.value)}
        />
      </Label>
      <Problem message={problem} />
      <SheetButtons
        busy={saving}
        label={words.link}
        disabled={!client || !channel.trim()}
        onCancel={onCancel}
      />
    </form>
  );
}

/**
 * The corpora the project attaches, its context, and, for whoever may change
 * them, the corpora they may attach. A server without corpora answers 404:
 * the context stays empty, with nothing to add.
 */
function useProjectContext(name: string, tick: number, canEdit: boolean, canList: boolean) {
  const [attached, setAttached] = useState<ProjectCorpora | null>(null);
  const [read, setRead] = useState(false);
  const [corpora, setCorpora] = useState<CorpusBrief[] | null>(null);
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    api
      .projectCorpora(name)
      .then((v) => live && setAttached(v))
      .catch(() => live && setAttached(null))
      .finally(() => live && setRead(true));
    if (canEdit && canList)
      api
        .corpora()
        .then((list) => live && setCorpora(list))
        .catch(() => live && setCorpora(null));
    return () => {
      live = false;
    };
  }, [name, tick, reads, canEdit, canList]);
  return { attached, read, corpora, setAttached, reread: () => setReads((n) => n + 1) };
}

/**
 * What runs in the project on a timer, each run a session here, and the
 * presets the reader may add: the project's Weekly Update, until it is made.
 */
function useProjectSchedules(project: string, tick: number, enabled: boolean) {
  const [schedules, setSchedules] = useState<ScheduleView[] | null>(null);
  const [presets, setPresets] = useState<SchedulePreset[]>([]);
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    scheduleList(project)
      .then((list) => {
        if (!live) return;
        setSchedules(list.schedules);
        setPresets(list.presets);
      })
      .catch(() => {
        if (!live) return;
        setSchedules([]);
        setPresets([]);
      });
    return () => {
      live = false;
    };
  }, [project, tick, reads, enabled]);
  return { schedules, presets, reread: () => setReads((n) => n + 1) };
}

type SlackLink = Channel & { slack: NonNullable<Channel["slack"]> };

/**
 * What outside Humagen the project is linked to. Slack channels are the
 * links a project keeps today, each named with the app it comes through.
 */
function useProjectLinks(project: string, tick: number, canReadClients: boolean) {
  const [channels, setChannels] = useState<Channel[] | null>(null);
  const [clients, setClients] = useState<Client[]>([]);
  const [reads, setReads] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    coworking
      .channels(project)
      .then((list) => live && setChannels(list))
      .catch(() => live && setChannels([]));
    if (canReadClients)
      api
        .clients()
        .then((r) => live && setClients(r.clients.filter((c) => c.surface === "slack")))
        .catch(() => live && setClients([]));
    return () => {
      live = false;
    };
  }, [project, tick, reads, canReadClients]);
  const links =
    channels === null ? null : channels.filter((c): c is SlackLink => !!c.slack && !c.archived);
  return { links, clients, reread: () => setReads((n) => n + 1) };
}

/**
 * Who owns the project, its own owners first and then those of the projects
 * above, nearest first, as its members answer: null until read, and when
 * they cannot be.
 */
function useProjectOwners(project: string, tick: number, reads: number) {
  const [owners, setOwners] = useState<ProjectMembers["owners"] | null>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    api.projectMembers(project).then(
      // An older server lists no owners.
      (m) => live && setOwners(m.owners ?? []),
      () => live && setOwners(null),
    );
    return () => {
      live = false;
    };
  }, [project, tick, reads]);
  return owners;
}

/** A file the project keeps under Files. */
type ProjectFile = Awaited<ReturnType<typeof api.memoryFiles>>["entries"][number];

/**
 * The project's own files, as Files keeps them, and whether the reader may
 * add one: undefined while they are read, null where there are none to read
 * (the workspace, a Personal project, a reader who may not read runs) or they
 * cannot be read.
 */
function useProjectFiles(project: string, tick: number, enabled: boolean) {
  const [files, setFiles] = useState<{ entries: ProjectFile[]; canAdd: boolean } | null>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: tick is a signal to read again
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    api.memoryFiles({ scope: "project-files", project }).then(
      (tree) => live && setFiles({ entries: tree.entries, canAdd: tree.can_write }),
      () => live && setFiles(null),
    );
    return () => {
      live = false;
    };
  }, [project, tick, enabled]);
  return enabled ? files : null;
}

/** How many of a project's files its sheet lists; Open Files shows them all. */
const FILES_SHOWN = 20;

/**
 * The Files sheet: the project's files by path, the first of them, then Open
 * Files, which opens them under Files, where they are added and changed.
 * With none, it is a title and Open Files.
 */
function FilesSheet({ project, files }: { project: string; files: ProjectFile[] }) {
  const words = here.files;
  const open = { text: words.open, to: href({ page: "files", tab: "project", project }) };
  if (files.length === 0) return <Empty inline title={words.none} action={fillLink(open)} />;
  const shown = [...files].sort((a, b) => a.path.localeCompare(b.path)).slice(0, FILES_SHOWN);
  return (
    <div className="flex min-w-0 flex-col gap-5">
      <ul className={hairlines}>
        {shown.map((f) => (
          <li key={f.path} className="min-w-0 break-words py-2.5 text-aui-sm text-aui-fg">
            {f.path.replace(/^\//, "")}
          </li>
        ))}
      </ul>
      {files.length > shown.length && (
        <p className="text-aui-xs text-aui-muted">{words.more(files.length - shown.length)}</p>
      )}
      <a href={open.to} onClick={(e) => follow(e)} className={`${button} self-start`}>
        {open.text}
      </a>
    </div>
  );
}

/**
 * The Scheduled sheet: this project's schedules in words, then, for whoever
 * may add, Weekly Update as its first action and the Automations form. One
 * press fills the form with the project's Weekly Update as the server words
 * it (RFC 0019); nothing is made until Create Schedule.
 */
function ScheduledSheet({
  project,
  schedules,
  weekly,
  zone,
  agents,
  canAdd,
  onCreated,
  onCancel,
}: {
  project: string;
  schedules: ScheduleView[];
  /** The project's Weekly Update, while the reader may add it and it is not made. */
  weekly?: SchedulePreset;
  /** The reader's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
  agents: Revision[];
  canAdd: boolean;
  onCreated: () => void;
  onCancel: () => void;
}) {
  const words = here.scheduled;
  const [filled, setFilled] = useState(false);
  return (
    <div className="flex min-w-0 flex-col gap-5">
      {schedules.length > 0 && (
        <ul className={hairlines}>
          {schedules.map((s) => (
            <li key={s.name} className="min-w-0 py-2.5">
              <span className="block break-words text-aui-sm text-aui-fg">
                {s.description || s.name}
              </span>
              <span className="block text-aui-xs text-aui-muted">
                <span title={s.expression}>{inWords(s.expression, s.timezone)}</span>
                {s.paused ? `, ${words.paused.toLowerCase()}` : ""}
              </span>
            </li>
          ))}
        </ul>
      )}
      {canAdd && weekly && (
        <button
          type="button"
          className={`${button} self-start aria-pressed:border-aui-accent`}
          aria-pressed={filled}
          onClick={() => setFilled(true)}
        >
          {words.weeklyUpdate}
        </button>
      )}
      {canAdd && (
        <ScheduleForm
          // Filled, it starts again from the preset.
          key={filled ? "weekly" : "new"}
          sheet
          project={project}
          initial={filled ? weekly?.schedule : undefined}
          zone={zone}
          agents={agents}
          projects={[]}
          onClose={onCancel}
          onSaved={onCreated}
        />
      )}
    </div>
  );
}

/** The Slack channel or GitHub repository a project was made for, in words, or none. */
function madeForOf({ made_for: made }: ProjectView): string | undefined {
  // The one that holds a workspace's or an app's others was made for no place in particular.
  const [, place] = made?.id?.split("/") ?? [];
  if (!made || !place) return undefined;
  return here.slack.madeFor(made.name || `#${place}`, made.provider);
}

/**
 * The External references sheet: the place the project was made for, each
 * linked Slack channel, with Remove, then a way to link one.
 */
function LinksSheet({
  project,
  made,
  links,
  clients,
  canLink,
  onChanged,
  onLinked,
  onCancel,
}: {
  project: string;
  made?: string;
  links: SlackLink[];
  clients: Client[];
  canLink: boolean;
  onChanged: () => void;
  onLinked: () => void;
  onCancel: () => void;
}) {
  const [problem, setProblem] = useState<string | null>(null);
  const words = here.slack;
  const clientName = (id: string) => clients.find((c) => c.id === id)?.name || id;
  return (
    <div className="flex min-w-0 flex-col gap-5">
      {(made || links.length > 0) && (
        <ul className={hairlines}>
          {made && (
            <li className="min-w-0 py-2.5">
              <span className="block break-words text-aui-sm text-aui-fg">{made}</span>
              <span className="block text-aui-xs text-aui-muted">{words.madeHint}</span>
            </li>
          )}
          {links.map((c) => (
            <li key={c.name} className="flex min-h-11 min-w-0 items-center justify-between gap-3">
              <span className="inline-flex min-w-0 items-center gap-2 text-aui-sm text-aui-fg">
                <SlackIcon size={14} aria-hidden className="shrink-0" />
                <span className="min-w-0 break-words">
                  {words.via(c.slack.channel, clientName(c.slack.client))}
                </span>
              </span>
              {canLink && (
                <button
                  type="button"
                  className={`${textAction} shrink-0`}
                  aria-label={words.removeLabel(c.slack.channel)}
                  onClick={() => {
                    setProblem(null);
                    coworking
                      .archiveChannel(project, c.name)
                      .then(onChanged)
                      .catch(fail(setProblem, words.removeFailed));
                  }}
                >
                  {words.remove}
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      <Problem message={problem} />
      {canLink && (
        <SlackForm project={project} clients={clients} onCancel={onCancel} onLinked={onLinked} />
      )}
    </div>
  );
}

const VISIBILITY_ICON: Record<ProjectVisibility, ReactNode> = {
  private: <UserIcon size={14} />,
  shared: <UsersIcon size={14} />,
  workspace: <LayersIcon size={14} />,
};

/**
 * One project, the workspace included, as a chat landing page: one surface
 * with the project's title at the top and the composer floating over its
 * bottom, as in a conversation. A project with no sessions leads with its
 * setup as steps to get started; once it has sessions it leads with Recents,
 * and its setup (instructions, context, memory, what runs on a timer, what
 * outside Humagen it is linked to and who can see it) is a summary beside
 * them, folded above them on a phone. Every row's action opens a sheet. It
 * has no tabs, and no agents of its own: agents are independent of projects,
 * so a session names who answered it.
 */
export function ProjectPage({
  composer,
  name,
  pinned = false,
  onPin,
  workspaceName,
  projects,
  agents,
  can,
  tick = 0,
  onOpen,
  onOpenAll,
  onOpenThread,
  onChanged,
  onSchedulesChanged,
  onDeleted,
  onFork,
  zone,
  sheet,
  onSheet,
}: {
  /**
   * The composer Home uses, with its footer, drawn with the words given: a
   * session started with it is filed in this project and opens once it exists.
   */
  composer?: (placeholder: string) => ReactNode;
  /** The reader's handle. Kept for callers. */
  self?: string;
  /** "" is the workspace. */
  name: string;
  pinned?: boolean;
  onPin?: (project: string, pinned: boolean) => Promise<void>;
  workspaceName: string;
  /** Every project, for the title shown while this one loads. */
  projects: ProjectView[];
  /** The agents a new schedule may ask. */
  agents: Revision[];
  can: (permission: string) => boolean;
  /** Changes when runs do, so what the project holds is read again. */
  tick?: number;
  /** Open another project: the one this was forked from. */
  onOpen: (name: string) => void;
  onOpenAll: () => void;
  /** Open a session. */
  onOpenThread: (id: string) => void;
  onChanged: () => void;
  onSchedulesChanged: () => void;
  onDeleted: () => void;
  onFork?: () => void;
  /** The reader's saved zone, which a new schedule is read in unless they change it. */
  zone?: string;
  /** The sheet the address opens over the page: the Scheduled sheet, as a weekly update suggestion links it. */
  sheet?: "scheduled";
  /** Puts the open sheet in the address, or takes it out. Left out, each row keeps its own. */
  onSheet?: (sheet: "scheduled" | undefined) => void;
}) {
  const [detail, setDetail] = useState<ProjectDetail | null>(null);
  const [missing, setMissing] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  // Post Update and History, each a sheet the ⋯ menu opens.
  const [posting, setPosting] = useState(false);
  const [reading, setReading] = useState(false);
  const [reads, setReads] = useState(0);
  // Deleting cannot be undone, so it is asked twice.
  const [deleting, setDeleting] = useState(false);
  // A pin that did not take says so beside the menu.
  const { flash, say, clear } = useFlash();
  const host = useRef<HTMLDivElement>(null);
  const scroller = useRef<HTMLDivElement>(null);
  const dock = useRef<HTMLDivElement>(null);

  // biome-ignore lint/correctness/useExhaustiveDependencies: tick and reads are signals to read again
  useEffect(() => {
    let live = true;
    api
      .project(name)
      .then((d) => {
        if (!live) return;
        setDetail(d);
        setMissing(false);
      })
      .catch((e) => {
        if (live && e instanceof ApiError && e.status === 404) setMissing(true);
      });
    return () => {
      live = false;
    };
  }, [name, tick, reads]);

  const p = detail?.project;
  // What the caller may do here is their permission and their role together, as the server says.
  const may = (action: ProjectAction) => !!p?.actions.includes(action);
  const canEdit = may("edit") && p?.managed !== "file";
  const context = useProjectContext(name, tick, canEdit, can("knowledge:read"));
  const timers = useProjectSchedules(name, tick, can("schedules:read"));
  const linked = useProjectLinks(name, tick, can("clients:read"));
  const owners = useProjectOwners(name, tick, reads);
  // The workspace and a Personal project keep no project files.
  const files = useProjectFiles(
    name,
    tick,
    !!p && p.name !== "" && !p.personal_owner && can("runs:read"),
  );
  const composed = !!detail && !!composer;
  useComposerDock({ enabled: composed, host, dock, scroller });
  // The composer draws nothing for someone who may not start a run, or with
  // no agent to ask: then there is no dock, and no room kept for one.
  const slot = useRef<HTMLDivElement>(null);
  const [filled, setFilled] = useState(true);
  useLayoutEffect(() => {
    const el = slot.current;
    if (!composed || !el) return;
    const read = () => setFilled(el.childNodes.length > 0);
    read();
    if (typeof MutationObserver === "undefined") return;
    const observer = new MutationObserver(read);
    observer.observe(el, { childList: true });
    return () => observer.disconnect();
  }, [composed]);
  const docked = composed && filled;

  const changed = () => {
    setReads((n) => n + 1);
    onChanged();
  };

  if (missing) {
    return (
      <Page
        title={words.missing(name === "" ? words.workspace : name)}
        lede={words.missingHint}
        back={{ label: words.allProjects, onClick: onOpenAll }}
      >
        {null}
      </Page>
    );
  }
  if (!p) {
    const listed = projects.find((l) => l.name === name);
    return (
      <Page
        back={{ label: words.title, onClick: onOpenAll }}
        title={listed ? titleOf(listed) : name === "" ? workspaceName : name}
      >
        <SkeletonRows count={4} />
      </Page>
    );
  }

  const root = p.name === "";
  const title = titleOf(p, workspaceName);
  const visibility = visibilityOf(p);
  const menu: PageAction[] = [
    ...(onPin
      ? [
          {
            label: pinned ? defaultCopy.pins.unpinProject : defaultCopy.pins.pinProject,
            onSelect: () => {
              clear();
              onPin(p.name || "~", !pinned).catch(() =>
                say(pinned ? defaultCopy.pins.unpinFailed : defaultCopy.pins.pinFailed, true),
              );
            },
          },
        ]
      : []),
    ...(may("edit") && !root
      ? [{ label: words.editProject, onSelect: () => setEditing(true) }]
      : []),
    ...(can("projects:write") && !root && !p.personal_owner && onFork
      ? [{ label: defaultCopy.projectFork.title, onSelect: onFork }]
      : []),
    // An update reaches the project's members; who may post is the project's to say.
    ...(may("announce") ? [{ label: here.update.menu, onSelect: () => setPosting(true) }] : []),
    { label: here.history.menu, onSelect: () => setReading(true) },
    ...(may("archive")
      ? [
          {
            label: p.archived ? defaultCopy.roles.unarchive : defaultCopy.roles.archive,
            // Restoring is not destructive; archiving is.
            destructive: !p.archived,
            onSelect: () =>
              api
                .updateProject(p.name, { ...updateOf(p), archived: !p.archived })
                .then(changed)
                .catch(fail(setProblem, words.failed.save)),
          },
        ]
      : []),
    ...(may("delete")
      ? [{ label: words.deleteProject, destructive: true, onSelect: () => setDeleting(true) }]
      : []),
  ];

  const corpora = context.attached?.corpora ?? [];
  const schedules = timers.schedules;
  const weekly = timers.presets.find((preset) => preset.kind === "weekly_update");
  const links = linked.links;
  const made = madeForOf(p);
  const notes = p.notes + p.proposed;
  const mayNote = may("notes") || may("propose");
  const canSchedule = canEdit && can("schedules:write") && agents.length > 0;
  const canLink = canEdit && can("clients:write");
  const items: SetupItem[] = [
    {
      key: "instructions",
      title: here.instructions.title,
      icon: <ScrollTextIcon size={16} />,
      state: p.instructions?.split("\n").find((line) => line.trim()),
      done: !!p.instructions?.trim(),
      action: canEdit
        ? p.instructions
          ? {
              text: here.instructions.edit,
              label: here.instructions.editLabel,
              heading: here.instructions.title,
            }
          : {
              text: here.instructions.add,
              label: here.instructions.addLabel,
              heading: here.instructions.title,
            }
        : p.instructions
          ? {
              text: here.instructions.view,
              label: here.instructions.viewLabel,
              heading: here.instructions.title,
            }
          : undefined,
      sheet: (close) =>
        canEdit ? (
          <InstructionsForm
            project={p}
            onCancel={close}
            onSaved={() => {
              close();
              changed();
            }}
          />
        ) : (
          <p className="whitespace-pre-line break-words text-aui-sm text-aui-fg">
            {p.instructions}
          </p>
        ),
    },
    {
      key: "context",
      title: here.context.title,
      icon: <DatabaseIcon size={16} />,
      state: corpora.length > 0 ? here.context.count(corpora.length) : undefined,
      done: context.read ? corpora.length > 0 : undefined,
      action:
        canEdit && context.attached && context.corpora
          ? corpora.length > 0
            ? {
                text: here.context.edit,
                label: here.context.editLabel,
                heading: here.context.title,
              }
            : { text: here.context.add, label: here.context.addLabel, heading: here.context.title }
          : corpora.length > 0
            ? {
                // Someone who may not change the context still reads what is attached.
                text: here.context.view,
                label: here.context.viewLabel,
                heading: here.context.title,
              }
            : undefined,
      sheet:
        canEdit && context.attached && context.corpora
          ? (close) => (
              <ContextForm
                project={p.name}
                attached={context.attached as ProjectCorpora}
                corpora={context.corpora as CorpusBrief[]}
                canAddSource={can("knowledge:write")}
                onCancel={close}
                onStale={context.reread}
                onSaved={(next) => {
                  context.setAttached(next);
                  close();
                }}
              />
            )
          : corpora.length > 0
            ? () => (
                <ul className="flex flex-col gap-1 text-aui-sm text-aui-fg">
                  {corpora.map((c) => (
                    <li key={c.name} className="break-words">
                      {here.context.corpus(c.title || c.name, c.sources)}
                    </li>
                  ))}
                </ul>
              )
            : undefined,
    },
    {
      key: "memory",
      title: here.memory.title,
      icon: <BrainIcon size={16} />,
      state: notes > 0 ? here.memory.summary(p.notes, p.proposed) : undefined,
      done: notes > 0,
      action:
        notes === 0 && mayNote
          ? { text: here.memory.addRow, label: here.memory.addLabel, heading: here.memory.title }
          : { text: here.memory.view, label: here.memory.viewLabel, heading: here.memory.title },
      sheet: () => (
        <MemorySheet
          project={p.name}
          canDecide={may("notes")}
          canPropose={may("propose")}
          onChanged={changed}
        />
      ),
    },
    // The project's own files, kept under Files. Absent where there are none to read.
    ...(files === null
      ? []
      : [
          {
            key: "files",
            title: here.files.title,
            icon: <FileIcon size={16} />,
            state:
              files && files.entries.length > 0
                ? here.files.count(files.entries.length)
                : undefined,
            done: files ? files.entries.length > 0 : undefined,
            action:
              files && files.entries.length > 0
                ? { text: here.files.view, label: here.files.viewLabel, heading: here.files.title }
                : files?.canAdd
                  ? { text: here.files.add, label: here.files.addLabel, heading: here.files.title }
                  : undefined,
            sheet: () => <FilesSheet project={p.name} files={files?.entries ?? []} />,
          } satisfies SetupItem,
        ]),
    ...(can("schedules:read")
      ? [
          {
            key: "scheduled",
            title: here.scheduled.title,
            icon: <CalendarIcon size={16} />,
            state:
              schedules && schedules.length > 0
                ? here.scheduled.count(schedules.length)
                : undefined,
            done: schedules ? schedules.length > 0 : undefined,
            action: canSchedule
              ? {
                  text: here.scheduled.add,
                  label: here.scheduled.addLabel,
                  heading: here.scheduled.title,
                }
              : schedules && schedules.length > 0
                ? {
                    text: here.scheduled.view,
                    label: here.scheduled.viewLabel,
                    heading: here.scheduled.title,
                  }
                : undefined,
            ...(onSheet
              ? {
                  open: sheet === "scheduled",
                  onOpenChange: (open: boolean) => onSheet(open ? "scheduled" : undefined),
                }
              : {}),
            sheet: (close: () => void) => (
              <ScheduledSheet
                project={p.name}
                schedules={schedules ?? []}
                weekly={weekly}
                zone={zone}
                agents={agents}
                canAdd={canSchedule}
                onCancel={close}
                onCreated={() => {
                  timers.reread();
                  onSchedulesChanged();
                  close();
                }}
              />
            ),
          } satisfies SetupItem,
        ]
      : []),
    {
      key: "references",
      title: here.slack.title,
      icon: <ExternalLinkIcon size={16} />,
      state: made ?? (links && links.length > 0 ? here.slack.count(links.length) : undefined),
      done: made ? true : links ? links.length > 0 : undefined,
      action: canLink
        ? { text: here.slack.add, label: here.slack.addLabel, heading: here.slack.title }
        : made || (links && links.length > 0)
          ? { text: here.slack.view, label: here.slack.viewLabel, heading: here.slack.title }
          : undefined,
      sheet: (close) => (
        <LinksSheet
          project={p.name}
          made={made}
          links={links ?? []}
          clients={linked.clients}
          canLink={canLink}
          onCancel={close}
          onChanged={linked.reread}
          onLinked={() => {
            linked.reread();
            close();
          }}
        />
      ),
    },
  ];

  // A project people have worked in leads with that work; a new one, with getting it ready.
  const recents = can("runs:read") && p.conversations > 0;
  const standing = standingOf(p);
  const width = recents ? "max-w-[68rem]" : "max-w-3xl";
  const columns = recents ? "@3xl:grid @3xl:grid-cols-[minmax(0,1fr)_17rem] @3xl:gap-x-12" : "";
  const setup = (
    <Setup items={items} steps={!recents} foldable={recents}>
      <AccessLine
        visibility={visibility}
        owners={owners ? ownerNames(owners) : []}
        action={
          may("edit")
            ? {
                text: here.visibility.change,
                label: here.visibility.changeLabel,
                heading: here.visibility.heading,
              }
            : undefined
        }
        sheet={() => (
          <ProjectPeople key={`${p.name}:${p.version}`} project={p} onChanged={changed} />
        )}
      />
    </Setup>
  );

  const heading = (
    <>
      <nav aria-label={here.where} className="humagen-conversation-title min-w-0">
        <ol className="flex min-w-0 items-center gap-2 text-aui-sm">
          <li className="shrink-0">
            <Go
              to={href({ page: "projects" })}
              onGo={onOpenAll}
              className="inline-flex min-h-6 items-center rounded-aui text-aui-muted transition-colors pointer-coarse:min-h-11 hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent"
            >
              {words.title}
            </Go>
          </li>
          <li aria-hidden className="shrink-0 text-aui-muted">
            /
          </li>
          <li aria-current="page" className="min-w-0 truncate text-aui-fg">
            {title}
          </li>
        </ol>
      </nav>
      <div className="humagen-conversation-actions flex min-w-0 items-center justify-end gap-1">
        {menu.length > 0 && (
          <span className="relative inline-flex items-center">
            <MoreMenu items={menu} />
            <FlashNote flash={flash} align="right" />
          </span>
        )}
      </div>
    </>
  );

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      <InBar phone={<header className={barHeader}>{heading}</header>}>
        <header className="humagen-conversation-header relative z-(--aui-z-sticky) grid shrink-0 items-center gap-x-4 border-aui-border border-b px-4 py-3 md:px-6">
          {heading}
        </header>
      </InBar>
      <div ref={host} className="@container relative flex min-h-0 flex-1 flex-col">
        <div
          ref={scroller}
          className="humagen-page aui-scroll min-h-0 flex-1 overflow-y-auto overscroll-contain [scrollbar-gutter:stable]"
        >
          <div
            className={`humagen-fade mx-auto flex w-full ${width} flex-col gap-8 px-5 pt-8 md:px-10 ${docked ? "pb-[calc(var(--aui-thread-dock-h,8rem)+1.5rem)]" : "pb-12"}`}
          >
            <div className="flex min-w-0 flex-col gap-1.5">
              <h1 className={`${pageTitle} whitespace-normal break-words`}>{title}</h1>
              {p.description && <p className={pageLede}>{p.description}</p>}
              {standing.length > 0 && (
                // Each fact its own field with a gap between, never a dot (DES-002).
                <p
                  data-standing
                  className="flex flex-wrap gap-x-3 text-aui-xs text-aui-muted tabular-nums"
                >
                  <span className="sr-only">{here.standing.label}: </span>
                  {standing.map((fact, i) => (
                    <span key={fact}>
                      {i > 0 && <span className="sr-only">, </span>}
                      {fact}
                    </span>
                  ))}
                </p>
              )}
              {p.fork?.ready && (
                <p className="text-aui-xs text-aui-muted">
                  {p.fork.source
                    ? defaultCopy.projectFork.origin
                    : defaultCopy.projectFork.originHidden}
                  {p.fork.source && (
                    <>
                      {" "}
                      <Go
                        to={href({ page: "project", name: p.fork.source })}
                        onGo={() => onOpen(p.fork?.source || "")}
                        className="text-aui-accent underline"
                      >
                        {p.fork.source}
                      </Go>
                    </>
                  )}
                </p>
              )}
            </div>
            {(p.archived || p.managed || problem || deleting) && (
              <div className="flex min-w-0 flex-col gap-2">
                {p.archived && (
                  <p className="text-aui-xs text-aui-muted">{defaultCopy.roles.archived}</p>
                )}
                {p.managed && <p className="text-aui-xs text-aui-muted">{words.managed}</p>}
                <Problem message={problem} />
                {deleting && (
                  <Confirm
                    question={defaultCopy.confirm.ask(title)}
                    action={words.deleteProject}
                    onConfirm={() => {
                      setDeleting(false);
                      api
                        .deleteProject(p.name)
                        .then(onDeleted)
                        .catch(fail(setProblem, words.failed.delete));
                    }}
                    onKeep={() => setDeleting(false)}
                  />
                )}
              </div>
            )}
            {recents ? (
              <div className={`flex min-w-0 flex-col gap-8 ${columns}`}>
                {/* First on a phone, folded; beside Recents when there is room. */}
                <aside aria-label={here.side} className="min-w-0 @3xl:col-start-2 @3xl:row-start-1">
                  {setup}
                </aside>
                <div className="flex min-w-0 flex-col gap-6 @3xl:col-start-1 @3xl:row-start-1">
                  {can("runs:read") && (
                    <ProjectActionItems
                      key={p.name}
                      project={p.name}
                      tick={tick}
                      onOpenThread={onOpenThread}
                    />
                  )}
                  <Recents project={p.name} tick={tick} onOpen={onOpenThread} />
                </div>
              </div>
            ) : (
              <>
                <aside aria-label={here.side} className="min-w-0">
                  {setup}
                </aside>
                {can("runs:read") && (
                  <ProjectActionItems
                    key={p.name}
                    project={p.name}
                    tick={tick}
                    onOpenThread={onOpenThread}
                  />
                )}
              </>
            )}
          </div>
        </div>
        {composed && (
          <div className={filled ? "contents" : "hidden"}>
            <ComposerDock ref={dock}>
              <div className={`mx-auto w-full ${width} px-5 pb-3 md:px-10 ${columns}`}>
                <div ref={slot} className="min-w-0">
                  {composer?.(here.composer(title))}
                </div>
              </div>
            </ComposerDock>
          </div>
        )}
      </div>
      <Drawer open={editing} onClose={() => setEditing(false)} title={here.editHeading}>
        <EditProject
          project={p}
          onCancel={() => setEditing(false)}
          onSaved={() => {
            setEditing(false);
            changed();
          }}
        />
      </Drawer>
      <Drawer open={posting} onClose={() => setPosting(false)} title={here.update.heading}>
        <PostUpdate
          project={p}
          action={here.update.post}
          fallback={here.update.failed}
          onCancel={() => setPosting(false)}
          onPosted={() => {
            setPosting(false);
            say(here.update.posted);
            onChanged();
          }}
        />
      </Drawer>
      <Drawer open={reading} onClose={() => setReading(false)} title={here.history.heading}>
        <ProjectHistory project={p} tick={tick} />
      </Drawer>
    </div>
  );
}
