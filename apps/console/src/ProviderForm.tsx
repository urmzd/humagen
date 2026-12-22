import { defaultCopy } from "@humagen/components";
import { NativeSelect } from "@humagen/renderweb/ui/native-select";
import { Switch } from "@humagen/renderweb/ui/switch";
import { type FormEvent, type ReactNode, useId, useState } from "react";
import {
  ApiError,
  api,
  type ModelProvider,
  type ModelProviderInput,
  type ModelProviderKind,
} from "./api.ts";
import {
  type DataGuard,
  findModels,
  type IdentitySource,
  type WorkloadIdentity,
} from "./providerApi.ts";
import { button, field, Label, Problem, primary, Segmented } from "./ui.tsx";

const words = defaultCopy.modelProviders;

/** The providers an administrator enables by name. Agents, the platform's included, name these. */
export const KINDS: { kind: ModelProviderKind; name: string }[] = [
  { kind: "anthropic", name: "Anthropic" },
  { kind: "openai", name: "OpenAI" },
  { kind: "google", name: "Google" },
  { kind: "fireworks", name: "Fireworks" },
];

export const kindName = (kind: ModelProviderKind) =>
  KINDS.find((k) => k.kind === kind)?.name ?? kind;

/** Where a provider's calls go: its vendor, a cloud that hosts it, or a server of one's own. */
export type ProviderHost = "vendor" | "vertex" | "bedrock" | "server";

/** What a provider form sets up: a provider that exists, or a new one of a kind, somewhere. */
export type Editing = {
  provider?: ModelProvider;
  kind: ModelProviderKind;
  name?: string;
  host?: ProviderHost;
};

/** The kinds each cloud hosts, by what a person calls their models. */
export const HOSTED: Record<
  "vertex" | "bedrock",
  { name: string; kinds: { id: ModelProviderKind; label: string }[] }
> = {
  vertex: {
    name: "Google Vertex AI",
    kinds: [
      { id: "google", label: "Gemini" },
      { id: "anthropic", label: "Claude" },
    ],
  },
  bedrock: {
    name: "Amazon Bedrock",
    kinds: [
      { id: "anthropic", label: "Claude" },
      { id: "openai", label: "OpenAI" },
    ],
  },
};

const vendorAPI: Record<ModelProviderKind, string> = {
  anthropic: "Anthropic API",
  openai: "OpenAI API",
  google: "Gemini API",
  fireworks: "Fireworks API",
};

type Format = "openai" | "anthropic" | "google";
const FORMATS: { id: Format; label: string }[] = [
  { id: "openai", label: "OpenAI" },
  { id: "anthropic", label: "Anthropic" },
  { id: "google", label: "Google" },
];

/**
 * Servers and services of open models, each with the address its own
 * documentation gives for the API formats it speaks. A format left out is one
 * its documentation does not name, not one it is known to refuse.
 */
const SERVERS: { id: string; name: string; at: Partial<Record<Format, string>> }[] = [
  {
    id: "ollama",
    name: "Ollama",
    at: { openai: "http://localhost:11434/v1", anthropic: "http://localhost:11434" },
  },
  {
    id: "lm-studio",
    name: "LM Studio",
    at: { openai: "http://localhost:1234/v1", anthropic: "http://localhost:1234" },
  },
  {
    id: "vllm",
    name: "vLLM",
    at: { openai: "http://localhost:8000/v1", anthropic: "http://localhost:8000" },
  },
  {
    id: "litellm",
    name: "LiteLLM",
    at: {
      openai: "http://localhost:4000/v1",
      anthropic: "http://localhost:4000",
      google: "http://localhost:4000",
    },
  },
  {
    id: "openrouter",
    name: "OpenRouter",
    at: { openai: "https://openrouter.ai/api/v1", anthropic: "https://openrouter.ai/api" },
  },
  { id: "together", name: "Together AI", at: { openai: "https://api.together.ai/v1" } },
  { id: "groq", name: "Groq", at: { openai: "https://api.groq.com/openai/v1" } },
];

const example: Record<Format, string> = {
  openai: "http://127.0.0.1:8000/v1",
  anthropic: "http://127.0.0.1:8000",
  google: "http://127.0.0.1:4000",
};

const message = (error: unknown, fallback: string) =>
  error instanceof ApiError ? error.message : fallback;

/** Whether what is being edited is a server of one's own, reached by its address. */
export const isServer = (e: Editing) =>
  e.host
    ? e.host === "server"
    : e.provider
      ? !!e.provider.base_url
      : !e.name || !KINDS.some((k) => k.kind === e.name);

const hostOf = (e: Editing): ProviderHost =>
  e.provider?.vertex
    ? "vertex"
    : e.provider?.bedrock
      ? "bedrock"
      : isServer(e)
        ? "server"
        : (e.host ?? "vendor");

/** How a provider signs in. `server` is the server's own cloud sign-in. */
type SignIn = "value" | "env" | "server" | "identity";

/** The names a kind's workload identity takes, at its vendor or on a cloud. */
type IdentityField = {
  key: Exclude<keyof WorkloadIdentity, "source" | "audience">;
  text: string;
  placeholder: string;
  optional?: boolean;
};
function identityFields(kind: ModelProviderKind, host: ProviderHost): IdentityField[] {
  const i = words.identity;
  if (host === "vertex")
    return [
      {
        key: "identity_provider",
        text: i.poolProvider,
        placeholder:
          "//iam.googleapis.com/projects/123/locations/global/workloadIdentityPools/pool/providers/name",
      },
      {
        key: "service_account",
        text: i.googleAccount,
        placeholder: "name@project.iam.gserviceaccount.com",
        optional: true,
      },
    ];
  if (host === "bedrock")
    return [
      {
        key: "service_account",
        text: i.role,
        placeholder: "arn:aws:iam::123456789012:role/name",
      },
    ];
  if (kind === "anthropic")
    return [
      { key: "federation_rule", text: i.federationRule, placeholder: "fdrl_…" },
      {
        key: "organization",
        text: i.organization,
        placeholder: "00000000-0000-0000-0000-000000000000",
      },
      {
        key: "service_account",
        text: i.serviceAccount,
        placeholder: "svac_…",
        optional: true,
      },
      { key: "workspace", text: i.workspace, placeholder: "wrkspc_…", optional: true },
    ];
  if (kind === "openai")
    return [
      { key: "identity_provider", text: i.identityProvider, placeholder: "" },
      { key: "service_account", text: i.serviceAccount, placeholder: "" },
    ];
  return [
    {
      key: "identity_provider",
      text: i.binding,
      placeholder: "accounts/name/workloadIdentityBindings/name",
    },
  ];
}

const pair = "grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2";

/** A labelled Segmented: a group is named by its own legend, so it sits outside a label. */
function Choice({ text, children }: { text: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <span aria-hidden className="font-medium text-aui-muted text-aui-xs">
        {text}
      </span>
      {children}
    </div>
  );
}

/**
 * Sets up a provider or changes one, in Settings and in Get Started: at its vendor,
 * on a cloud that hosts its models, or on any server that speaks OpenAI's,
 * Anthropic's or Google's API. A changed provider keeps its key unless a new
 * one is given.
 */
export function ProviderForm({
  editing,
  taken,
  found,
  sources,
  guard,
  needsModel = false,
  submit: submitWords,
  footer,
  onBusy,
  onSaved,
}: {
  editing: Editing;
  /** Names already in use, which a new provider may not take. */
  taken: string[];
  /** The model key variables the server lets the workspace name (`key_refs`), such as `env:ANTHROPIC_API_KEY`. */
  found: string[];
  /** Where a provider may take the server's identity from. Empty when it may not. */
  sources: IdentitySource[];
  /** The deployment's data guard, when it has one. */
  guard?: DataGuard;
  /** A server must name the model the platform's agents answer with. */
  needsModel?: boolean;
  submit?: string;
  /** The form's actions, around its submit button. */
  footer: (save: ReactNode) => ReactNode;
  onBusy?: (busy: boolean) => void;
  onSaved: (saved: ModelProvider) => void;
}) {
  const existing = editing.provider;
  const [host, setHost] = useState<ProviderHost>(hostOf(editing));
  const [kind, setKind] = useState(editing.kind);
  const server = host === "server";
  const cloud = host === "vertex" || host === "bedrock";
  // A kind set up anew starts on the variable the server found for it, such as ANTHROPIC_API_KEY.
  const own =
    existing || host !== "vendor"
      ? undefined
      : found.find((ref) => ref.toLowerCase().includes(kind));
  const [name, setName] = useState(editing.name ?? "");
  const [way, setWay] = useState<SignIn>(
    existing?.workload_identity
      ? "identity"
      : existing?.key_ref || own
        ? "env"
        : existing?.bedrock && !existing.key_stored
          ? "server"
          : "value",
  );
  const [key, setKey] = useState("");
  const [keyRef, setKeyRef] = useState(existing?.key_ref ?? own ?? "");
  const [preset, setPreset] = useState("");
  const [baseURL, setBaseURL] = useState(existing?.base_url ?? "");
  const [project, setProject] = useState(existing?.vertex?.project ?? "");
  const [location, setLocation] = useState(existing?.vertex?.location ?? "global");
  const [region, setRegion] = useState(existing?.bedrock?.region ?? "us-east-1");
  const [identity, setIdentity] = useState<WorkloadIdentity>(
    existing?.workload_identity ?? { source: sources[0] ?? "gcp" },
  );
  const [model, setModel] = useState(existing?.model ?? "");
  const [models, setModels] = useState<string[] | null>(null);
  const [typing, setTyping] = useState(false);
  const [finding, setFinding] = useState(false);
  // Adding a provider is for using it, so a new one starts allowed; saving is the approval.
  const [allowed, setAllowed] = useState(existing ? !!existing.guard_approval : true);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const [findProblem, setFindProblem] = useState<string | null>(null);
  const modelId = useId();

  const chosen = SERVERS.find((s) => s.id === preset);
  const keeps =
    !!existing &&
    (existing.key_stored || !!existing.key_ref) &&
    hostOf({ provider: existing, kind }) === host;

  // Vertex AI takes no key. Only a server the workspace may sign in as can be used.
  const ways: { id: SignIn; label: string }[] = [
    ...(host === "vertex"
      ? []
      : [
          { id: "value" as const, label: words.signIn.value },
          { id: "env" as const, label: words.signIn.env },
        ]),
    ...(cloud && sources.length ? [{ id: "server" as const, label: words.signIn.server }] : []),
    ...(!server && sources.length
      ? [{ id: "identity" as const, label: words.signIn.identity }]
      : []),
  ];
  const signIn = ways.some((w) => w.id === way) ? way : ways[0]?.id;

  const hosts: ProviderHost[] = server
    ? ["server"]
    : [
        "vendor",
        ...(["vertex", "bedrock"] as const).filter((c) =>
          HOSTED[c].kinds.some((k) => k.id === kind),
        ),
      ];

  // An address or a format that changed serves other models.
  const forget = () => {
    setModels(null);
    setFindProblem(null);
  };
  const choosePreset = (id: string) => {
    setPreset(id);
    forget();
    const s = SERVERS.find((x) => x.id === id);
    if (!s) return;
    const format = s.at[kind as Format] ? (kind as Format) : "openai";
    setKind(format);
    setBaseURL(s.at[format] ?? "");
    if (!existing && (!name || SERVERS.some((x) => x.id === name))) setName(s.id);
  };
  const chooseFormat = (format: Format) => {
    setKind(format);
    forget();
    const at = chosen?.at[format];
    if (at) setBaseURL(at);
  };

  // The data guard sends only over TLS.
  const plain = server && /^http:/i.test(baseURL.trim());

  const input = (): ModelProviderInput => {
    const out: ModelProviderInput = { kind };
    if (server && baseURL.trim()) out.base_url = baseURL.trim();
    if (host === "vertex") out.vertex = { project: project.trim(), location: location.trim() };
    if (host === "bedrock") out.bedrock = { region: region.trim() };
    if (signIn === "value" && key.trim()) out.key = key.trim();
    if (signIn === "env" && keyRef.trim()) out.key_ref = keyRef.trim();
    if (signIn === "identity") {
      const w: WorkloadIdentity = { source: identity.source };
      if (w.source === "gcp" && identity.audience?.trim()) w.audience = identity.audience.trim();
      for (const f of identityFields(kind, host)) {
        const value = identity[f.key]?.trim();
        if (value) w[f.key] = value;
      }
      out.workload_identity = w;
    }
    return out;
  };

  const find = () => {
    setFinding(true);
    setFindProblem(null);
    findModels({ ...(existing ? { name: existing.name } : {}), ...input() })
      .then((r) => {
        setModels(r.models);
        setTyping(false);
        if (r.models.length === 0) setFindProblem(words.noModels);
        else if (r.models.length === 1) setModel(r.models[0] ?? "");
      })
      .catch((e) => setFindProblem(message(e, words.findFailed)))
      .finally(() => setFinding(false));
  };

  const save = (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setProblem(null);
    // A cloud's provider goes by its kind's name, which agents name.
    const saveAs = server || existing ? name.trim() : (editing.name ?? kind);
    if (!existing && taken.includes(saveAs)) {
      setProblem(words.taken(saveAs));
      return;
    }
    const set = (next: boolean) => {
      setBusy(next);
      onBusy?.(next);
    };
    set(true);
    api
      .setModelProvider(saveAs, {
        ...input(),
        ...(model.trim() ? { model: model.trim() } : {}),
        ...(guard?.configurable ? { guard_approved: allowed && !plain } : {}),
      })
      .then((saved) => {
        set(false);
        onSaved(saved);
      })
      .catch((err) => {
        set(false);
        setProblem(message(err, words.saveFailed));
      });
  };

  const keyOptional = keeps || server;
  const listed = models && models.length > 0 && !typing;
  const text = (label: string, value: string, onChange: (v: string) => void, more = {}) => (
    <Label text={label}>
      <input
        className={field}
        value={value}
        required
        spellCheck={false}
        autoCapitalize="off"
        onChange={(e) => onChange(e.target.value)}
        {...more}
      />
    </Label>
  );

  return (
    <form
      className="flex min-w-0 flex-col gap-3"
      onSubmit={save}
      aria-label={words.form}
      data-host={host}
    >
      {server && (
        <>
          <div className={pair}>
            {!existing && (
              <Label text={words.server}>
                <NativeSelect value={preset} onChange={(e) => choosePreset(e.target.value)}>
                  <option value="">{words.anotherServer}</option>
                  {SERVERS.map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.name}
                    </option>
                  ))}
                </NativeSelect>
              </Label>
            )}
            <Choice text={words.format}>
              <Segmented
                label={words.format}
                value={kind as Format}
                options={FORMATS.map((f) => ({
                  ...f,
                  disabled: !!chosen && !chosen.at[f.id],
                  title:
                    chosen && !chosen.at[f.id] ? words.noFormat(chosen.name, f.label) : undefined,
                }))}
                onChange={chooseFormat}
              />
            </Choice>
          </div>
          <div className={pair}>
            <Label text={words.name} hint={words.nameHint}>
              <input
                className={field}
                value={name}
                disabled={!!existing}
                maxLength={63}
                pattern="[a-z0-9][a-z0-9-]*"
                required
                onChange={(e) => setName(e.target.value.toLowerCase())}
              />
            </Label>
            <Label text={words.baseURL} hint={words.baseURLHint}>
              <input
                className={field}
                type="url"
                required
                placeholder={example[kind as Format]}
                value={baseURL}
                onChange={(e) => {
                  setBaseURL(e.target.value);
                  forget();
                }}
              />
            </Label>
          </div>
        </>
      )}
      {editing.host && cloud && !existing ? (
        <Choice text={words.models}>
          <Segmented
            label={words.models}
            value={kind}
            options={HOSTED[host].kinds}
            onChange={(k) => {
              setKind(k);
              setModel("");
            }}
          />
        </Choice>
      ) : (
        hosts.length > 1 && (
          <Label text={words.runsOn}>
            <NativeSelect
              value={host}
              onChange={(e) => {
                setHost(e.target.value as ProviderHost);
                forget();
              }}
            >
              {hosts.map((h) => (
                <option key={h} value={h} disabled={h === "vertex" && !sources.length}>
                  {h === "vertex" || h === "bedrock" ? HOSTED[h].name : vendorAPI[kind]}
                </option>
              ))}
            </NativeSelect>
          </Label>
        )
      )}
      {host === "vertex" && (
        <div className={pair}>
          {text(words.project, project, setProject)}
          {text(words.location, location, setLocation)}
        </div>
      )}
      {host === "bedrock" && text(words.region, region, setRegion)}
      {signIn && (
        <div className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
          <Label text={cloud ? words.signIn.title : words.key}>
            <NativeSelect
              aria-label={words.signIn.label}
              value={signIn}
              onChange={(e) => setWay(e.target.value as SignIn)}
            >
              {ways.map((w) => (
                <option key={w.id} value={w.id}>
                  {w.label}
                </option>
              ))}
            </NativeSelect>
          </Label>
          {signIn === "value" && (
            <Label
              text={words.value}
              hint={keeps ? words.keepsKey : server ? words.keyIfAny : words.keptHint}
            >
              <input
                className={field}
                type="password"
                autoComplete="off"
                required={!keyOptional}
                value={key}
                onChange={(e) => setKey(e.target.value)}
              />
            </Label>
          )}
          {signIn === "env" && (
            <div className="flex min-w-0 flex-col gap-3">
              {found.length > 0 && (
                <Label text={words.variable} hint={words.foundHint}>
                  <NativeSelect
                    aria-label={words.variable}
                    value={found.includes(keyRef) ? keyRef : ""}
                    onChange={(e) => setKeyRef(e.target.value)}
                  >
                    {found.map((ref) => (
                      <option key={ref} value={ref}>
                        {ref.replace(/^env:/, "")}
                      </option>
                    ))}
                    <option value="">{words.otherVariable}</option>
                  </NativeSelect>
                </Label>
              )}
              {!found.includes(keyRef) && (
                <Label
                  text={found.length ? words.otherVariable : words.variable}
                  hint={words.variableHint}
                >
                  <input
                    className={field}
                    placeholder="env:HUMAGEN_ANTHROPIC_KEY"
                    required={!keyOptional}
                    value={keyRef}
                    onChange={(e) => setKeyRef(e.target.value)}
                  />
                </Label>
              )}
            </div>
          )}
          {signIn === "identity" && (
            <div className="flex min-w-0 flex-col gap-3">
              <Label text={words.identity.source}>
                <NativeSelect
                  value={identity.source}
                  onChange={(e) =>
                    setIdentity({ ...identity, source: e.target.value as IdentitySource })
                  }
                >
                  {sources.map((s) => (
                    <option key={s} value={s}>
                      {words.identity.sources[s]}
                    </option>
                  ))}
                </NativeSelect>
              </Label>
              {identityFields(kind, host).map((f) => (
                <Label key={f.key} text={f.optional ? words.optional(f.text) : f.text}>
                  <input
                    className={field}
                    value={identity[f.key] ?? ""}
                    required={!f.optional}
                    placeholder={f.placeholder}
                    spellCheck={false}
                    autoCapitalize="off"
                    onChange={(e) => setIdentity({ ...identity, [f.key]: e.target.value })}
                  />
                </Label>
              ))}
              {identity.source === "gcp" && host !== "vertex" && (
                <Label text={words.optional(words.identity.audience)}>
                  <input
                    className={field}
                    value={identity.audience ?? ""}
                    spellCheck={false}
                    onChange={(e) => setIdentity({ ...identity, audience: e.target.value })}
                  />
                </Label>
              )}
            </div>
          )}
        </div>
      )}
      {(server || cloud || !!existing?.model) && (
        <div className="flex min-w-0 flex-col gap-1">
          <label htmlFor={modelId} className="font-medium text-aui-muted text-aui-xs">
            {server && needsModel ? words.model : words.optional(words.model)}
          </label>
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <div className="min-w-48 flex-1">
              {listed ? (
                <NativeSelect
                  id={modelId}
                  value={models.includes(model) ? model : ""}
                  required={needsModel}
                  onChange={(e) => {
                    if (e.target.value === "\n") {
                      setTyping(true);
                      setModel("");
                    } else setModel(e.target.value);
                  }}
                >
                  <option value="">{words.chooseModel}</option>
                  {models.map((m) => (
                    <option key={m} value={m}>
                      {m}
                    </option>
                  ))}
                  <option value={"\n"}>{words.otherModel}</option>
                </NativeSelect>
              ) : (
                <input
                  id={modelId}
                  className={field}
                  value={model}
                  maxLength={200}
                  required={server && needsModel}
                  spellCheck={false}
                  autoCapitalize="off"
                  onChange={(e) => setModel(e.target.value)}
                />
              )}
            </div>
            {server && (
              <button
                type="button"
                className={button}
                disabled={finding || !baseURL.trim()}
                onClick={find}
              >
                {finding ? words.finding : words.find}
              </button>
            )}
          </div>
          <span className="text-aui-2xs text-aui-muted">{words.modelHint}</span>
          <Problem message={findProblem} />
        </div>
      )}
      {guard?.configurable && (
        <div className="flex min-w-0 items-center justify-between gap-3">
          <div className="flex min-w-0 flex-col">
            <span className="text-aui-fg text-aui-sm">{words.guard.allow}</span>
            <span className="text-aui-2xs text-aui-muted">
              {plain ? words.guard.httpsOnly : words.guard.allowHint}
            </span>
          </div>
          <Switch
            type="button"
            aria-label={words.guard.allow}
            checked={allowed && !plain}
            disabled={plain}
            onCheckedChange={setAllowed}
          />
        </div>
      )}
      {guard && !guard.configurable && (
        <p className="text-aui-muted text-aui-xs">{words.guard.locked}</p>
      )}
      <Problem message={problem} />
      {footer(
        <button type="submit" className={primary} disabled={busy || !signIn}>
          {busy
            ? words.saving
            : (submitWords ?? (existing ? words.save : server ? words.addEndpoint : words.setup))}
        </button>,
      )}
    </form>
  );
}
