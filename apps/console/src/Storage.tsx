import { defaultCopy } from "@humagen/components";
import { ColumnsIcon, FileIcon, LayersIcon, ScrollTextIcon } from "@humagen/renderweb";
import { useEffect, useState } from "react";
import { ArtifactThumb } from "./ArtifactThumb.tsx";
import { ApiError } from "./api.ts";
import { AgentTag, ItemCard, itemGrid, Tag } from "./cards.tsx";
import { type ProjectRef, readableProject } from "./projects.ts";
import {
  bytes,
  contentUrl,
  deleteProblem,
  type Filter,
  kindWord,
  OVER_LIMIT,
  overLimit,
  transport as platform,
  type StorageTransport,
  type StorageUse,
  type Stored,
  showsInline,
  useStorage,
} from "./storage.ts";
import { UsageMeter } from "./UsageMeter.tsx";
import {
  AgentMark,
  agentOptions,
  ago,
  button,
  Confirm,
  Empty,
  Menu,
  Problem,
  primary,
  rows,
  SearchField,
  SkeletonRows,
  textLink,
} from "./ui.tsx";

const words = defaultCopy.artifactsPage;
/** The tiles' marks, in the order of the starters in the copy. */
const starterIcons = [FileIcon, LayersIcon, ColumnsIcon, ScrollTextIcon];

import { SaveToMyFiles } from "./SaveToMyFiles.tsx";

function artifactCount(count: number): string {
  return `${count} ${count === 1 ? "deliverable" : "deliverables"}`;
}

/** How much is stored, against the limit when there is one, and where it is. */
export function StorageUsed({
  use,
  projectLabel = readableProject,
}: {
  use: StorageUse;
  projectLabel?: (name: string) => string;
}) {
  const top = use.by_project
    .map((project) => ({ ...project, label: projectLabel(project.name) }))
    .sort(
      (a, b) => b.bytes - a.bytes || a.label.localeCompare(b.label) || a.name.localeCompare(b.name),
    )
    .slice(0, 4);
  const label = `Stored, ${artifactCount(use.count)}`;
  return (
    <section
      aria-label="Deliverable storage"
      data-testid="storage-use"
      className="grid min-w-0 grid-cols-1 gap-x-10 gap-y-4 border-[var(--humagen-rule)] border-y py-4 @3xl:grid-cols-2"
    >
      {use.limit_bytes && use.limit_bytes > 0 ? (
        <UsageMeter
          size="header"
          label={label}
          spent={use.used_bytes}
          limit={use.limit_bytes}
          format={bytes}
          testId="storage-meter"
        />
      ) : (
        <div className="flex min-w-0 flex-col gap-1.5">
          <p className="text-aui-xs text-aui-muted">{label}</p>
          <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
            <span className="humagen-display font-semibold text-aui-xl tabular-nums">
              {bytes(use.used_bytes)}
            </span>
            <span className="text-aui-xs text-aui-muted">No limit</span>
          </p>
        </div>
      )}
      {top.length > 0 && (
        <ul
          className="min-w-0 self-start divide-y divide-aui-border"
          aria-label="Storage by project"
        >
          {top.map((project) => (
            <li
              key={project.name}
              className="grid min-w-0 grid-cols-[minmax(0,1fr)_4.5rem_6rem] items-baseline gap-x-2 py-2 first:pt-0 last:pb-0"
            >
              <span className="min-w-0 truncate text-aui-sm" title={project.label}>
                {project.label}
              </span>
              <span className="text-right text-aui-xs tabular-nums text-aui-muted">
                {bytes(project.bytes)}
              </span>
              <span className="text-right text-aui-xs tabular-nums text-aui-muted">
                {artifactCount(project.count)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/** Deleting one version, asked twice: once to start, once to confirm. */
export function DeleteVersion({
  version,
  confirming,
  onAsk,
  onDelete,
  onKeep,
}: {
  version: number;
  confirming: boolean;
  onAsk: () => void;
  onDelete: () => void;
  onKeep: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center gap-3 border-[var(--humagen-rule)] border-t pt-3">
      {confirming ? (
        <Confirm
          question={defaultCopy.confirm.ask(`version ${version} of this deliverable`)}
          action="Delete Version"
          onConfirm={onDelete}
          onKeep={onKeep}
        />
      ) : (
        <button type="button" className={button} onClick={onAsk}>
          Delete
        </button>
      )}
    </div>
  );
}

/** One file, opened: what it is, a look at it where that is safe, its versions, and what it came from. */
export function StoredDetail({
  file,
  versions,
  canDelete,
  onClose,
  onDelete,
  onOpenRun,
  onOpenThread,
  onOpenArtifact,
  projectLabel = readableProject,
}: {
  file: Stored;
  projectLabel?: (name: string) => string;
  /** Every version, newest first. Null while they are being fetched. */
  versions: Stored[] | null;
  canDelete: boolean;
  onClose: () => void;
  onDelete: (file: Stored) => void;
  onOpenRun: (id: string) => void;
  onOpenThread: (id: string) => void;
  onOpenArtifact?: (file: Stored) => void;
}) {
  const [confirming, setConfirming] = useState(false);
  // biome-ignore lint/correctness/useExhaustiveDependencies: a different file starts unconfirmed
  useEffect(() => setConfirming(false), [file.id]);

  return (
    <section
      data-testid="stored-detail"
      aria-label={file.title}
      className="humagen-enter humagen-glass flex flex-col gap-4 rounded-aui-lg p-4"
    >
      <header className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0">
          <h2 className="humagen-display truncate text-aui-lg font-semibold text-aui-fg">
            {file.title}
          </h2>
          <p className="flex flex-wrap items-center gap-x-2 gap-y-1 pt-0.5 text-aui-xs text-aui-muted">
            <span>{kindWord[file.kind]}</span>
            <span>{bytes(file.size)}</span>
            <span>Version {file.version}</span>
            <span className="inline-flex items-center gap-1">
              <AgentMark name={file.agent} size={12} />
              {file.agent}
            </span>
            {file.project && <span>{projectLabel(file.project)}</span>}
            <time dateTime={file.created_at}>{ago(file.created_at)}</time>
          </p>
        </div>
        <div className="flex min-w-0 max-w-full flex-wrap items-center gap-2">
          {onOpenArtifact && (
            <button type="button" className={button} onClick={() => onOpenArtifact(file)}>
              Open in Workspace
            </button>
          )}
          {onOpenArtifact && (
            <SaveToMyFiles
              key={file.id}
              name={file.title.replace(/[\\/]/g, "-")}
              source={{ kind: "artifact", file: file.id, version: file.version }}
            />
          )}
          <a className={primary} href={contentUrl(file.id)} download={file.title}>
            Download
          </a>
          <button type="button" className={button} onClick={onClose}>
            Close
          </button>
        </div>
      </header>

      {file.description && (
        <p className="max-w-[68ch] text-aui-sm text-aui-muted">{file.description}</p>
      )}

      {showsInline(file) ? (
        <img
          src={contentUrl(file.id, true)}
          alt={file.description || file.title}
          className="max-h-96 w-auto max-w-full self-start rounded-aui border border-[var(--humagen-rule)] object-contain"
        />
      ) : file.preview ? (
        <pre
          data-testid="stored-preview"
          className="aui-scroll max-h-72 overflow-auto rounded-aui bg-aui-code p-3 font-aui-mono text-aui-xs text-aui-fg"
        >
          {file.preview}
        </pre>
      ) : (
        <p className="text-aui-sm text-aui-muted">
          Download this file to open it in its native application.
        </p>
      )}

      <p className="flex flex-wrap gap-x-4 gap-y-1 text-aui-xs text-aui-muted">
        <button type="button" className={textLink} onClick={() => onOpenThread(file.thread)}>
          Open the conversation
        </button>
        <button type="button" className={textLink} onClick={() => onOpenRun(file.run)}>
          Open the run
        </button>
        <span className="min-w-0 truncate" title={file.sha256}>
          SHA-256 {file.sha256.slice(0, 12)}
        </span>
      </p>

      <div className="flex flex-col gap-1">
        <h3 className="text-aui-xs text-aui-muted">Versions</h3>
        {versions === null ? (
          <p className="text-aui-sm text-aui-muted">Loading</p>
        ) : (
          <ul className={rows}>
            {versions.map((v) => (
              <li key={v.id} className="flex items-center justify-between gap-3 py-1.5 text-aui-sm">
                <span className="text-aui-fg">
                  Version {v.version}
                  {v.id === file.id && (
                    <span className="pl-2 text-aui-xs text-aui-muted">shown</span>
                  )}
                </span>
                <span className="flex shrink-0 items-center gap-3 text-aui-xs text-aui-muted">
                  <span className="tabular-nums">{bytes(v.size)}</span>
                  <time dateTime={v.created_at}>{ago(v.created_at)}</time>
                  <a className={textLink} href={contentUrl(v.id)} download={v.title}>
                    Download
                  </a>
                </span>
              </li>
            ))}
          </ul>
        )}
      </div>

      {canDelete && (
        <DeleteVersion
          version={file.version}
          confirming={confirming}
          onAsk={() => setConfirming(true)}
          onDelete={() => onDelete(file)}
          onKeep={() => setConfirming(false)}
        />
      )}
    </section>
  );
}

/** The button under the list that loads the next page, while there is one. */
export function StorageMore({
  hasMore,
  loading,
  failed,
  onMore,
}: {
  hasMore: boolean;
  loading: boolean;
  failed: boolean;
  onMore: () => void;
}) {
  if (!hasMore && !loading) return null;
  return (
    <div className="flex justify-center">
      <button
        type="button"
        onClick={onMore}
        disabled={loading}
        className="inline-flex h-6 items-center rounded-full border border-[var(--humagen-rule)] px-2.5 text-aui-xs text-aui-muted transition-colors hover:bg-aui-hover hover:text-aui-fg focus-visible:outline-2 focus-visible:outline-aui-accent disabled:cursor-default"
      >
        {loading ? "Loading" : failed ? "Could not load. Try again" : "See more"}
      </button>
    </div>
  );
}

/** The grid of files, one card each with a picture of what it holds, with the state it is in said plainly when there is nothing to list. */
export function StoredList({
  files,
  selected,
  state,
  narrowed,
  onSelect,
  projectLabel = readableProject,
}: {
  files: Stored[];
  projectLabel?: (name: string) => string;
  selected: string | null;
  state: "ready" | "loading" | "failed";
  /** A filter or a search is on, so an empty list is "no match", not "nothing yet". */
  narrowed: boolean;
  onSelect: (id: string) => void;
}) {
  if (state === "failed")
    return (
      <Empty title="Deliverables could not be loaded">
        It will be tried again when something changes. Reload the page to try now.
      </Empty>
    );
  if (files.length === 0) {
    if (state === "loading") return <SkeletonRows count={5} height="2.5rem" />;
    return narrowed ? (
      <Empty title="No deliverables match">Change the filters or the search to see the rest.</Empty>
    ) : (
      <div className="humagen-glass rounded-aui-lg px-5">
        <Empty title="No deliverables yet">
          When an agent publishes a file from its sandbox, it is kept here with every later version.
          Each one also arrives in your inbox.
        </Empty>
      </div>
    );
  }
  return (
    <ul className={itemGrid} aria-label={defaultCopy.navigation.deliverables}>
      {files.map((f) => (
        <li key={f.id} className="humagen-enter min-w-0" data-testid="stored-row">
          <ItemCard
            media={<ArtifactThumb file={f} />}
            title={f.title}
            current={f.id === selected}
            time={ago(f.created_at)}
            description={f.description}
            facts={
              <>
                <Tag>{kindWord[f.kind]}</Tag>
                <AgentTag name={f.agent} />
                {f.project && <Tag>{projectLabel(f.project)}</Tag>}
                <Tag>v{f.version}</Tag>
                <Tag>{bytes(f.size)}</Tag>
              </>
            }
            onOpen={() => onSelect(f.id)}
          />
        </li>
      ))}
    </ul>
  );
}

/**
 * One tile per kind of file an agent writes natively, each starting a
 * conversation that asks for one, so what is asked for is what can be made.
 * Deliverables and Materials both offer them to someone who may start one.
 */
export function MakeNew({ onStart }: { onStart: (ask: string) => void }) {
  return (
    <section aria-labelledby="artifacts-new" className="flex min-w-0 flex-col gap-2">
      <h2 id="artifacts-new" className="font-medium text-aui-muted text-aui-xs">
        {words.makeNew}
      </h2>
      {/* One tile per file an agent writes natively, so what is asked for is what can be made. */}
      <ul className="grid min-w-0 grid-cols-2 gap-3 @2xl:grid-cols-4">
        {words.starters.map((starter, i) => {
          const Icon = starterIcons[i] ?? FileIcon;
          return (
            <li key={starter.label} className="min-w-0">
              <button
                type="button"
                onClick={() => onStart(starter.ask)}
                className="humagen-glass flex min-h-16 w-full min-w-0 items-center gap-3 rounded-aui-lg px-4 py-3 text-left transition-colors hover:bg-aui-hover focus-visible:outline-2 focus-visible:outline-aui-accent"
              >
                <span className="flex size-9 shrink-0 items-center justify-center rounded-aui border border-aui-border text-aui-muted">
                  <Icon size={18} />
                </span>
                <span className="flex min-w-0 flex-col">
                  <span className="truncate font-medium text-aui-fg text-aui-sm">
                    {starter.label}
                  </span>
                  <span className="truncate text-aui-muted text-aui-xs">{starter.format}</span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}

/**
 * The storage center: every file agents have published, newest first, with
 * how much is stored against the limit. The filters and the search are the
 * platform's, so they reach every file and not only the ones loaded.
 */
export function Storage({
  signal,
  agents,
  projects,
  workspaceName,
  canDelete,
  onOpenRun,
  onOpenThread,
  onOpenArtifact,
  onStart,
  selectedId,
  onSelect,
  via = platform,
}: {
  /** Starts a new session with a request already written, for the tiles that make something new. */
  onStart?: (ask: string) => void;
  /** The artifact that is open, when the address names one. Leave out to let the page keep its own. */
  selectedId?: string | null;
  onSelect?: (id: string | null) => void;
  /** Changes when files may have: the list and the totals are fetched again. */
  signal: unknown;
  agents: string[];
  projects: ProjectRef[];
  workspaceName?: string;
  canDelete: boolean;
  onOpenRun: (id: string) => void;
  onOpenThread: (id: string) => void;
  onOpenArtifact?: (file: Stored) => void;
  via?: StorageTransport;
}) {
  const [filter, setFilter] = useState<Filter>({ project: "", agent: "", kind: "", q: "" });
  const [query, setQuery] = useState("");
  // The search is the platform's. It is sent once typing pauses, not on every key.
  useEffect(() => {
    const timer = window.setTimeout(
      () => setFilter((f) => (f.q === query.trim() ? f : { ...f, q: query.trim() })),
      250,
    );
    return () => window.clearTimeout(timer);
  }, [query]);
  const [own, setOwn] = useState<string | null>(null);
  const selected = selectedId === undefined ? own : selectedId;
  const setSelected = (id: string | null) => {
    if (selectedId === undefined) setOwn(id);
    onSelect?.(id);
  };
  const [resolved, setResolved] = useState<{
    id: string;
    versions: Stored[];
    failed?: boolean;
  } | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const store = useStorage(filter, signal, via);

  const projectLabel = (name: string) => readableProject(name, projects, workspaceName);
  const projectOptions = projects
    .filter((project) => project.name && project.name !== "~")
    .map((project) => ({ value: project.name, label: projectLabel(project.name) }))
    .sort((a, b) => a.label.localeCompare(b.label) || a.value.localeCompare(b.value));
  const matching = resolved?.id === selected ? resolved : null;
  const versions = matching?.versions ?? null;
  // An older version, or one past the loaded pages, is found among its versions.
  const file =
    store.files.find((f) => f.id === selected) ?? versions?.find((v) => v.id === selected) ?? null;
  const narrowed =
    query.trim() !== "" || filter.project !== "" || filter.agent !== "" || filter.kind !== "";
  const over = store.use ? overLimit(store.use) : false;

  useEffect(() => {
    if (!selected) return;
    let on = true;
    via
      .versions(selected)
      .then((v) => on && setResolved({ id: selected, versions: v }))
      .catch((error: unknown) => {
        if (!on) return;
        const unavailable =
          error instanceof ApiError && (error.status === 404 || error.status === 403);
        setResolved({ id: selected, versions: [], failed: !unavailable });
      });
    return () => {
      on = false;
    };
  }, [selected, via]);

  const remove = (f: Stored) => {
    setProblem(null);
    via
      .remove(f.id)
      .then(() => {
        setSelected(null);
        store.reload();
      })
      .catch((e: unknown) => setProblem(deleteProblem(e)));
  };

  return (
    <>
      {over && <Problem message={OVER_LIMIT} />}
      <Problem message={problem} />

      {onStart && !selected && <MakeNew onStart={onStart} />}

      <div className="flex flex-wrap items-center gap-2">
        <SearchField
          label={defaultCopy.savedFiles.searchDeliverables}
          placeholder="Search by title"
          value={query}
          onChange={setQuery}
          className="min-w-56 flex-1"
        />
        <Menu
          label="Project"
          className="w-40"
          value={filter.project}
          options={[{ value: "", label: "Any project" }, ...projectOptions]}
          onChange={(project) => setFilter({ ...filter, project })}
        />
        <Menu
          label="Agent"
          className="w-40"
          value={filter.agent}
          options={agentOptions(agents, "Any agent")}
          onChange={(agent) => setFilter({ ...filter, agent })}
        />
        <Menu
          label="Kind"
          className="w-40"
          value={filter.kind}
          options={[
            { value: "", label: "Any kind" },
            ...Object.entries(kindWord).map(([value, label]) => ({ value, label })),
          ]}
          onChange={(kind) => setFilter({ ...filter, kind })}
        />
      </div>

      {file && (
        <StoredDetail
          file={file}
          projectLabel={projectLabel}
          versions={versions}
          canDelete={canDelete}
          onClose={() => setSelected(null)}
          onDelete={remove}
          onOpenRun={onOpenRun}
          onOpenThread={onOpenThread}
          onOpenArtifact={onOpenArtifact}
        />
      )}
      {selected && !file && matching && (
        <Empty title={matching.failed ? words.openFailed : words.unavailable}>
          <button type="button" className={textLink} onClick={() => setSelected(null)}>
            {words.returnToList}
          </button>
        </Empty>
      )}

      <StoredList
        files={store.files}
        projectLabel={projectLabel}
        selected={selected}
        state={store.failed ? "failed" : store.loading === "first" ? "loading" : "ready"}
        narrowed={narrowed}
        onSelect={setSelected}
      />

      <StorageMore
        hasMore={store.hasMore}
        loading={store.loading === "more"}
        failed={store.moreFailed}
        onMore={store.more}
      />

      {/* With nothing stored and no limit there is nothing to measure. */}
      {store.use && (store.use.count > 0 || !!store.use.limit_bytes) && (
        <StorageUsed use={store.use} projectLabel={projectLabel} />
      )}
    </>
  );
}
