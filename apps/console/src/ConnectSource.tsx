import { defaultCopy } from "@humagen/components";
import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { type FormEvent, type ReactNode, useEffect, useState } from "react";
import { api } from "./api.ts";
import { sourceProblem } from "./SourceLifecycle.tsx";
import { button, field, Label, Problem, primary } from "./ui.tsx";

const words = defaultCopy.sourceOperations;

/** Connects a source of knowledge that another system holds: a folder, a page, a bucket. */
export function ConnectSource({
  onCreated,
  onCancel,
  initialProvider = "drive",
  initialName = "",
  footer,
}: {
  onCreated: (name: string) => void;
  onCancel?: () => void;
  initialName?: string;
  /** The actions, where the form is a screen of a guide: what it connects is chosen by then. */
  footer?: (busy: boolean) => ReactNode;
  initialProvider?: "drive" | "onedrive" | "notion" | "gcs" | "s3";
}) {
  const [name, setName] = useState(initialName);
  const [description, setDescription] = useState("");
  const [provider, setProvider] = useState<string>(initialProvider);
  const [origin, setOrigin] = useState("");
  const [project, setProject] = useState("~");
  const [projects, setProjects] = useState<Awaited<ReturnType<typeof api.projects>>>([]);
  useEffect(() => {
    let active = true;
    api
      .projects()
      .then((items) => {
        if (active) setProjects(items);
      })
      .catch(() => {});
    return () => {
      active = false;
    };
  }, []);
  const [mode, setMode] = useState<"indexed" | "live" | "hybrid">(
    initialProvider === "gcs" || initialProvider === "s3" ? "indexed" : "live",
  );
  const [scheduled, setScheduled] = useState(false);
  const [every, setEvery] = useState("60");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true);
    setProblem(null);
    try {
      await api.createSource(name, description, {
        provider,
        origin,
        project,
        mode,
        sync_every_seconds: mode !== "live" && scheduled ? Number(every) * 60 : 0,
      });
      onCreated(name);
    } catch (error) {
      setProblem(sourceProblem(error));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form
      aria-label={words.newSource}
      className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2"
      onSubmit={submit}
    >
      <Problem message={problem} />
      <Label text={words.name}>
        <input
          className={field}
          required
          disabled={busy}
          maxLength={40}
          pattern={"[a-z0-9][a-z0-9\\-]{0,39}"}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
      </Label>
      <Label text={words.description}>
        <input
          className={field}
          maxLength={500}
          disabled={busy}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
        />
      </Label>
      {!footer && (
        <Label text={words.provider}>
          <NativeSelect
            aria-label={words.provider}
            value={provider}
            onChange={(e) => {
              setProvider(e.target.value);
              if (e.target.value === "gcs" || e.target.value === "s3") setMode("indexed");
            }}
          >
            <NativeSelectOption value="gcs">Google Cloud Storage</NativeSelectOption>
            <NativeSelectOption value="s3">Amazon S3</NativeSelectOption>
            <NativeSelectOption value="drive">
              {defaultCopy.sourceLifecycle.providers.drive}
            </NativeSelectOption>
            <NativeSelectOption value="onedrive">
              {defaultCopy.sourceLifecycle.providers.onedrive}
            </NativeSelectOption>
            <NativeSelectOption value="notion">
              {defaultCopy.sourceLifecycle.providers.notion}
            </NativeSelectOption>
          </NativeSelect>
        </Label>
      )}
      <Label text={words.mode}>
        <NativeSelect
          aria-label={words.mode}
          value={mode}
          onChange={(e) => setMode(e.target.value as typeof mode)}
        >
          {Object.entries(defaultCopy.sourceLifecycle.modes)
            .filter(([value]) => (provider !== "gcs" && provider !== "s3") || value === "indexed")
            .map(([value, label]) => (
              <NativeSelectOption key={value} value={value}>
                {label}
              </NativeSelectOption>
            ))}
        </NativeSelect>
      </Label>
      <p className="text-aui-xs leading-5 text-aui-muted sm:col-span-2">
        {defaultCopy.sourceCatalog.refreshHint}
      </p>
      {mode !== "live" && (
        <>
          <Label text={defaultCopy.sourceCatalog.cadence}>
            <NativeSelect
              aria-label={defaultCopy.sourceCatalog.cadence}
              value={scheduled ? "scheduled" : "manual"}
              onChange={(event) => setScheduled(event.target.value === "scheduled")}
            >
              <NativeSelectOption value="manual">
                {defaultCopy.sourceCatalog.onDemand}
              </NativeSelectOption>
              <NativeSelectOption value="scheduled">
                {defaultCopy.sourceCatalog.scheduled}
              </NativeSelectOption>
            </NativeSelect>
          </Label>
          {scheduled && (
            <Label text={defaultCopy.sourceCatalog.everyMinutes}>
              <input
                className={field}
                type="number"
                min={1}
                max={10080}
                required
                value={every}
                onChange={(event) => setEvery(event.target.value)}
              />
            </Label>
          )}
        </>
      )}
      <Label
        text={
          provider === "notion"
            ? "Notion page ID"
            : provider === "drive"
              ? "Google Drive folder ID"
              : provider === "onedrive"
                ? defaultCopy.sourceCatalog.onedriveOrigin
                : provider === "gcs"
                  ? "Cloud Storage bucket"
                  : "S3 bucket"
        }
      >
        <input
          className={field}
          required
          maxLength={128}
          value={origin}
          onChange={(e) => setOrigin(e.target.value)}
        />
      </Label>
      <Label text={words.project} hint={words.scopeHint}>
        <NativeSelect
          aria-label={words.project}
          value={project}
          onChange={(e) => setProject(e.target.value)}
        >
          <NativeSelectOption value="~">Workspace</NativeSelectOption>
          {projects
            .filter((p) => p.name !== "")
            .map((p) => (
              <NativeSelectOption key={p.name} value={p.name}>
                {p.title || p.name}
              </NativeSelectOption>
            ))}
        </NativeSelect>
      </Label>
      {footer ? (
        <div className="sm:col-span-2">{footer(busy)}</div>
      ) : (
        <div className="flex flex-wrap gap-2">
          <button type="submit" className={primary} disabled={busy}>
            {words.create}
          </button>
          <button type="button" className={button} onClick={onCancel}>
            {words.cancel}
          </button>
        </div>
      )}
    </form>
  );
}
