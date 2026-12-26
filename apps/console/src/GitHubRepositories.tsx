import { defaultCopy } from "@humagen/components";
import { SearchIcon } from "@humagen/renderweb";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { toast } from "@humagen/renderweb/ui/sonner";
import { type FormEvent, useCallback, useEffect, useState } from "react";
import type {
  GitHubRepoAutoReview,
  GitHubRepoContext,
  GitHubRepository,
  GitHubRepositoryContextPreview,
  GitHubRepositoryInput,
  LibrarySkill,
  GitHubRepositories as Repositories,
  RepositorySkillImport,
} from "../../../packages/client/src/generated/types.ts";
import { api, type Client, call } from "./api.ts";
import { reachable } from "./appFacts.ts";
import { builtinIn, readBuiltins, type StorePackage } from "./builtin.ts";
import { follow, Pill, Tag } from "./cards.tsx";
import { DataTable } from "./DataTable.tsx";
import { type ImportProject, RepositoryGuidancePreview } from "./RepositoryGuidancePreview.tsx";
import { href, type Route } from "./route.ts";
import { button, card, field, Label, Page, Problem, primary, SkeletonRows, Switch } from "./ui.tsx";
import { readWorkers, workers } from "./workers.ts";

const words = defaultCopy.githubRepos;

/** What a repository has Humagen do about failing CI, "off" when it sets nothing. */
type CIFixes = "off" | "suggest" | "fix";

/** A repository of a GitHub app, as owner and name path segments. */
function at(client: string, repo: string): string {
  const [owner = "", name = ""] = repo.split("/");
  return `/api/v1/clients/${encodeURIComponent(client)}/repositories/${encodeURIComponent(owner)}/${encodeURIComponent(name)}`;
}

/** The API this page reads and writes, kept with it so Home does not load it. */
const repos = {
  list: (client: string) =>
    call<Repositories>("GET", `/api/v1/clients/${encodeURIComponent(client)}/repositories`),
  get: (client: string, repo: string) => call<GitHubRepository>("GET", at(client, repo)),
  guidance: (client: string, repo: string) =>
    call<GitHubRepositoryContextPreview>("GET", `${at(client, repo)}/context`),
  importSkill: (
    client: string,
    repo: string,
    name: string,
    input: Omit<RepositorySkillImport, "name">,
  ) => call<LibrarySkill>("POST", `${at(client, repo)}/skill-imports`, { ...input, name }),
  save: (client: string, repo: string, input: GitHubRepositoryInput) =>
    call<GitHubRepository>("PUT", at(client, repo), input),
  reset: (client: string, repo: string, version: number) =>
    call<GitHubRepository>("DELETE", `${at(client, repo)}?version=${version}`),
};

type Review = "off" | "opened" | "pushes" | "both";

function reviewOf(a: GitHubRepoAutoReview): Review {
  return a.opened && a.pushes ? "both" : a.opened ? "opened" : a.pushes ? "pushes" : "off";
}

function autoReviewOf(r: Review): GitHubRepoAutoReview {
  return { opened: r === "opened" || r === "both", pushes: r === "pushes" || r === "both" };
}

const agentWords = (agent?: string) => (agent ? `@${agent}` : words.noAgent);

/**
 * A GitHub app's repositories, a section of its page: each one it covers,
 * what applies there, and, opened, a page of that repository's own settings.
 * A repository with no settings follows the app, whose defaults a deployment
 * may set from its environment.
 */
export function GitHubRepositories({
  client,
  slug = client,
  repo,
  canWrite,
  importProjects,
  onNavigate,
}: {
  /** The app's id, which the API takes. */
  client: string;
  /** The app's name in an address. */
  slug?: string;
  repo?: string;
  canWrite: boolean;
  importProjects?: ImportProject[];
  onNavigate: (route: Route) => void;
}) {
  return repo ? (
    <RepositorySettings
      key={`${client}/${repo}`}
      client={client}
      slug={slug}
      repo={repo}
      canWrite={canWrite}
      importProjects={importProjects}
      onNavigate={onNavigate}
    />
  ) : (
    <RepositoryList key={client} client={client} slug={slug} onNavigate={onNavigate} />
  );
}

function RepositoryList({
  client,
  slug,
  onNavigate,
}: {
  client: string;
  slug: string;
  onNavigate: (route: Route) => void;
}) {
  const [data, setData] = useState<Repositories | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const load = useCallback(() => {
    setProblem(null);
    setData(null);
    repos
      .list(client)
      .then(setData)
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : words.failed));
  }, [client]);
  useEffect(load, [load]);
  const q = query.trim().toLowerCase();
  const rows = (data?.repositories ?? []).filter(
    (r) => !q || r.repository.toLowerCase().includes(q),
  );
  const open = (r: GitHubRepository): Route => ({
    page: "repositories",
    client: slug,
    repo: r.repository,
  });
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {problem ? (
        <Problem
          message={problem}
          action={
            <button type="button" className={button} onClick={load}>
              {words.retry}
            </button>
          }
        />
      ) : data === null ? (
        <SkeletonRows count={5} height="2.75rem" />
      ) : data.repositories.length === 0 ? (
        <div className="flex flex-col items-start gap-4 py-10">
          <p className="humagen-display text-aui-lg font-medium text-aui-fg">{words.empty}</p>
          <button type="button" className={button} onClick={load}>
            {words.checkAgain}
          </button>
        </div>
      ) : (
        <>
          {!data.listed && <p className="text-aui-sm text-aui-muted">{words.notListed}</p>}
          {data.repositories.length > 8 && (
            <label className="flex h-9 min-w-0 max-w-md items-center gap-2 rounded-aui border border-aui-border bg-aui-bg px-3 text-aui-muted transition-colors focus-within:border-aui-fg pointer-coarse:h-11">
              <SearchIcon size={14} />
              <input
                type="search"
                aria-label={words.search}
                placeholder={words.search}
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                className="min-w-0 flex-1 bg-transparent text-aui-sm text-aui-fg outline-none placeholder:text-aui-muted"
              />
            </label>
          )}
          {rows.length === 0 ? (
            <output className="block text-aui-sm text-aui-muted">{words.noMatch}</output>
          ) : (
            <DataTable
              label={words.title}
              rows={rows}
              rowKey={(r) => r.repository.toLowerCase()}
              columns={[
                {
                  name: words.columns.repository,
                  cell: (r) => (
                    <span className="flex min-w-0 items-center gap-2">
                      <span className="truncate">{r.repository}</span>
                      {r.settings && (
                        <span className="hidden shrink-0 sm:inline-flex">
                          <Tag>{words.custom}</Tag>
                        </span>
                      )}
                    </span>
                  ),
                },
                {
                  name: words.columns.review,
                  // A table cell keeps to one line by default; this one
                  // wraps, so a phone row ends inside the page.
                  className: "max-sm:whitespace-normal",
                  cell: (r) => <span>{words.review[reviewOf(r.auto_review)]}</span>,
                },
                {
                  name: words.columns.agent,
                  hide: "sm",
                  cell: (r) => <span className="whitespace-nowrap">{agentWords(r.agent)}</span>,
                },
                {
                  name: words.columns.reads,
                  hide: "md",
                  cell: (r) => (
                    <span className="whitespace-nowrap">
                      {r.cross_surface_reads ? words.readable : words.ownRuns}
                    </span>
                  ),
                },
              ]}
              link={(r) => ({ href: href(open(r)), onOpen: () => onNavigate(open(r)) })}
            />
          )}
          {data.truncated && <p className="text-aui-xs text-aui-muted">{words.truncated}</p>}
        </>
      )}
    </div>
  );
}

/**
 * Whether an agent is a built-in one the workspace has not added: automatic
 * review with such an agent reviews nothing.
 */
const notAdded = (packages: StorePackage[] | null, agent: string) =>
  !!builtinIn(packages)?.agents.some((a) => a.name === agent && !a.installed && !a.taken);

function RepositorySettings({
  client,
  slug,
  repo,
  canWrite,
  importProjects,
  onNavigate,
}: {
  client: string;
  slug: string;
  repo: string;
  canWrite: boolean;
  importProjects?: ImportProject[];
  onNavigate: (route: Route) => void;
}) {
  const [view, setView] = useState<GitHubRepository | null>(null);
  const [defaults, setDefaults] = useState<Repositories["defaults"] | null>(null);
  const [app, setApp] = useState<Client | null>(null);
  const [agents, setAgents] = useState<string[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const [conflict, setConflict] = useState(false);
  const [busy, setBusy] = useState(false);
  const [review, setReview] = useState<Review | "">("");
  const [ciFixes, setCiFixes] = useState<CIFixes>("off");
  const [agent, setAgent] = useState("");
  const [instructions, setInstructions] = useState("");
  const [reads, setReads] = useState<string[]>([]);
  const [guidance, setGuidance] = useState<GitHubRepoContext | null>();
  const [crossSurface, setCrossSurface] = useState(true);
  const fill = (v: GitHubRepository) => {
    const s = v.settings;
    setView(v);
    setReview(s?.auto_review ? reviewOf(s.auto_review) : "");
    setCiFixes(s?.ci_fixes ?? "off");
    setAgent(s?.agent ?? "");
    setInstructions(s?.instructions ?? "");
    setReads(s?.reads ?? []);
    setGuidance(undefined);
    // This app's own setting; whether the workspace keeps it is kept_by.
    setCrossSurface(s?.cross_surface_reads !== false);
  };
  const load = useCallback(() => {
    setProblem(null);
    setConflict(false);
    setView(null);
    repos
      .get(client, repo)
      .then(fill)
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : words.failed));
    repos
      .list(client)
      .then((r) => setDefaults(r.defaults))
      .catch(() => setDefaults(null));
    api
      .clients()
      .then((r) => setApp(r.clients.find((c) => c.id === client) ?? null))
      .catch(() => setApp(null));
  }, [client, repo]);
  useEffect(load, [load]);
  useEffect(() => {
    if (!canWrite) return;
    let live = true;
    // A platform role takes no work, so a repository's agent is never one.
    readWorkers()
      .then((names) => live && setAgents(names))
      .catch(() => live && setAgents([]));
    return () => {
      live = false;
    };
  }, [canWrite]);
  // Which built-in agents the workspace has, to say when the one that reviews is missing.
  const [packages, setPackages] = useState<StorePackage[] | null>(null);
  useEffect(() => {
    let live = true;
    readBuiltins()
      .then((all) => live && setPackages(all))
      .catch(() => live && setPackages(null));
    return () => {
      live = false;
    };
  }, []);
  const list: Route = { page: "app", surface: "github", app: slug, section: "repositories" };
  const act = async (fn: () => Promise<GitHubRepository>, done: string) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    setConflict(false);
    try {
      fill(await fn());
      toast.success(done);
    } catch (e) {
      const message = e instanceof Error ? e.message : words.failed;
      if (/changed since/i.test(message)) setConflict(true);
      else setProblem(message);
    } finally {
      setBusy(false);
    }
  };
  const save = (event: FormEvent) => {
    event.preventDefault();
    if (!view) return;
    void act(
      () =>
        repos.save(client, repo, {
          version: view.version,
          auto_review: review ? autoReviewOf(review) : undefined,
          agent,
          instructions,
          reads: reads as ("pull_diff" | "linked_issues")[],
          repo_context: guidance,
          cross_surface_reads: crossSurface,
          // Left out is off, so it is always said.
          ci_fixes: ciFixes,
          // Not shown here, so saved as it was read.
          approve: view.settings?.approve === "never" ? "never" : undefined,
        }),
      words.form.saved,
    );
  };
  const reset = () => {
    if (!view?.settings) return;
    void act(() => repos.reset(client, repo, view.version), words.form.wasReset);
  };
  const choices = workers(reachable(app, agents));
  // Automatic review is on here, as the form stands, while the agent that
  // reviews is a built-in one the workspace has not added (RFC 0019).
  const reviewing = review
    ? review !== "off"
    : !!view && reviewOf(defaults?.auto_review ?? view.auto_review) !== "off";
  const reviewer = agent || defaults?.agent || view?.agent || "";
  const missing = reviewing && !!reviewer && notAdded(packages, reviewer);
  // One that is no built-in agent any more, or was retired: nothing to add.
  const gone = reviewing && !!reviewer && agents.length > 0 && !agents.includes(reviewer);
  const store: Route = { page: "agent-store" };
  // Pushing is the app's own switch; without it a fix is only suggested.
  const noPush = ciFixes === "fix" && !!app && app.github?.push_pull_requests !== true;
  const appPage: Route = { page: "app", surface: "github", app: slug };
  // Other apps that keep this repository to its own runs: then it is kept in
  // the whole workspace, whatever this app's switch says.
  const others = (view?.kept_by ?? []).filter((name) => name !== app?.name);
  const appReview = defaults ? words.review[reviewOf(defaults.auto_review)] : "…";
  const appAgent = defaults ? agentWords(defaults.agent) : "…";
  const effectiveGuidance =
    (guidance === undefined ? view?.repo_context : (guidance ?? defaults?.repo_context)) ?? {};
  const customGuidance = guidance === undefined ? view?.settings?.repo_context : guidance;
  const toggleRead = (read: string, on: boolean) =>
    setReads((prev) => (on ? [...new Set([...prev, read])] : prev.filter((r) => r !== read)));
  return (
    <Page
      narrow
      title={repo}
      back={[
        {
          label: app?.name ?? defaultCopy.installedApps.surfaces.github,
          onClick: () => onNavigate(appPage),
        },
        { label: words.title, onClick: () => onNavigate(list) },
      ]}
    >
      {problem && !view ? (
        <Problem
          message={problem}
          action={
            <button type="button" className={button} onClick={load}>
              {words.retry}
            </button>
          }
        />
      ) : view === null ? (
        <SkeletonRows count={6} height="2.5rem" />
      ) : (
        <form aria-label={repo} onSubmit={save} className="flex min-w-0 max-w-2xl flex-col gap-5">
          {!canWrite && <p className="text-aui-sm text-aui-muted">{words.form.readOnly}</p>}
          <Problem message={problem} />
          {conflict && (
            <Problem
              message={words.form.conflict}
              action={
                <button type="button" className={button} onClick={load}>
                  {words.form.reload}
                </button>
              }
            />
          )}
          <fieldset disabled={!canWrite || busy} className="flex min-w-0 flex-col gap-5">
            <div className="grid min-w-0 gap-4 sm:grid-cols-2">
              <Label text={words.form.review}>
                <NativeSelect
                  value={review}
                  onChange={(e) => setReview(e.target.value as Review | "")}
                >
                  <NativeSelectOption value="">{words.follow(appReview)}</NativeSelectOption>
                  {(["off", "opened", "pushes", "both"] as const).map((r) => (
                    <NativeSelectOption key={r} value={r}>
                      {words.review[r]}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Label>
              <Label text={words.form.agent}>
                <NativeSelect value={agent} onChange={(e) => setAgent(e.target.value)}>
                  <NativeSelectOption value="">{words.follow(appAgent)}</NativeSelectOption>
                  {agent && !choices.includes(agent) && (
                    <NativeSelectOption value={agent}>@{agent}</NativeSelectOption>
                  )}
                  {choices.map((a) => (
                    <NativeSelectOption key={a} value={a}>
                      @{a}
                    </NativeSelectOption>
                  ))}
                </NativeSelect>
              </Label>
            </div>
            {(missing || gone) && (
              <div className="flex flex-wrap items-center gap-3">
                <Pill tone="warn">{words.notInstalled(reviewer)}</Pill>
                {canWrite && missing && (
                  <a
                    href={href(store)}
                    onClick={(event) => follow(event, () => onNavigate(store))}
                    className={button}
                  >
                    {words.install}
                  </a>
                )}
              </div>
            )}
            <Label text={words.form.ciFixes}>
              <NativeSelect value={ciFixes} onChange={(e) => setCiFixes(e.target.value as CIFixes)}>
                {(["off", "suggest", "fix"] as const).map((c) => (
                  <NativeSelectOption key={c} value={c}>
                    {words.ciFixes[c]}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Label>
            {noPush && (
              <div className="flex flex-wrap items-center gap-3">
                <Pill tone="warn">{words.ciNoPush}</Pill>
                {canWrite && (
                  <a
                    href={href(appPage)}
                    onClick={(event) => follow(event, () => onNavigate(appPage))}
                    className={button}
                  >
                    {words.openApp}
                  </a>
                )}
              </div>
            )}
            <Label text={words.form.instructions}>
              <textarea
                className={`${field} h-auto min-h-28 py-2 pointer-coarse:h-auto`}
                value={instructions}
                maxLength={4000}
                onChange={(e) => setInstructions(e.target.value)}
              />
            </Label>
          </fieldset>
          <div
            role="group"
            aria-labelledby="repo-guidance"
            className={`${card} flex min-w-0 flex-col gap-3 [&>label]:items-center pointer-coarse:gap-1 pointer-coarse:pb-2`}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span id="repo-guidance" className="text-aui-xs font-medium text-aui-muted">
                {words.form.guidance}
              </span>
              {canWrite && customGuidance && defaults && (
                <button
                  type="button"
                  className={button}
                  disabled={busy}
                  onClick={() => setGuidance(null)}
                >
                  {words.form.guidanceDefault}
                </button>
              )}
            </div>
            <Switch
              label={words.form.guidanceInstructions}
              checked={effectiveGuidance.instructions === true}
              disabled={!canWrite || busy}
              onChange={(instructions) => setGuidance({ ...effectiveGuidance, instructions })}
            />
            <Switch
              label={words.form.guidanceSkills}
              checked={effectiveGuidance.skills === "offer"}
              disabled={!canWrite || busy}
              onChange={(on) => setGuidance({ ...effectiveGuidance, skills: on ? "offer" : "off" })}
            />
            {guidance === undefined &&
              view.cross_surface_reads &&
              (effectiveGuidance.instructions || effectiveGuidance.skills === "offer") && (
                <RepositoryGuidancePreview
                  load={() => repos.guidance(client, repo)}
                  importer={
                    importProjects?.length
                      ? {
                          projects: importProjects,
                          create: (name, input) => repos.importSkill(client, repo, name, input),
                          open: (draft) =>
                            onNavigate({
                              page: "library",
                              section: "skills",
                              scope: draft.scope.kind === "workspace" ? "workspace" : "project",
                              project: draft.scope.project,
                              skill: draft.id,
                              version: draft.version,
                            }),
                        }
                      : undefined
                  }
                />
              )}
          </div>
          <fieldset disabled={!canWrite || busy} className="flex min-w-0 flex-col gap-5">
            <div
              role="group"
              aria-labelledby="repo-reads"
              className={`${card} flex min-w-0 flex-col gap-3 [&>label]:items-center pointer-coarse:gap-1 pointer-coarse:pb-2`}
            >
              <span id="repo-reads" className="text-aui-xs font-medium text-aui-muted">
                {words.form.reads}
              </span>
              <Switch
                label={words.form.readDiff}
                checked={reads.includes("pull_diff")}
                onChange={(on) => toggleRead("pull_diff", on)}
              />
              <Switch
                label={words.form.readIssues}
                checked={reads.includes("linked_issues")}
                onChange={(on) => toggleRead("linked_issues", on)}
              />
            </div>
            <div className={card}>
              <Switch
                label={words.form.crossSurface}
                hint={others.length > 0 ? words.form.keptBy(others) : words.form.crossSurfaceHint}
                checked={crossSurface}
                onChange={setCrossSurface}
              />
            </div>
          </fieldset>
          {canWrite && (
            <div className="flex flex-wrap justify-end gap-2">
              {view.settings && (
                <button type="button" className={button} disabled={busy} onClick={reset}>
                  {words.form.reset}
                </button>
              )}
              <button type="submit" className={primary} disabled={busy}>
                {busy ? words.form.saving : words.form.save}
              </button>
            </div>
          )}
        </form>
      )}
    </Page>
  );
}
