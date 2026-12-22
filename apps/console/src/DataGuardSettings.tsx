import { defaultCopy } from "@humagen/components";
import { NativeSelect } from "@humagen/renderweb/ui/native-select";
import { Switch } from "@humagen/renderweb/ui/switch";
import { useState } from "react";
import { ApiError } from "./api.ts";
import {
  type DataGuard,
  type GuardInspection,
  type GuardPolicy,
  setGuardPolicy,
} from "./providerApi.ts";
import { Problem } from "./ui.tsx";

const words = defaultCopy.modelProviders.guard;
const row = "flex min-w-0 flex-wrap items-center justify-between gap-3 px-3 py-2.5";
const hint = "text-aui-muted text-aui-xs";

/**
 * What the workspace decides for the deployment's data guard, where the deployment lets
 * it: projects its policy does not list, and how each request is inspected. What the
 * deployment's policy states wins. An address is approved in its provider's form.
 */
export function DataGuardSettings({
  guard,
  canEdit,
  onChanged,
}: {
  guard: DataGuard;
  canEdit: boolean;
  onChanged: (next: DataGuard) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<string | null>(null);
  const save = (change: Partial<GuardPolicy>) => {
    if (busy) return;
    setBusy(true);
    setProblem(null);
    setGuardPolicy({ ...guard, ...change })
      .then(onChanged)
      .catch((e) => setProblem(e instanceof ApiError ? e.message : words.failed))
      .finally(() => setBusy(false));
  };
  if (!guard.configurable) return <p className="text-aui-muted text-aui-sm">{words.locked}</p>;
  return (
    <>
      <div className="min-w-0 divide-y divide-aui-border rounded-aui-lg border border-aui-border">
        <div className={row}>
          <div className="flex min-w-0 flex-1 flex-col">
            <span className="text-aui-fg text-aui-sm">{words.openProjects}</span>
            <span className={hint}>{words.openProjectsHint}</span>
          </div>
          <Switch
            type="button"
            aria-label={words.openProjects}
            checked={guard.open_projects}
            aria-busy={busy || undefined}
            disabled={!canEdit}
            onCheckedChange={(open_projects) => save({ open_projects })}
          />
        </div>
        <div className={row}>
          <div className="flex min-w-0 flex-1 basis-48 flex-col">
            <span className="text-aui-fg text-aui-sm">{words.inspect}</span>
            <span className={hint}>{words.modeHints[guard.inspect]}</span>
          </div>
          <div className="w-56 max-w-full">
            <NativeSelect
              aria-label={words.inspect}
              value={guard.inspect}
              disabled={!canEdit || busy}
              onChange={(e) => save({ inspect: e.target.value as GuardInspection })}
            >
              <option value="model">{words.modes.model}</option>
              <option value="secrets">{words.modes.secrets}</option>
            </NativeSelect>
          </div>
        </div>
      </div>
      <Problem message={problem} />
    </>
  );
}
