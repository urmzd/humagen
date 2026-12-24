import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { toast } from "@humagen/renderweb/ui/sonner";
import { Drawer } from "@humagen/web";
import { useCallback, useEffect, useState } from "react";
import type { ProjectAgentsView } from "../../../packages/client/src/generated/types.ts";
import { AppSetup } from "./AppSetup.tsx";
import { keepCrew } from "./agentJobs.ts";
import { api, type Client } from "./api.ts";
import { appSlug } from "./appAddress.ts";
import { answersOf, appIdentity, editable, muteOf, refusal } from "./appFacts.ts";
import { agentShown } from "./branding.ts";
import { LogoTile } from "./ConnectionLogo.tsx";
import { Pill } from "./cards.tsx";
import { type ConnectionPreset, connectionApi } from "./connectionApi.ts";
import { DataTable } from "./DataTable.tsx";
import { type AppSurface, href, type Route } from "./route.ts";
import { SettingRow, SettingsGroup, Switch } from "./SettingsParts.tsx";
import { button, Confirm, Empty, MoreMenu, Page, Problem, Section, SkeletonRows } from "./ui.tsx";
import { entryOf, readWorkers } from "./workers.ts";

const words = defaultCopy.installedApps;
const SURFACES: AppSurface[] = ["slack", "github"];
const APP_KINDS = ["client_oauth", "github_install"];

/**
 * Settings, Apps: every Slack and GitHub app the workspace answers through,
 * one row an installation, so an app added to several workspaces is several
 * rows, each with its own settings. Above them is the default they inherit.
 * With `surface`, the page is that surface's alone.
 */
export function Apps({
  surface,
  canWrite,
  canGovern,
  onNavigate,
}: {
  surface?: AppSurface;
  canWrite: boolean;
  /** Whether the reader may change the workspace's own default agent. */
  canGovern: boolean;
  onNavigate: (route: Route) => void;
}) {
  const [clients, setClients] = useState<Client[] | null>(null);
  const [presets, setPresets] = useState<ConnectionPreset[]>([]);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [adding, setAdding] = useState<AppSurface | null>(null);
  const [disconnecting, setDisconnecting] = useState<AppSurface | null>(null);
  const load = useCallback(() => {
    setProblem(null);
    api
      .clients()
      .then((r) => setClients(r.clients))
      .catch((e: unknown) => setProblem(refusal(e, words.failed)));
    connectionApi
      .presets()
      .then((all) => setPresets(all.filter((p) => APP_KINDS.includes(p.kind))))
      .catch(() => setPresets([]));
  }, []);
  useEffect(load, [load]);
  const act = async (fn: () => Promise<unknown>) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await fn();
    } catch (e) {
      setProblem(refusal(e));
    } finally {
      setBusy(false);
    }
  };
  const all = clients ?? [];
  const at = (c: Client): Route => ({ page: "app", surface: c.surface, app: appSlug(c, all) });
  const turn = (c: Client, enabled: boolean) =>
    void act(async () => {
      const saved = await api.saveClient(c, enabled);
      setClients((was) => was?.map((x) => (x.id === saved.id ? saved : x)) ?? null);
    });

  /** The one way to add an app, by sign-in or by tokens, and what else the surface can do. */
  const add = (s: AppSurface) =>
    canWrite && (
      <span className="inline-flex items-center gap-2">
        <button
          type="button"
          className={button}
          aria-label={words.setUpNamed(words.surfaces[s])}
          onClick={() => setAdding(s)}
        >
          {words.setUp}
        </button>
        {presets.some((p) => p.id === s && p.connected) && (
          <MoreMenu
            label={words.more(words.surfaces[s])}
            items={[
              {
                label: words.disconnectAll,
                onSelect: () => setDisconnecting(s),
                destructive: true,
              },
            ]}
          />
        )}
      </span>
    );

  return (
    <Page
      narrow
      title={surface ? words.surfaces[surface] : words.title}
      back={
        surface
          ? {
              label: words.title,
              onClick: () => onNavigate({ page: "connections", scope: "apps" }),
            }
          : undefined
      }
    >
      <Problem
        message={problem}
        action={
          clients === null ? (
            <button type="button" className={button} onClick={load}>
              {words.retry}
            </button>
          ) : undefined
        }
      />
      <div className="flex min-w-0 flex-col gap-8">
        {!surface && <WorkspaceDefault canGovern={canGovern} onChanged={load} />}
        {clients === null
          ? !problem && <SkeletonRows count={4} height="3.5rem" />
          : SURFACES.filter((s) => !surface || s === surface).map((s) => {
              const rows = all.filter((c) => c.surface === s);
              return (
                <Section key={s} title={words.surfaces[s]} count={rows.length} actions={add(s)}>
                  {disconnecting === s && (
                    <Confirm
                      question={words.disconnectAllAsk(words.surfaces[s])}
                      action={words.disconnectAll}
                      onKeep={() => setDisconnecting(null)}
                      onConfirm={() => {
                        setDisconnecting(null);
                        void act(async () => {
                          await connectionApi.disconnect(s);
                          load();
                        });
                      }}
                    />
                  )}
                  {rows.length === 0 ? (
                    <Empty
                      inline
                      title={canWrite ? words.none[s] : `${words.none[s]}. ${words.adminInstalls}`}
                    />
                  ) : (
                    <DataTable
                      label={words.surfaces[s]}
                      rows={rows}
                      rowKey={(c) => c.id}
                      columns={[
                        {
                          name: words.columns.app,
                          cell: (c) => (
                            <span className="flex min-w-0 items-center gap-3">
                              <LogoTile id={c.surface} name={words.surfaces[c.surface]} />
                              <span className="flex min-w-0 flex-col">
                                <span className="truncate font-medium">{c.name}</span>
                                <span className="truncate text-aui-xs text-aui-muted">
                                  {editable(c)
                                    ? appIdentity(c)
                                    : `${appIdentity(c)}, ${words.platform}`}
                                </span>
                                {/* A narrow list has no Answers column, and still says what is wrong. */}
                                <span className="pt-1 empty:hidden @min-[36rem]:hidden">
                                  <Trouble client={c} />
                                </span>
                              </span>
                            </span>
                          ),
                        },
                        {
                          name: words.columns.answers,
                          hide: "sm",
                          cell: (c) => <Answers client={c} />,
                        },
                      ]}
                      link={(c) => ({ href: href(at(c)), onOpen: () => onNavigate(at(c)) })}
                      control={(c) => (
                        <Switch
                          aria-label={`${c.name}: ${words.state.enabled}`}
                          checked={c.enabled}
                          disabled={!canWrite || !editable(c) || busy}
                          onChange={(on) => turn(c, on)}
                        />
                      )}
                      controlLabel={words.state.enabled}
                    />
                  )}
                </Section>
              );
            })}
      </div>
      <Drawer
        open={adding !== null}
        title={adding ? words.setup.title(words.surfaces[adding]) : ""}
        onClose={() => setAdding(null)}
      >
        {adding && (
          <AppSetup
            key={adding}
            surface={adding}
            preset={presets.find((p) => p.id === adding)}
            onClose={() => setAdding(null)}
            onDone={(app) => {
              setAdding(null);
              toast.success(words.setup.done(app.name));
              // The app is there, following the workspace. Its page is where the rest is set.
              onNavigate({ page: "app", surface: app.surface, app: appSlug(app, [...all, app]) });
            }}
          />
        )}
      </Drawer>
    </Page>
  );
}

/** What keeps an app that is on from answering, or nothing. */
function troubleOf(client: Client): string | undefined {
  const mute = client.enabled && muteOf(client);
  if (mute) return words.places[mute];
  return answersOf(client).agent ? undefined : words.nobody;
}

function Trouble({ client }: { client: Client }) {
  const trouble = troubleOf(client);
  return trouble ? <Pill tone="warn">{trouble}</Pill> : null;
}

/** Who answers in an app when nobody is named, and whether it is the workspace's choice. */
function Answers({ client }: { client: Client }) {
  const { agent, inherited } = answersOf(client);
  if (troubleOf(client)) return <Trouble client={client} />;
  return (
    <span className="flex min-w-0 flex-col">
      <span className="truncate">{agent}</span>
      {inherited && <span className="truncate text-aui-xs text-aui-muted">{words.inherited}</span>}
    </span>
  );
}

/** The workspace's own default agent: what every app and project that names none inherits. */
function WorkspaceDefault({ canGovern, onChanged }: { canGovern: boolean; onChanged: () => void }) {
  const [view, setView] = useState<ProjectAgentsView | null>(null);
  const [agents, setAgents] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  useEffect(() => {
    let live = true;
    void Promise.allSettled([api.projectAgents(""), readWorkers()]).then(([own, names]) => {
      if (!live) return;
      if (own.status === "fulfilled") setView(own.value);
      if (names.status === "fulfilled") setAgents(names.value);
    });
    return () => {
      live = false;
    };
  }, []);
  if (!view) return null;
  const entry = entryOf();
  // The entry agent answers where nothing is set, so choosing it is setting nothing.
  const current =
    view.default && view.default !== "*" && view.default !== entry ? view.default : "";
  const choose = async (agent: string) => {
    setBusy(true);
    setProblem(null);
    try {
      const saved = await api.setProjectAgents("", {
        version: view.version,
        enable: view.enable,
        ...(view.allow ? { allow: view.allow } : {}),
        default: agent,
      });
      setView(saved);
      keepCrew({ fallback: saved.default ?? "" });
      toast.success(words.fallback.saved);
      onChanged();
    } catch (e) {
      setProblem(refusal(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <SettingsGroup title={words.fallback.title}>
      <Problem message={problem} />
      <SettingRow
        id="workspace-default-agent"
        field
        label={words.fallback.label}
        hint={words.fallback.hint}
        control={
          <NativeSelect
            id="workspace-default-agent"
            aria-describedby="workspace-default-agent-hint"
            className="w-full"
            value={current}
            disabled={!canGovern || busy}
            onChange={(e) => void choose(e.target.value)}
          >
            <NativeSelectOption value="">
              {words.fallback.entry(agentShown(entry))}
            </NativeSelectOption>
            {[...new Set([...agents, current])]
              .filter((name) => name && name !== entry)
              .map((name) => (
                <NativeSelectOption key={name} value={name}>
                  {agentShown(name)}
                </NativeSelectOption>
              ))}
          </NativeSelect>
        }
      />
    </SettingsGroup>
  );
}
