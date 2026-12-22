import { defaultCopy } from "@humagen/components";
import { PlusIcon } from "@humagen/renderweb";
import { Switch } from "@humagen/renderweb/ui/switch";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import {
  ApiError,
  api,
  type ModelProvider,
  type ModelProviderCheck,
  type ModelProviderSetup,
} from "./api.ts";
import { Pill } from "./cards.tsx";
import { DataGuardSettings } from "./DataGuardSettings.tsx";
import { forgetConfiguredProviders, ProviderMark } from "./ModelChain.tsx";
import { type Editing, isServer, KINDS, kindName, ProviderForm } from "./ProviderForm.tsx";
import {
  button,
  Confirm,
  Empty,
  MoreMenu,
  Problem,
  pageTitle,
  primary,
  SkeletonRows,
} from "./ui.tsx";

const words = defaultCopy.modelProviders;

const providerName = (name: string) => KINDS.find((k) => k.kind === name)?.name ?? name;

const message = (error: unknown, fallback: string) =>
  error instanceof ApiError ? error.message : fallback;

/** One line saying how a provider is reached, never its key. */
function reach(m: ModelProvider, guarded = false): string {
  const host = (url: string) => {
    try {
      return new URL(url).host;
    } catch {
      return url;
    }
  };
  const where = m.vertex
    ? `Vertex AI, ${m.vertex.project}, ${m.vertex.location}`
    : m.bedrock
      ? `Bedrock, ${m.bedrock.region}`
      : m.base_url
        ? host(m.base_url)
        : kindName(m.kind);
  const key = m.key_stored
    ? "key kept"
    : m.key_ref
      ? m.key_ref
      : m.workload_identity
        ? "workload identity"
        : m.vertex || m.bedrock
          ? "server sign-in"
          : "no key";
  const guard = guarded && (m.guard_approval ? words.guard.allowed : words.guard.notAllowed);
  return [where, key, m.model, guard].filter(Boolean).join(" · ");
}

const providerList = "min-w-0 divide-y divide-aui-border rounded-aui-lg border border-aui-border";

function ProviderGroup({ label, children }: { label: string; children: ReactNode }) {
  return (
    <section className="flex min-w-0 flex-col gap-2">
      <h2 className="font-medium text-aui-sm text-aui-fg">{label}</h2>
      {children}
    </section>
  );
}

function ProviderRow({
  name,
  kind,
  description,
  children,
  status,
  problem,
  confirm,
}: {
  name: string;
  kind: string;
  description: string;
  children?: ReactNode;
  status?: ReactNode;
  problem?: string;
  /** The second step of removing it, asked in place under the row. */
  confirm?: ReactNode;
}) {
  return (
    <li className="flex min-w-0 flex-col gap-2 px-3 py-2.5">
      <div className="flex min-h-9 min-w-0 items-center gap-3 pointer-coarse:min-h-11">
        <ProviderMark provider={kind} />
        <div className="flex min-w-0 flex-1 flex-col">
          <span className="truncate font-medium text-aui-sm text-aui-fg" title={name}>
            {name}
          </span>
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate text-aui-xs text-aui-muted" title={description}>
              {description}
            </span>
            {status}
          </div>
        </div>
        {children}
      </div>
      <Problem message={problem ?? null} />
      {confirm}
    </li>
  );
}

/**
 * The providers agents and routing run on. Anthropic, OpenAI and Google are enabled by
 * name, which is what agents' models name, at the vendor or on a cloud; any server that
 * speaks one of their APIs is added by its address. A key is kept as a value in the secret store or named by an
 * environment variable the server gives the workspace, and never shown again. Providers
 * the deployment declares are listed, read only.
 */
export function ModelProviderSettings({
  canEdit,
  onChanged,
}: {
  canEdit: boolean;
  /** A provider was enabled, changed or turned off. */
  onChanged?: () => void;
}) {
  const [setup, setSetup] = useState<ModelProviderSetup | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [editor, setEditor] = useState<Editing | null>(null);
  const [removing, setRemoving] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [checks, setChecks] = useState<Record<string, ModelProviderCheck | "checking">>({});
  const [changing, setChanging] = useState<Record<string, boolean>>({});
  const [rowProblems, setRowProblems] = useState<Record<string, string>>({});
  const opener = useRef<HTMLElement | null>(null);
  const add = useRef<HTMLButtonElement | null>(null);

  const load = useCallback(() => {
    setProblem(null);
    api
      .modelProviderSetup()
      .then(setSetup)
      .catch((e) => setProblem(message(e, words.readFailed)));
  }, []);
  useEffect(() => load(), [load]);

  const begin = (next: Editing, trigger = document.activeElement) => {
    opener.current = trigger instanceof HTMLButtonElement ? trigger : add.current;
    setEditor(next);
  };

  const saveWorkspace = (next: (own: ModelProvider[]) => ModelProvider[]) => {
    setSetup((current) => current && { ...current, workspace: next(current.workspace ?? []) });
    forgetConfiguredProviders();
    onChanged?.();
  };
  const update = (m: ModelProvider) =>
    saveWorkspace((own) =>
      own.some((p) => p.name === m.name)
        ? own.map((p) => (p.name === m.name ? m : p))
        : [...own, m],
    );

  const check = (name: string) => {
    setChecks((c) => ({ ...c, [name]: "checking" }));
    api
      .checkModelProvider(name)
      .then((r) => setChecks((c) => ({ ...c, [name]: r })))
      .catch((e) =>
        setChecks((c) => ({
          ...c,
          [name]: {
            id: name,
            name,
            status: "down",
            detail: message(e, words.checkFailed),
            latency_ms: 0,
          },
        })),
      );
  };
  const setEnabled = async (name: string, enabled: boolean) => {
    setChanging((current) => ({ ...current, [name]: true }));
    setRowProblems((current) => ({ ...current, [name]: "" }));
    try {
      update(await api.setModelProviderEnabled(name, enabled));
      setChecks(({ [name]: _old, ...rest }) => rest);
    } catch (error) {
      setRowProblems((current) => ({
        ...current,
        [name]: message(error, words.updateFailed(name)),
      }));
    } finally {
      setChanging((current) => ({ ...current, [name]: false }));
    }
  };
  const saved = (m: ModelProvider) => {
    update(m);
    setEditor(null);
    if (!m.disabled) check(m.name);
  };
  const remove = async (name: string) => {
    setChanging((current) => ({ ...current, [name]: true }));
    setRowProblems((current) => ({ ...current, [name]: "" }));
    try {
      await api.deleteModelProvider(name);
      saveWorkspace((own) => own.filter((m) => m.name !== name));
      setChecks(({ [name]: _old, ...rest }) => rest);
      setRowProblems(({ [name]: _old, ...rest }) => rest);
    } catch (error) {
      setRowProblems((current) => ({ ...current, [name]: message(error, words.removeFailed) }));
    } finally {
      setChanging(({ [name]: _old, ...rest }) => rest);
    }
  };

  const own = setup?.workspace ?? [];
  const choices = setup?.providers ?? [];
  const deployed = choices.filter((p) => p.source === "deployment");
  const readOnly = canEdit ? [] : choices.filter((p) => p.source === "workspace" && p.declared);
  const managed = own.filter((m) => !deployed.some((p) => p.name === m.name));
  const configured = [...deployed, ...readOnly, ...managed];
  const available = KINDS.filter(({ kind }) => !configured.some((p) => p.name === kind));

  const workspaceRow = (m: ModelProvider) => {
    const name = providerName(m.name);
    const c = m.disabled ? undefined : checks[m.name];
    const result = c && c !== "checking" ? c : undefined;
    const pending = changing[m.name] || c === "checking";
    const status =
      c === "checking" ? (
        <Pill>{words.status.checking}</Pill>
      ) : result ? (
        <Pill
          tone={
            result.status === "operational" ? "ok" : result.status === "degraded" ? "warn" : "bad"
          }
        >
          {words.status[result.status]}
        </Pill>
      ) : undefined;
    return (
      <ProviderRow
        key={m.name}
        name={name}
        // A server of any API format is a server, not the vendor whose format it speaks.
        kind={m.base_url ? "openai" : m.kind}
        description={reach(m, setup?.guard?.configurable)}
        status={status}
        problem={
          rowProblems[m.name] || (result?.status !== "operational" ? result?.detail : undefined)
        }
        confirm={
          removing === m.name && (
            <Confirm
              question={`${words.removeProvider(name)}? ${words.removeHint}`}
              action={words.remove}
              onConfirm={() => {
                setRemoving(null);
                void remove(m.name);
              }}
              onKeep={() => setRemoving(null)}
            />
          )
        }
      >
        <div className="flex shrink-0 items-center gap-1">
          <Switch
            type="button"
            aria-label={words.activation(name)}
            checked={!m.disabled}
            aria-busy={changing[m.name] || undefined}
            aria-disabled={pending || undefined}
            disabled={!canEdit}
            className="relative aria-disabled:cursor-wait aria-disabled:opacity-50 data-[state=unchecked]:border-aui-muted data-[state=unchecked]:[&>[data-slot=switch-thumb]]:bg-aui-muted pointer-coarse:before:absolute pointer-coarse:before:-inset-y-2.5 pointer-coarse:before:inset-x-0"
            onCheckedChange={(enabled) => {
              if (!pending) void setEnabled(m.name, enabled);
            }}
          />
          {canEdit && (
            <MoreMenu
              label={words.manage(name)}
              items={[
                ...(!m.disabled
                  ? [{ label: words.check, disabled: pending, onSelect: () => check(m.name) }]
                  : []),
                {
                  label: words.edit,
                  disabled: pending,
                  onSelect: () => begin({ provider: m, kind: m.kind, name: m.name }),
                },
                {
                  label: words.remove,
                  destructive: true,
                  disabled: pending,
                  onSelect: () => setRemoving(m.name),
                },
              ]}
            />
          )}
        </div>
      </ProviderRow>
    );
  };

  return (
    <>
      <header className="flex flex-wrap items-start justify-between gap-x-5 gap-y-3 pb-2">
        <div className="min-w-0 flex-[1_1_18rem]">
          <h1 className={pageTitle}>{words.title}</h1>
        </div>
        {canEdit && (
          <button
            ref={add}
            type="button"
            className={primary}
            disabled={!setup}
            onClick={(event) => begin({ kind: "openai" }, event.currentTarget)}
          >
            <PlusIcon size={14} />
            {words.add}
          </button>
        )}
      </header>
      <Problem
        message={problem}
        action={
          <button type="button" className={button} onClick={load}>
            {defaultCopy.retry}
          </button>
        }
      />
      {!setup && !problem && <SkeletonRows height="3.5rem" />}
      {setup && (
        <>
          <ProviderGroup label={words.configured}>
            {configured.length === 0 ? (
              <Empty inline title={words.empty} />
            ) : (
              <ul aria-label={words.configured} className={providerList}>
                {deployed.map((p) => (
                  <ProviderRow
                    key={p.name}
                    name={providerName(p.name)}
                    kind={KINDS.find((k) => k.kind === p.name)?.kind ?? p.kind ?? p.name}
                    description={words.deploymentHint}
                  >
                    <Pill>{words.deployment}</Pill>
                  </ProviderRow>
                ))}
                {readOnly.map((p) => (
                  <ProviderRow
                    key={p.name}
                    name={providerName(p.name)}
                    kind={p.kind ?? p.name}
                    description={words.workspaceHint}
                  >
                    <Pill>{words.enabled}</Pill>
                  </ProviderRow>
                ))}
                {managed.map(workspaceRow)}
              </ul>
            )}
          </ProviderGroup>
          {available.length > 0 && (
            <ProviderGroup label={words.available}>
              <ul aria-label={words.available} className={providerList}>
                {available.map(({ kind, name }) => (
                  <ProviderRow key={kind} name={name} kind={kind} description={words.unconfigured}>
                    {canEdit && (
                      <button
                        type="button"
                        className={button}
                        aria-label={words.setupProvider(name)}
                        onClick={(event) => begin({ kind, name: kind }, event.currentTarget)}
                      >
                        {words.setup}
                      </button>
                    )}
                  </ProviderRow>
                ))}
              </ul>
            </ProviderGroup>
          )}
          {setup.guard && (
            <ProviderGroup label={words.guard.title}>
              <DataGuardSettings
                guard={setup.guard}
                canEdit={canEdit}
                onChanged={(guard) => setSetup((current) => current && { ...current, guard })}
              />
            </ProviderGroup>
          )}
        </>
      )}
      <Drawer
        open={editor !== null}
        title={editor ? providerFormTitle(editor) : ""}
        onClose={() => !saving && setEditor(null)}
        returnFocus={() => (opener.current?.isConnected ? opener.current : add.current)}
      >
        {editor && (
          <ProviderForm
            editing={editor}
            taken={configured.map((m) => m.name)}
            found={setup?.key_refs ?? []}
            sources={setup?.identity_sources ?? []}
            guard={setup?.guard}
            onBusy={setSaving}
            onSaved={saved}
            footer={(save) => (
              <DrawerFooter>
                <button
                  type="button"
                  className={button}
                  disabled={saving}
                  onClick={() => setEditor(null)}
                >
                  {defaultCopy.cancel}
                </button>
                {save}
              </DrawerFooter>
            )}
          />
        )}
      </Drawer>
    </>
  );
}

/** The provider drawer's title: what it edits, adds or sets up. */
function providerFormTitle(editing: Editing): string {
  return editing.provider
    ? `Edit ${providerName(editing.provider.name)}`
    : isServer(editing)
      ? words.add
      : words.setupProvider(kindName(editing.kind));
}
