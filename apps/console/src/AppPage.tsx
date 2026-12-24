import { defaultCopy } from "@humagen/components";
import { toast } from "@humagen/renderweb/ui/sonner";
import { useCallback, useEffect, useState } from "react";
import { AppGeneral } from "./AppGeneral.tsx";
import { AppActivity, AppCapabilities, AppChannels, AppPeople } from "./AppParts.tsx";
import { api, type Client } from "./api.ts";
import { appAt, appSlug, sectionOf } from "./appAddress.ts";
import { appIdentity, editable, refusal, removable } from "./appFacts.ts";
import { LogoTile } from "./ConnectionLogo.tsx";
import { Pill } from "./cards.tsx";
import { GitHubRepositories } from "./GitHubRepositories.tsx";
import { GitHubRules } from "./GitHubRules.tsx";
import { LinkRules } from "./LinkRules.tsx";
import type { ImportProject } from "./RepositoryGuidancePreview.tsx";
import type { AppSection, AppSurface, Route } from "./route.ts";
import { button, Confirm, Page, PageActions, Problem, SkeletonRows } from "./ui.tsx";

const words = defaultCopy.installedApps;

/** Saves part of an app's record, and whether it is on. It answers whether the change was kept. */
export type SaveApp = (patch: Partial<Client>, enabled?: boolean) => Promise<boolean>;

/**
 * One installed app, at `/settings/apps/{surface}/{slug}`: what it is set to
 * and its credentials, in one column. What runs long (its channels, its
 * people, what it takes in) is a row there that says how it stands and opens
 * a page of its own, since Settings already has a menu beside the page. An
 * address that names the app another way (its id, an old link) is put right
 * once the app is known.
 */
export function AppPage({
  surface,
  app,
  section,
  repo,
  canWrite,
  importProjects,
  onNavigate,
}: {
  surface?: AppSurface;
  /** The app's slug, or its id. */
  app: string;
  section?: AppSection;
  /** One repository of a GitHub app, open on its own settings. */
  repo?: string;
  canWrite: boolean;
  importProjects?: ImportProject[];
  onNavigate: (route: Route, options?: { replace?: boolean }) => void;
}) {
  const [all, setAll] = useState<Client[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const load = useCallback(() => {
    setProblem(null);
    api
      .clients()
      .then((r) => setAll(r.clients))
      .catch((e: unknown) => setProblem(refusal(e, words.failed)));
  }, []);
  useEffect(load, [load]);

  const client = all ? appAt(all, app, surface) : undefined;
  const slug = client && all ? appSlug(client, all) : app;
  const shown = client ? sectionOf(client, section) : "general";
  // One address for one place: the app's surface and slug, and the section it has.
  const settled = client?.surface === surface && slug === app && shown === (section ?? "general");
  useEffect(() => {
    if (!client || settled) return;
    onNavigate(
      repo
        ? { page: "repositories", client: slug, repo }
        : { page: "app", surface: client.surface, app: slug, section: shown },
      { replace: true },
    );
  }, [client, settled, slug, shown, repo, onNavigate]);

  const keep = useCallback(
    (saved: Client) => setAll((was) => was?.map((c) => (c.id === saved.id ? saved : c)) ?? [saved]),
    [],
  );
  const apps = { label: words.title, onClick: () => toApps(onNavigate) };
  if (!client)
    return (
      <Page narrow title={surface ? words.surfaces[surface] : words.title} back={apps}>
        {problem || all ? (
          <Problem
            message={problem ?? words.missing}
            action={
              <button
                type="button"
                className={button}
                onClick={problem ? load : () => toApps(onNavigate)}
              >
                {problem ? words.retry : words.seeAll}
              </button>
            }
          />
        ) : (
          <SkeletonRows count={5} height="3rem" />
        )}
      </Page>
    );
  if (repo)
    return (
      <GitHubRepositories
        client={client.id}
        slug={slug}
        repo={repo}
        canWrite={canWrite}
        importProjects={importProjects}
        onNavigate={onNavigate}
      />
    );

  const mayEdit = canWrite && editable(client);
  /** Shows a change at once, and puts it back with the reason when it is refused. */
  const save: SaveApp = async (patch, enabled = client.enabled) => {
    setBusy(true);
    setProblem(null);
    keep({ ...client, ...patch, enabled });
    try {
      keep(await api.saveClient({ ...client, ...patch }, enabled));
      return true;
    } catch (e) {
      keep(client);
      setProblem(refusal(e));
      return false;
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    setRemoving(false);
    setBusy(true);
    setProblem(null);
    try {
      await api.deleteClient(client.id);
      toast.success(words.removed(client.name));
      toApps(onNavigate);
    } catch (e) {
      setProblem(refusal(e));
      setBusy(false);
    }
  };
  const installed = client.managed === "installation";
  const at = (to: AppSection): Route => ({
    page: "app",
    surface: client.surface,
    app: slug,
    section: to === "general" ? undefined : to,
  });
  const notes = (
    <>
      <Problem message={problem} />
      {!editable(client) && (
        <p role="note" className="text-aui-sm text-aui-muted">
          {words.managed[client.managed ?? ""] ?? words.managed.env}
        </p>
      )}
    </>
  );
  if (shown !== "general")
    return (
      <Page
        narrow
        title={words.sections[shown]}
        back={[apps, { label: client.name, onClick: () => onNavigate(at("general")) }]}
      >
        {notes}
        {shown === "channels" && <AppChannels client={client} canWrite={canWrite} />}
        {shown === "repositories" && (
          <GitHubRepositories
            client={client.id}
            slug={slug}
            canWrite={canWrite}
            onNavigate={onNavigate}
          />
        )}
        {shown === "rules" && (
          <GitHubRules
            key={`${client.id}:${client.version}`}
            client={client}
            canWrite={mayEdit}
            onChanged={load}
          />
        )}
        {shown === "people" && (
          <AppPeople
            key={client.id}
            client={client}
            canWrite={mayEdit}
            canUnlink={canWrite}
            busy={busy}
            save={save}
          />
        )}
        {shown === "links" && (
          <LinkRules client={client.id} provider={client.surface} canWrite={canWrite} />
        )}
        {shown === "capabilities" && (
          <AppCapabilities client={client} canWrite={canWrite} onChanged={load} />
        )}
        {shown === "activity" && <AppActivity surface={client.surface} />}
      </Page>
    );
  return (
    <Page
      narrow
      title={client.name}
      back={apps}
      icon={<LogoTile id={client.surface} name={words.surfaces[client.surface]} size="size-11" />}
      meta={
        <>
          <span>{words.surfaces[client.surface]}</span>
          <span>{appIdentity(client)}</span>
          <Pill tone={client.enabled ? "ok" : "neutral"}>
            {client.enabled ? words.on : words.off}
          </Pill>
        </>
      }
      actions={
        canWrite && removable(client) ? (
          removing ? (
            <Confirm
              question={installed ? words.disconnectAsk(client.name) : words.removeAsk(client.name)}
              action={words.remove}
              onKeep={() => setRemoving(false)}
              onConfirm={() => void remove()}
            />
          ) : (
            <PageActions
              actions={[
                {
                  label: words.remove,
                  onSelect: () => setRemoving(true),
                  destructive: true,
                },
              ]}
            />
          )
        ) : undefined
      }
    >
      {notes}
      <AppGeneral
        client={client}
        canWrite={mayEdit}
        canCheck={canWrite}
        busy={busy}
        save={save}
        onChanged={keep}
        at={at}
        onNavigate={onNavigate}
      />
    </Page>
  );
}

function toApps(onNavigate: (route: Route) => void) {
  onNavigate({ page: "connections", scope: "apps" });
}
