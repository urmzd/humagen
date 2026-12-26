import { defaultCopy } from "@humagen/components";
import { DatabaseIcon, EyeOffIcon, FileIcon } from "@humagen/renderweb";
import { toast } from "@humagen/renderweb/ui/sonner";
import { DrawerFooter } from "@humagen/web";
import { type FormEvent, type ReactNode, useEffect, useId, useState } from "react";
import { ApiError, api, type Corpus, type ProjectView } from "./api.ts";
import { ConnectionLogo } from "./ConnectionLogo.tsx";
import { connectionApi } from "./connectionApi.ts";
import { namedReaders, nameOf, type ReaderMode, readerMode } from "./corpora.ts";
import { type Pickable, PickMany } from "./PickMany.tsx";
import { type Token, TokenField } from "./TokenField.tsx";
import { button, field, Label, Problem, primary } from "./ui.tsx";

/*
 * The parts a knowledge base's page (Corpora.tsx) and its guide
 * (CorpusSetup.tsx) are both made of.
 */

const words = defaultCopy.corpora;
/** A corpus or source name (corpora.ts NAME) as an input's pattern, which is read with the `v` flag: a literal dash is escaped. */
export const NAME_PATTERN = "[a-z0-9][a-z0-9\\-]{0,62}";

export const conflict = (e: unknown) => e instanceof ApiError && e.status === 409;
export const message = (e: unknown) => (e instanceof ApiError ? e.message : words.failed);

export function providerLabel(provider: string): string {
  return words.providers[provider] ?? provider;
}

/** A provider's mark: its logo, or a neutral one where a brand has none. */
export function ProviderMark({ provider, small }: { provider?: string; small?: boolean }) {
  const size = small ? 14 : 20;
  if (!provider) return <EyeOffIcon size={size} className="text-aui-muted" />;
  if (provider === "manual") return <FileIcon size={size} className="text-aui-muted" />;
  if (provider === "s3" || provider === "gcs")
    return <DatabaseIcon size={size} className="text-aui-muted" />;
  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 ${small ? "[&>*]:size-3.5 [&>span]:text-aui-2xs [&>span]:leading-none" : "[&>*]:size-5"}`}
    >
      <ConnectionLogo id={provider} name={providerLabel(provider)} />
    </span>
  );
}

/**
 * The projects a corpus can be shared with, and their titles. People are not
 * listed here: each person field searches the directory as the person types
 * (TokenField), so anyone in a workspace of any size can be picked, and the
 * corpus names its own people (`owner_name`, a reader's `display`).
 */
export function useDirectory() {
  const [projects, setProjects] = useState<ProjectView[]>([]);
  useEffect(() => {
    let live = true;
    api.projects().then(
      (all) => live && setProjects(all),
      () => {},
    );
    return () => {
      live = false;
    };
  }, []);
  const projectName = (name: string) => {
    const p = projects.find((x) => x.name === name);
    return p?.title || name;
  };
  const projectOptions: Pickable[] = projects
    .filter((p) => p.name !== "")
    .map((p) => ({ value: p.name, label: p.title || p.name }));
  return { projectOptions, projectName };
}

export interface ReadersDraft {
  mode: ReaderMode;
  /** Each person by @handle, or by subject where the directory has no handle for them. */
  people: string[];
  projects: string[];
}

/** A corpus's person readers as the people field holds them: by @handle where known, named as the corpus names them. */
export const personTokens = (corpus?: Corpus): Token[] =>
  (corpus?.readers ?? [])
    .filter((r) => r.kind === "person" && r.name)
    .map((r) => ({
      value: r.handle ? `@${r.handle}` : (r.name as string),
      label: r.display || (r.handle ? `@${r.handle}` : (r.name as string)),
      hint: r.handle ? `@${r.handle}` : undefined,
    }));

export const draftOf = (corpus?: Corpus): ReadersDraft => ({
  mode: readerMode(corpus?.readers ?? []),
  people: personTokens(corpus).map((t) => t.value),
  projects: namedReaders(corpus?.readers ?? [], "project"),
});

/** Who can read a corpus: its owner alone, the workspace, or people and projects. */
export function ReadersField({
  value,
  onChange,
  directory,
  named = [],
}: {
  value: ReadersDraft;
  onChange: (next: ReadersDraft) => void;
  directory: ReturnType<typeof useDirectory>;
  /** The people who read it now, named as the corpus names them. */
  named?: Token[];
}) {
  const group = useId();
  const choices: [ReaderMode, string][] = [
    ["me", words.form.onlyMe],
    ["workspace", words.form.workspace],
    ["chosen", words.form.chosen],
  ];
  return (
    <fieldset className="flex min-w-0 flex-col gap-1">
      <legend className="pb-1 text-aui-xs font-medium text-aui-muted">{words.form.readers}</legend>
      {choices.map(([mode, label]) => (
        <label key={mode} className="flex min-h-8 items-center gap-2 text-aui-sm text-aui-fg">
          <input
            type="radio"
            className="accent-aui-fg"
            name={group}
            checked={value.mode === mode}
            onChange={() => onChange({ ...value, mode })}
          />
          {label}
        </label>
      ))}
      {value.mode === "chosen" && (
        <div className="pt-2 pl-6">
          <ChosenReaders value={value} onChange={onChange} directory={directory} named={named} />
        </div>
      )}
    </fieldset>
  );
}

/** The people and projects that read a knowledge base, where they are chosen. */
export function ChosenReaders({
  value,
  onChange,
  directory,
  named = [],
}: Parameters<typeof ReadersField>[0]) {
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1">
        <span className="text-aui-xs font-medium text-aui-muted">{words.form.people}</span>
        <TokenField
          label={words.form.people}
          people
          empty={words.form.none}
          options={named}
          value={value.people}
          onChange={(people) => onChange({ ...value, people })}
        />
      </div>
      <div className="flex flex-col gap-1">
        <span className="text-aui-xs font-medium text-aui-muted">{words.form.projects}</span>
        <PickMany
          label={words.form.projects}
          add={words.form.add}
          empty={words.form.none}
          options={directory.projectOptions}
          value={value.projects}
          onChange={(projects) => onChange({ ...value, projects })}
        />
      </div>
    </div>
  );
}

/** A refusal in words: restricting needs a workspace admin, which the server says as a bare 403. */
export function refusal(e: unknown, label?: string): string {
  if (e instanceof ApiError && e.status === 403 && label === "restricted")
    return words.labels.adminNeeded;
  return message(e);
}

/** Starts the person's own BigQuery connection: Google sign-in, then back to the console. */
export function startBigQueryLogin(onError: (message: string) => void) {
  connectionApi
    .authorize("bigquery", { scope: "person" })
    .then((auth) => {
      sessionStorage.setItem("humagen.connection.provider", auth.provider ?? "bigquery");
      window.location.assign(auth.url);
    })
    .catch((e) => onError(message(e)));
}

export type NewSource = "manual" | "drive" | "notion" | "s3" | "gcs" | "bigquery" | "snowflake";
export const NEW_SOURCES: NewSource[] = [
  "manual",
  "drive",
  "notion",
  "s3",
  "gcs",
  "bigquery",
  "snowflake",
];

/** A Snowflake warehouse that holds no credential, made inside the corpus. */
export function SnowflakeSetup({
  corpus,
  onCreated,
  onCancel,
  footer,
}: {
  onCancel?: () => void;
  /** The actions, where the form is a screen of a guide. */
  footer?: (busy: boolean) => ReactNode;
  corpus: string;
  onCreated: (connector: string) => Promise<void>;
}) {
  const sf = words.snowflake;
  const [draft, setDraft] = useState({
    name: nameOf(words.add.snowflakeName(corpus)),
    account: "",
    database: "",
    warehouse: "",
    role: "",
    token: "OAUTH" as "OAUTH" | "PROGRAMMATIC_ACCESS_TOKEN",
  });
  const group = useId();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const set = (key: keyof typeof draft) => (e: { target: { value: string } }) =>
    setDraft((d) => ({ ...d, [key]: key === "name" ? nameOf(e.target.value) : e.target.value }));
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      const connector = await api.createSnowflakeConnector({
        name: draft.name,
        account: draft.account.trim(),
        database: draft.database.trim(),
        warehouse: draft.warehouse.trim(),
        ...(draft.role.trim() ? { role: draft.role.trim() } : {}),
        token_type: draft.token,
      });
      await onCreated(connector.name);
    } catch (err) {
      setProblem(message(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      aria-label={providerLabel("snowflake")}
      className="flex min-w-0 flex-col gap-4"
      onSubmit={submit}
    >
      <Problem message={problem} />
      <Label text={words.form.name} hint={words.form.nameHint}>
        <input
          className={field}
          required
          pattern={NAME_PATTERN}
          value={draft.name}
          onChange={set("name")}
        />
      </Label>
      <Label text={sf.account} hint={sf.accountHint}>
        <input className={field} required value={draft.account} onChange={set("account")} />
      </Label>
      <Label text={sf.database}>
        <input className={field} required value={draft.database} onChange={set("database")} />
      </Label>
      <Label text={sf.warehouse}>
        <input className={field} required value={draft.warehouse} onChange={set("warehouse")} />
      </Label>
      <Label text={sf.role}>
        <input className={field} value={draft.role} onChange={set("role")} />
      </Label>
      <fieldset className="flex min-w-0 flex-col gap-1">
        <legend className="pb-1 text-aui-xs font-medium text-aui-muted">{sf.tokenType}</legend>
        {(
          [
            ["OAUTH", sf.oauth],
            ["PROGRAMMATIC_ACCESS_TOKEN", sf.pat],
          ] as const
        ).map(([value, label]) => (
          <label key={value} className="flex min-h-8 items-center gap-2 text-aui-sm text-aui-fg">
            <input
              type="radio"
              className="accent-aui-fg"
              name={group}
              checked={draft.token === value}
              onChange={() => setDraft((d) => ({ ...d, token: value }))}
            />
            {label}
          </label>
        ))}
      </fieldset>
      {footer?.(busy) ?? (
        <DrawerFooter>
          <button type="button" className={button} onClick={onCancel}>
            {words.form.cancel}
          </button>
          <button type="submit" className={primary} disabled={busy}>
            {sf.create}
          </button>
        </DrawerFooter>
      )}
    </form>
  );
}

/**
 * The reader's own login to a warehouse: a reference to their token, or the
 * token itself where the workspace keeps values. A refusal says why, in the
 * server's words, since the workspace decides which it takes.
 */
export function LoginForm({
  connector,
  onSaved,
  onCancel,
  footer,
}: {
  connector: string;
  onSaved: () => void;
  onCancel?: () => void;
  /** The actions, where the form is a screen of a guide. */
  footer?: (busy: boolean) => ReactNode;
}) {
  const lw = words.login;
  const group = useId();
  const [kind, setKind] = useState<"ref" | "value">("ref");
  const [ref, setRef] = useState("");
  const [value, setValue] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await api.putCatalogLogin(connector, kind === "ref" ? { ref: ref.trim() } : { value });
      toast.success(lw.saved);
      onSaved();
    } catch (err) {
      setProblem(message(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      aria-label={lw.title(connector)}
      className="flex min-w-0 flex-col gap-4"
      onSubmit={submit}
    >
      <Problem message={problem} />
      <fieldset className="flex min-w-0 flex-col gap-1">
        <legend className="pb-1 text-aui-xs font-medium text-aui-muted">{lw.kind}</legend>
        {(
          [
            ["ref", lw.ref],
            ["value", lw.value],
          ] as const
        ).map(([id, label]) => (
          <label key={id} className="flex min-h-8 items-center gap-2 text-aui-sm text-aui-fg">
            <input
              type="radio"
              className="accent-aui-fg"
              name={group}
              checked={kind === id}
              onChange={() => setKind(id)}
            />
            {label}
          </label>
        ))}
      </fieldset>
      {kind === "ref" ? (
        <Label text={lw.refLabel} hint={lw.refHint}>
          <input
            className={field}
            required
            maxLength={512}
            spellCheck={false}
            value={ref}
            onChange={(e) => setRef(e.target.value)}
          />
        </Label>
      ) : (
        <Label text={lw.valueLabel}>
          <input
            className={field}
            type="password"
            autoComplete="off"
            required
            maxLength={8192}
            value={value}
            onChange={(e) => setValue(e.target.value)}
          />
        </Label>
      )}
      {footer?.(busy) ?? (
        <DrawerFooter>
          <button type="button" className={button} onClick={onCancel}>
            {words.form.cancel}
          </button>
          <button type="submit" className={primary} disabled={busy}>
            {lw.save}
          </button>
        </DrawerFooter>
      )}
    </form>
  );
}
