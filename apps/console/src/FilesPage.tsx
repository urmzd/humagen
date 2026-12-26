import { defaultCopy } from "@humagen/components";
import { FileIcon } from "@humagen/renderweb";
import { toast } from "@humagen/renderweb/ui/sonner";
import { useEffect, useState } from "react";
import type {
  FileShare,
  MemoryFiles as Tree,
} from "../../../packages/client/src/generated/types.ts";
import { ApiError, api, type ProjectView, type Source } from "./api.ts";
import { KnowledgePage, type KnowledgeParts } from "./Corpora.tsx";
import { FilterSelect, Tag } from "./cards.tsx";
import { type Column, DataTable } from "./DataTable.tsx";
import { FilterToggle } from "./FilterToggle.tsx";
import { MemoryFiles } from "./MemoryFiles.tsx";
import {
  deliverableFilter,
  deliverablesMatch,
  type FileItem,
  filterOf,
  keepCorpus,
  keepFile,
  kindOfPath,
  type MaterialsFilter,
  narrowed,
} from "./materials.ts";
import { OperationPersonField } from "./OperationPersonField.tsx";
import { readableProject } from "./projects.ts";
import { type FilesWhere, href, type Route } from "./route.ts";
import { MakeNew, StorageMore, StorageUsed, StoredDetail, StoredList } from "./Storage.tsx";
import { savedFiles, sharedFileURL } from "./savedFiles.ts";
import {
  bytes,
  deleteProblem,
  kindWord,
  OVER_LIMIT,
  overLimit,
  type StorageTransport,
  type Stored,
  transport,
  useStorage,
} from "./storage.ts";
import {
  button,
  Confirm,
  Empty,
  field,
  Label,
  LoadMore,
  MoreMenu,
  Page,
  Problem,
  SearchField,
  Section,
  SkeletonRows,
} from "./ui.tsx";

const words = defaultCopy.materials;
const saved = defaultCopy.savedFiles;
type FilesRoute = Extract<Route, { page: "files" }>;
type Go = (route: FilesRoute, opts?: { replace?: boolean }) => void;

/** How many projects' files Everywhere reads; choosing one under Where reads any. */
const PROJECT_READS = 12;
/** File rows shown before Show More. */
const FILE_ROWS = 50;

/** Lists no deliverables: the filters rule every one out. */
const none: StorageTransport = {
  list: async () => ({ artifacts: [], next: null }),
  versions: async () => [],
  remove: async () => {},
  use: () => Promise.reject(new Error("not read")),
};

/**
 * Files, what agents deliver and knowledge, in one place named by
 * `navigation.files`: a search and three filters (where it lives, who made
 * it, what kind it is) over three groups, each item tagged with where it
 * lives. A file of My Files or a project opens in its tree.
 */
export function FilesPage({
  route,
  projects,
  viewer,
  personalProject,
  can,
  agents = [],
  sources = [],
  workspaceName,
  signal,
  onNavigate,
  onOpenCorpus,
  onNewCorpus,
  onOpenRun,
  onOpenThread,
  onOpenArtifact,
  onStart,
  via = transport,
}: {
  route: FilesRoute;
  projects: ProjectView[];
  viewer: string;
  /** The reader's personal project, whose deliverables are theirs. */
  personalProject?: string;
  can: (permission: string) => boolean;
  agents?: string[];
  /** Knowledge sources, for each corpus's freshness and the sources in none. */
  sources?: Source[];
  workspaceName?: string;
  /** Changes when deliverables may have: they are read again. */
  signal?: unknown;
  onNavigate: Go;
  onOpenCorpus: (name: string) => void;
  /** Opens the guide that makes a knowledge base. */
  onNewCorpus: () => void;
  onOpenRun: (id: string) => void;
  onOpenThread: (id: string) => void;
  onOpenArtifact?: (file: Stored) => void;
  /** Start a conversation that asks for a new file, for the Make new tiles; left out for someone who may not. */
  onStart?: (ask: string) => void;
  via?: StorageTransport;
}) {
  const [unsaved, setUnsaved] = useState(false);
  const move: Go = (next, opts) => {
    if (unsaved && !window.confirm(defaultCopy.memoryFiles.leaveDraft)) return;
    setUnsaved(false);
    onNavigate(next, opts);
  };
  const filter = filterOf(route);
  const choices = projects.filter((project) => project.name && !project.personal_owner);
  if (route.file && can("runs:read"))
    return (
      <FileView
        route={route}
        filter={filter}
        choices={choices}
        viewer={viewer}
        canShare={can("runs:write")}
        onNavigate={onNavigate}
        move={move}
        onDraft={setUnsaved}
      />
    );
  const list = (knowledge?: KnowledgeParts) => (
    <MaterialsList
      route={route}
      filter={filter}
      knowledge={knowledge}
      projects={projects}
      choices={choices}
      personalProject={personalProject}
      can={can}
      agents={agents}
      workspaceName={workspaceName}
      signal={signal}
      onNavigate={onNavigate}
      onOpenRun={onOpenRun}
      onOpenThread={onOpenThread}
      onOpenArtifact={onOpenArtifact}
      onStart={onStart}
      via={via}
    />
  );
  if (!can("knowledge:read")) return list();
  return (
    <KnowledgePage
      sources={sources}
      canWrite={can("knowledge:write")}
      onNew={onNewCorpus}
      onOpen={onOpenCorpus}
      keep={keepCorpus(filter)}
      frame={list}
    />
  );
}

/** One file of My Files or of a project, in its tree, with the way back to the list. */
function FileView({
  route,
  filter,
  choices,
  viewer,
  canShare,
  onNavigate,
  move,
  onDraft,
}: {
  route: FilesRoute;
  filter: MaterialsFilter;
  choices: ProjectView[];
  viewer: string;
  canShare: boolean;
  onNavigate: Go;
  move: Go;
  onDraft: (unsaved: boolean) => void;
}) {
  const project = filter.where === "project" ? filter.project : "";
  const title = project
    ? (choices.find((choice) => choice.name === project)?.title ?? project)
    : saved.mine;
  // Back is the whole list, with the search and the other filters kept.
  const back = () =>
    move({ ...route, file: undefined, where: undefined, project: undefined, tab: undefined });
  return (
    <Page title={title} back={{ label: defaultCopy.navigation.files, onClick: back }}>
      {project ? (
        <MemoryFiles
          key={project}
          scope="project-files"
          project={project}
          file={route.file}
          onFile={(file) => onNavigate({ ...route, file })}
          onDraft={onDraft}
          fileActions={(file, version) =>
            canShare && <VerifyVersion file={file} version={version} project={project} />
          }
        />
      ) : (
        <MemoryFiles
          scope="my-files"
          file={route.file}
          onFile={(file) => onNavigate({ ...route, file })}
          onDraft={onDraft}
          fileActions={(file, version) =>
            canShare && (
              <FileActions
                key={JSON.stringify([file, version])}
                file={file}
                version={version}
                projects={choices}
                viewer={viewer}
              />
            )
          }
        />
      )}
    </Page>
  );
}

/** My Files, the projects' files and the versions shared with or by the reader. */
function useFiles(browse: boolean, projectNames: string[], sent: boolean) {
  // Undefined while it is read, null when it could not be.
  const [mine, setMine] = useState<Tree | null>();
  const [incoming, setIncoming] = useState<{ shares: FileShare[]; next: string } | null>();
  const [outgoing, setOutgoing] = useState<FileShare[] | null>();
  const [trees, setTrees] = useState<Record<string, Tree>>();
  const [moreBusy, setMoreBusy] = useState(false);
  const [bump, setBump] = useState(0);
  const key = projectNames.join("\n");

  // biome-ignore lint/correctness/useExhaustiveDependencies: bump is a reason to read again
  useEffect(() => {
    if (!browse) return;
    let live = true;
    api.memoryFiles({ scope: "my-files" }).then(
      (tree) => live && setMine(tree),
      () => live && setMine(null),
    );
    savedFiles.listShares(false).then(
      (page) => live && setIncoming({ shares: page.shares ?? [], next: page.next }),
      () => live && setIncoming(null),
    );
    return () => {
      live = false;
    };
  }, [browse, bump]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: bump is a reason to read again
  useEffect(() => {
    if (!browse || !sent) return;
    let live = true;
    savedFiles.listShares(true).then(
      (page) => live && setOutgoing(page.shares ?? []),
      () => live && setOutgoing(null),
    );
    return () => {
      live = false;
    };
  }, [browse, sent, bump]);
  // biome-ignore lint/correctness/useExhaustiveDependencies: bump is a reason to read again
  useEffect(() => {
    if (!browse) return;
    let live = true;
    const names = key ? key.split("\n") : [];
    setTrees(undefined);
    // A project whose files the reader may not read is left out, not a failure.
    Promise.allSettled(
      names.map((project) => api.memoryFiles({ scope: "project-files", project })),
    ).then((results) => {
      if (!live) return;
      const read: Record<string, Tree> = {};
      results.forEach((result, i) => {
        const name = names[i];
        if (name && result.status === "fulfilled") read[name] = result.value;
      });
      setTrees(read);
    });
    return () => {
      live = false;
    };
  }, [browse, key, bump]);

  const moreShares = async () => {
    if (!incoming?.next || moreBusy) return;
    setMoreBusy(true);
    try {
      const page = await savedFiles.listShares(false, incoming.next);
      setIncoming((was) => ({
        shares: [...(was?.shares ?? []), ...(page.shares ?? [])],
        next: page.next,
      }));
    } catch {
      // The list stays as it was; See More stays to try again.
    } finally {
      setMoreBusy(false);
    }
  };

  const items: FileItem[] = [
    ...(mine?.entries ?? []).map((e) => ({
      key: `mine/${e.path}`,
      path: e.path,
      where: "mine" as const,
      size: e.size,
      kind: kindOfPath(e.path),
    })),
    ...Object.entries(trees ?? {}).flatMap(([project, tree]) =>
      (tree.entries ?? []).map((e) => ({
        key: `project/${project}/${e.path}`,
        path: e.path,
        where: "project" as const,
        project,
        size: e.size,
        kind: kindOfPath(e.path),
      })),
    ),
    ...(incoming?.shares ?? []).map((s) => ({
      key: `shared/${s.id}`,
      path: s.file,
      where: "shared" as const,
      person: s.owner,
      version: s.version,
      share: s.id,
      kind: kindOfPath(s.file),
    })),
    ...(sent ? (outgoing ?? []) : []).map((s) => ({
      key: `sent/${s.id}`,
      path: s.file,
      where: "sent" as const,
      person: s.recipient,
      version: s.version,
      share: s.id,
      kind: kindOfPath(s.file),
    })),
  ];
  return {
    mine,
    setMine,
    items,
    loading:
      browse &&
      (mine === undefined ||
        incoming === undefined ||
        trees === undefined ||
        (sent && outgoing === undefined)),
    failed: browse && (mine === null || incoming === null || (sent && outgoing === null)),
    sharesNext: incoming?.next ?? "",
    moreShares,
    moreBusy,
    reload: () => setBump((n) => n + 1),
  };
}

function MaterialsList({
  route,
  filter,
  knowledge,
  projects,
  choices,
  personalProject,
  can,
  agents,
  workspaceName,
  signal,
  onNavigate,
  onOpenRun,
  onOpenThread,
  onOpenArtifact,
  onStart,
  via,
}: {
  route: FilesRoute;
  filter: MaterialsFilter;
  /** Knowledge's parts, for a reader who may read it. */
  knowledge?: KnowledgeParts;
  projects: ProjectView[];
  choices: ProjectView[];
  personalProject?: string;
  can: (permission: string) => boolean;
  agents: string[];
  workspaceName?: string;
  signal?: unknown;
  onNavigate: Go;
  onOpenRun: (id: string) => void;
  onOpenThread: (id: string) => void;
  onOpenArtifact?: (file: Stored) => void;
  onStart?: (ask: string) => void;
  via: StorageTransport;
}) {
  const browse = can("runs:read");
  const readsDeliverables = can("artifacts:read");
  const canShare = can("runs:write");
  const isNarrowed = narrowed(filter);
  // Knowledge alone narrows nothing out of knowledge: the old Knowledge and
  // Context entries open it, and its sources in no corpus are knowledge too.
  const narrowedInKnowledge = narrowed({
    ...filter,
    kind: filter.kind === "knowledge" ? "" : filter.kind,
  });
  const [problem, setProblem] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);
  const [filtering, setFiltering] = useState(false);
  const [limit, setLimit] = useState(FILE_ROWS);
  const [revoking, setRevoking] = useState<FileItem | null>(null);

  // Every change of filter keeps the others and closes an open deliverable.
  const base: FilesRoute = {
    page: "files",
    q: route.q || undefined,
    where: filter.where || undefined,
    project: filter.project || undefined,
    by: filter.by || undefined,
    kind: filter.kind || undefined,
  };
  const set = (change: Partial<FilesRoute>, replace = false) =>
    onNavigate({ ...base, ...change }, { replace });

  // Files.
  const anyProject = !filter.where || (filter.where === "project" && !filter.project);
  const projectNames =
    filter.where === "project" && filter.project
      ? [filter.project]
      : anyProject
        ? choices.slice(0, PROJECT_READS).map((choice) => choice.name)
        : [];
  const unread = anyProject ? Math.max(0, choices.length - PROJECT_READS) : 0;
  const files = useFiles(browse, projectNames, filter.where === "sent");
  const fileRows = files.items.filter(keepFile(filter));
  const projectLabel = (name: string) => readableProject(name, projects, workspaceName);

  // Deliverables: the platform searches and filters them, once typing pauses.
  const [q, setQ] = useState(filter.q);
  useEffect(() => {
    const timer = window.setTimeout(() => setQ(filter.q), 250);
    return () => window.clearTimeout(timer);
  }, [filter.q]);
  const showsDeliverables = readsDeliverables && deliverablesMatch(filter, personalProject);
  const store = useStorage(
    deliverableFilter(filter, q, personalProject),
    signal,
    showsDeliverables ? via : none,
  );
  const selected = readsDeliverables ? (route.artifact ?? null) : null;
  const [resolved, setResolved] = useState<{
    id: string;
    versions: Stored[];
    failed?: boolean;
  } | null>(null);
  useEffect(() => {
    if (!selected) return;
    let on = true;
    via
      .versions(selected)
      .then((versions) => on && setResolved({ id: selected, versions }))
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
  const matching = resolved?.id === selected ? resolved : null;
  const versions = matching?.versions ?? null;
  const artifact = selected
    ? (store.files.find((f) => f.id === selected) ??
      versions?.find((v) => v.id === selected) ??
      null)
    : null;
  const removeArtifact = (file: Stored) => {
    setProblem(null);
    via
      .remove(file.id)
      .then(() => {
        set({});
        store.reload();
      })
      .catch((e: unknown) => setProblem(deleteProblem(e)));
  };

  const upload = async (file: File) => {
    const tree = files.mine;
    if (!tree || uploading) return;
    setUploading(true);
    setProblem(null);
    try {
      if (tree.entries?.some((entry) => entry.path === file.name)) throw new Error(words.exists);
      files.setMine(await savedFiles.upload({ scope: "my-files" }, file, tree.version));
      toast.success(words.uploaded(file.name));
    } catch (error) {
      setProblem(error instanceof Error ? error.message : saved.failed);
    } finally {
      setUploading(false);
    }
  };
  const revoke = async (item: FileItem) => {
    if (!item.share) return;
    setRevoking(null);
    try {
      await savedFiles.revoke(item.share);
      files.reload();
    } catch (error) {
      setProblem(error instanceof Error ? error.message : saved.failed);
    }
  };

  const knowledgeShown = !!knowledge && knowledge.shown.length > 0;
  // Sources in no corpus are offered while nothing but Knowledge narrows the list.
  const unfiled = !narrowedInKnowledge ? knowledge?.unfiled : null;
  const deliverablesShown = showsDeliverables && store.files.length > 0;
  const loading =
    (!!knowledge && knowledge.corpora === null) ||
    files.loading ||
    (showsDeliverables && store.loading === "first" && store.files.length === 0);
  const failed = !!knowledge?.problem || files.failed || (showsDeliverables && store.failed);
  const anything = knowledgeShown || !!unfiled || fileRows.length > 0 || deliverablesShown;

  const where = filter.where === "project" ? `project:${filter.project}` : filter.where;
  const whereOptions = [
    { value: "", label: words.everywhere },
    { value: "mine", label: words.mine },
    { value: "shared", label: words.sharedWithMe },
    { value: "sent", label: words.sharedByMe },
    ...(choices.length > 0 ? [{ value: "project:", label: words.anyProject }] : []),
    ...choices.map((choice) => ({
      value: `project:${choice.name}`,
      label: choice.title ?? choice.name,
    })),
  ];
  const byOptions = [
    { value: "", label: words.anyone },
    { value: "me", label: words.me },
    ...(readsDeliverables
      ? [
          { value: "agents", label: words.anyAgent },
          ...agents.map((name) => ({ value: `agent:${name}`, label: words.agent(name) })),
        ]
      : []),
  ];
  const kindOptions = [
    { value: "", label: words.anyKind },
    ...(knowledge ? [{ value: "knowledge", label: words.knowledge }] : []),
    ...(browse || readsDeliverables
      ? Object.entries(kindWord).map(([value, label]) => ({ value, label }))
      : []),
  ];

  const uploadAction =
    browse && files.mine?.can_write ? (
      <label
        className={`${button} focus-within:outline-2 focus-within:outline-aui-accent`}
        aria-disabled={uploading || undefined}
      >
        {saved.upload}
        <input
          type="file"
          aria-label={saved.upload}
          className="sr-only"
          disabled={uploading}
          onChange={(event) => {
            const file = event.currentTarget.files?.[0];
            event.currentTarget.value = "";
            if (file) void upload(file);
          }}
        />
      </label>
    ) : null;
  // New Corpus is the page's main action, last, at the top right.
  const actions =
    uploadAction || knowledge?.newCorpus ? (
      <>
        {uploadAction}
        {knowledge?.newCorpus}
      </>
    ) : undefined;

  const columns: Column<FileItem>[] = [
    {
      name: words.columns.name,
      cell: (item) => (
        <span className="inline-flex min-w-0 max-w-full items-center gap-2 align-middle">
          <FileIcon size={14} className="shrink-0 text-aui-muted" />
          <span className="min-w-0 truncate">{item.path}</span>
        </span>
      ),
    },
    {
      name: words.columns.where,
      cell: (item) => (
        <Tag>
          {item.where === "mine"
            ? words.mine
            : item.where === "project"
              ? projectLabel(item.project ?? "")
              : item.where === "shared"
                ? words.from(item.person ?? "")
                : words.to(item.person ?? "")}
        </Tag>
      ),
    },
    { name: words.columns.kind, cell: (item) => kindWord[item.kind], hide: "sm" },
    {
      name: words.columns.size,
      cell: (item) => (item.size === undefined ? "" : bytes(item.size)),
      hide: "md",
      className: "whitespace-nowrap tabular-nums",
    },
  ];
  const linkOf = (item: FileItem) => {
    if (item.share && item.where === "shared") {
      const url = sharedFileURL(item.share);
      return { href: url, onOpen: () => window.location.assign(url) };
    }
    const to: FilesRoute =
      item.where === "project"
        ? { ...base, where: "project", project: item.project, file: item.path }
        : { ...base, where: "mine", project: undefined, file: item.path };
    return { href: href(to), onOpen: () => onNavigate(to) };
  };

  return (
    <Page title={defaultCopy.navigation.files} actions={actions}>
      <div className="flex flex-wrap items-center gap-2 sm:gap-3">
        <SearchField
          label={words.search}
          placeholder={words.searchHint}
          value={route.q ?? ""}
          // Typing replaces the address, so Back leaves the page rather than each letter.
          onChange={(text) => set({ q: text || undefined }, true)}
          className="min-w-0 flex-1 sm:w-72 sm:flex-none"
        />
        <FilterToggle
          on={[where, filter.by, filter.kind].filter(Boolean).length}
          open={filtering}
          onToggle={() => setFiltering((open) => !open)}
        />
        <div
          className={`${filtering ? "grid" : "hidden"} w-full grid-cols-3 gap-2 max-sm:[&_button]:w-full max-sm:[&_button]:min-w-0 sm:contents`}
        >
          <FilterSelect
            label={words.where}
            value={where}
            options={whereOptions}
            onChange={(value) =>
              set(
                value.startsWith("project:")
                  ? { where: "project", project: value.slice(8) || undefined }
                  : { where: (value || undefined) as FilesWhere | undefined, project: undefined },
              )
            }
          />
          <FilterSelect
            label={words.madeBy}
            value={filter.by}
            options={byOptions}
            onChange={(value) => set({ by: value || undefined })}
          />
          <FilterSelect
            label={words.kind}
            value={filter.kind}
            options={kindOptions}
            onChange={(value) => set({ kind: value || undefined })}
          />
        </div>
      </div>
      <Problem message={problem} />
      <Problem message={knowledge?.problem ?? null} />
      <Problem
        message={files.failed ? words.filesFailed : null}
        action={
          <button type="button" className={button} onClick={files.reload}>
            {saved.retry}
          </button>
        }
      />
      <Problem message={showsDeliverables && store.failed ? words.deliverablesFailed : null} />
      {showsDeliverables && store.use && overLimit(store.use) && <Problem message={OVER_LIMIT} />}

      {/* A file an agent can make, one press away, where deliverables are listed. */}
      {onStart && showsDeliverables && !selected && <MakeNew onStart={onStart} />}

      {artifact && (
        <StoredDetail
          file={artifact}
          projectLabel={projectLabel}
          versions={versions}
          canDelete={can("artifacts:write")}
          onClose={() => set({})}
          onDelete={removeArtifact}
          onOpenRun={onOpenRun}
          onOpenThread={onOpenThread}
          onOpenArtifact={onOpenArtifact}
        />
      )}
      {selected && !artifact && matching && (
        <Empty
          title={
            matching.failed
              ? defaultCopy.artifactsPage.openFailed
              : defaultCopy.artifactsPage.unavailable
          }
        >
          <button type="button" className={button} onClick={() => set({})}>
            {defaultCopy.artifactsPage.returnToList}
          </button>
        </Empty>
      )}

      {knowledge && (knowledgeShown || unfiled) && (
        <Section
          title={words.knowledge}
          count={knowledge.shown.length}
          hint={words.knowledgeHint}
          actions={knowledge.graph}
        >
          {knowledgeShown && knowledge.cards}
          {unfiled}
        </Section>
      )}

      {fileRows.length > 0 && (
        <Section title={words.files} count={fileRows.length} hint={words.filesHint}>
          {revoking && (
            <Confirm
              question={words.revokeAsk(revoking.path, revoking.person ?? "")}
              action={words.revoke}
              onKeep={() => setRevoking(null)}
              onConfirm={() => void revoke(revoking)}
            />
          )}
          <DataTable
            label={words.files}
            rows={fileRows.slice(0, limit)}
            rowKey={(item) => item.key}
            columns={columns}
            link={linkOf}
            control={
              filter.where === "sent" && canShare
                ? (item) => (
                    <MoreMenu
                      describedBy={item.path}
                      items={[
                        {
                          label: words.revoke,
                          destructive: true,
                          onSelect: () => setRevoking(item),
                        },
                      ]}
                    />
                  )
                : undefined
            }
            controlLabel={words.revoke}
          />
          {fileRows.length > limit && (
            <LoadMore
              busy={false}
              onMore={() => setLimit((n) => n + FILE_ROWS)}
              label={words.showMore}
            />
          )}
          {filter.where === "shared" && files.sharesNext && fileRows.length <= limit && (
            <LoadMore busy={files.moreBusy} onMore={() => void files.moreShares()} />
          )}
          {unread > 0 && <p className="text-aui-muted text-aui-xs">{words.moreProjects(unread)}</p>}
        </Section>
      )}

      {deliverablesShown && (
        <Section
          title={words.deliverables}
          count={store.hasMore ? undefined : store.files.length}
          hint={words.deliverablesHint}
        >
          <StoredList
            files={store.files}
            projectLabel={projectLabel}
            selected={selected}
            state="ready"
            narrowed={isNarrowed}
            onSelect={(id) => set({ artifact: id })}
          />
          <StorageMore
            hasMore={store.hasMore}
            loading={store.loading === "more"}
            failed={store.moreFailed}
            onMore={store.more}
          />
          {store.use && (store.use.count > 0 || !!store.use.limit_bytes) && (
            <StorageUsed use={store.use} projectLabel={projectLabel} />
          )}
        </Section>
      )}

      {loading ? (
        <SkeletonRows count={anything ? 2 : 4} />
      ) : (
        !anything &&
        !failed &&
        (narrowedInKnowledge ? (
          // Something exists, and the search or a filter hides it: one way back.
          <Empty title={words.noMatch}>
            <button
              type="button"
              className={button}
              onClick={() => onNavigate({ page: "files" }, { replace: true })}
            >
              {words.clear}
            </button>
          </Empty>
        ) : (
          // Nothing yet: Upload File and New Corpus wait at the top right.
          <Empty title={words.empty}>
            Files, knowledge and deliverables from your projects appear here.
          </Empty>
        ))
      )}
      {knowledge?.sheets}
    </Page>
  );
}

function VerifyVersion({
  file,
  version,
  project,
}: {
  file: string;
  version: number;
  project?: string;
}) {
  return (
    <a className={button} href={href({ page: "new", verify: { file, version, project } })}>
      {saved.verify}
    </a>
  );
}

function FileActions({
  file,
  version,
  projects,
  viewer,
}: {
  file: string;
  version: number;
  projects: ProjectView[];
  viewer: string;
}) {
  const [action, setAction] = useState<"share" | "publish">();
  const [recipient, setRecipient] = useState("");
  const [project, setProject] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  async function submit() {
    if (busy || !action) return;
    setBusy(true);
    setError("");
    try {
      if (action === "share") {
        await savedFiles.share(recipient, file, version);
        setNotice(saved.sharedVersion);
      } else {
        await savedFiles.copy({ scope: "project-files", project }, file, {
          kind: "my-files",
          file,
          version,
        });
        setNotice(saved.published);
      }
      setAction(undefined);
    } catch (error) {
      setError(error instanceof Error ? error.message : saved.failed);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <VerifyVersion file={file} version={version} />
      <button
        type="button"
        className={button}
        onClick={() => {
          setAction("share");
          setNotice("");
          setError("");
        }}
      >
        {saved.share}
      </button>
      {projects.length > 0 && (
        <button
          type="button"
          className={button}
          onClick={() => {
            setAction("publish");
            setNotice("");
            setError("");
          }}
        >
          {saved.publish}
        </button>
      )}
      {action && (
        <form
          className="grid w-full gap-3 rounded-aui border border-aui-border p-3"
          onSubmit={(event) => {
            event.preventDefault();
            void submit();
          }}
        >
          {action === "share" ? (
            <>
              <p className="text-sm text-aui-muted">{saved.shareNote}</p>
              <OperationPersonField
                label={saved.shareFind}
                value={recipient}
                disabled={busy}
                onChange={setRecipient}
              />
            </>
          ) : (
            <Label text={saved.projectPick}>
              <select
                className={field}
                value={project}
                disabled={busy}
                onChange={(event) => setProject(event.target.value)}
              >
                <option value="">{saved.projectPick}</option>
                {projects.map((project) => (
                  <option key={project.name} value={project.name}>
                    {project.title ?? project.name}
                  </option>
                ))}
              </select>
            </Label>
          )}
          <Problem message={error || null} />
          <div className="flex flex-wrap gap-2">
            <button
              type="submit"
              className={button}
              disabled={
                busy || (action === "share" ? !recipient || recipient === viewer : !project)
              }
            >
              {action === "share" ? saved.share : saved.publish}
            </button>
            <button
              type="button"
              className={button}
              disabled={busy}
              onClick={() => setAction(undefined)}
            >
              {defaultCopy.memoryFiles.cancel}
            </button>
          </div>
        </form>
      )}
      {notice && (
        <p role="status" className="w-full text-sm text-aui-muted">
          {notice}
        </p>
      )}
    </>
  );
}
