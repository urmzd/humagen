import { NativeSelect, NativeSelectOption } from "@humagen/renderweb/ui/native-select";
import { useEffect, useState } from "react";
import { type AgentHome, ApiError, call, type ProjectView } from "./api.ts";
import { homeName, titleOf } from "./projects.ts";
import { href } from "./route.ts";
import { SettingRow } from "./SettingsParts.tsx";
import { type AgentSessionSummary, sessionCenter } from "./sessionCenter.ts";
import { button, Problem, primary, textAction, textLink } from "./ui.tsx";

type Scope = NonNullable<AgentHome["scope"]>;
/** Says where an agent answers. Read with this page only, so Home does not load it. */
const setAgentScope = (
  agent: string,
  input: { project: string; scope: Scope; session?: string; approve_expansion?: boolean },
) => call<AgentHome>("PUT", `/api/v1/agents/${encodeURIComponent(agent)}/home`, input);

type Props = {
  name: string;
  home?: string;
  scope?: Scope;
  session?: string;
  entryAgent: string;
  tree: ProjectView[];
  personalProject?: string;
  canWrite: boolean;
  canGovern: boolean;
  canReadRuns: boolean;
  onSaved: () => void;
};

export function AgentScopeEditor({
  name,
  home,
  scope,
  session,
  entryAgent,
  tree,
  personalProject,
  canWrite,
  canGovern,
  canReadRuns,
  onSaved,
}: Props) {
  const current = homeName(home);
  const [kind, setKind] = useState<Scope | "">(scope ?? "");
  const [project, setProject] = useState(current);
  const [selected, setSelected] = useState(session ?? "");
  const [approved, setApproved] = useState(false);
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");
  const [saved, setSaved] = useState(false);
  const eligible = tree.filter(
    (p) =>
      p.name &&
      p.name !== "~" &&
      !p.archived &&
      (p.access.role === "owner" || canGovern) &&
      (p.kind !== "company" || canGovern) &&
      (!p.personal_owner || p.name === homeName(personalProject)),
  );
  const editable = canWrite && (!current || eligible.some((p) => p.name === current));
  const target = kind === "workspace" ? "" : project;
  const changed =
    !!kind &&
    (kind !== scope || target !== current || (kind === "session" && selected !== (session ?? "")));
  const expands = !!current && (current !== target || scope === "session");
  const valid =
    kind === "workspace" ||
    (eligible.some((p) => p.name === target) && (kind !== "session" || !!selected));
  const disabled = !editable || saving || saved;
  const reset = () => {
    setApproved(false);
    setProblem("");
  };
  const save = async () => {
    if (!kind || disabled || !valid || !changed || (expands && !approved)) return;
    setSaving(true);
    try {
      await setAgentScope(name, {
        scope: kind,
        project: target || "~",
        ...(kind === "session" ? { session: selected } : {}),
        ...(expands ? { approve_expansion: true } : {}),
      });
      setSaved(true);
      onSaved();
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Could not save the agent scope. Try again.");
    } finally {
      setSaving(false);
    }
  };
  return (
    <>
      <SettingRow
        field
        label="Where it runs"
        hint={
          kind === "session"
            ? "Only the coordinator in this session can assign work."
            : kind === "project"
              ? "Only in the selected project. Child projects are excluded."
              : kind === "workspace"
                ? "In any project that allows this agent."
                : "Project rules and visibility determine where this agent can run."
        }
        control={
          <NativeSelect
            aria-label="Where it runs"
            disabled={disabled}
            value={kind}
            onChange={(e) => {
              reset();
              setKind(e.target.value as Scope | "");
              setSelected(session ?? "");
              setProject(current);
            }}
          >
            {!scope && <NativeSelectOption value="">Follow access rules</NativeSelectOption>}
            <NativeSelectOption value="workspace">Workspace</NativeSelectOption>
            <NativeSelectOption value="project">Project</NativeSelectOption>
            {(canReadRuns || scope === "session") && (
              <NativeSelectOption value="session" disabled={!canReadRuns}>
                Session
              </NativeSelectOption>
            )}
          </NativeSelect>
        }
      />
      {(kind === "project" || kind === "session") && (
        <SettingRow
          field
          label="Project"
          hint={
            eligible.length === 0 && editable
              ? "You need to own a project to assign this agent."
              : "Project readers can see this agent."
          }
          control={
            <NativeSelect
              aria-label="Project"
              value={project}
              disabled={disabled || !eligible.length}
              onChange={(e) => {
                reset();
                setProject(e.target.value);
                setSelected("");
              }}
            >
              <NativeSelectOption value="">Select a project</NativeSelectOption>
              {project && !eligible.some((p) => p.name === project) && (
                <NativeSelectOption value={project}>{project}</NativeSelectOption>
              )}
              {eligible.map((p) => (
                <NativeSelectOption key={p.name} value={p.name}>
                  {titleOf(p)}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
        />
      )}
      {kind === "session" && project && (
        <SessionPicker
          key={project}
          project={project}
          entryAgent={entryAgent}
          current={current === project ? session : undefined}
          value={selected}
          canRead={canReadRuns}
          disabled={disabled}
          onChange={(id) => {
            reset();
            setSelected(id);
          }}
        />
      )}
      {changed && (
        <div className="space-y-3 px-4 py-3 text-aui-sm">
          {problem && <Problem message={problem} />}
          {saved ? (
            <output>Scope saved.</output>
          ) : (
            <>
              {expands && (
                <label className="flex items-start gap-2">
                  <input
                    className="mt-1"
                    type="checkbox"
                    checked={approved}
                    disabled={saving}
                    onChange={(e) => setApproved(e.target.checked)}
                  />
                  <span>
                    {kind === "workspace"
                      ? "I approve making this agent available across the workspace."
                      : kind === "project"
                        ? "I approve moving this agent to the selected project."
                        : "I approve moving this agent to the selected session."}{" "}
                    Project notes stay in their original project.
                  </span>
                </label>
              )}
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  className={button}
                  disabled={saving}
                  onClick={() => {
                    reset();
                    setKind(scope ?? "");
                    setProject(current);
                    setSelected(session ?? "");
                  }}
                >
                  Cancel
                </button>
                <button
                  type="button"
                  className={primary}
                  disabled={!valid || disabled || (expands && !approved)}
                  onClick={() => void save()}
                >
                  {saving ? "Saving…" : "Save scope"}
                </button>
              </div>
            </>
          )}
        </div>
      )}
    </>
  );
}

function SessionPicker({
  project,
  entryAgent,
  current,
  value,
  canRead,
  disabled,
  onChange,
}: {
  project: string;
  entryAgent: string;
  current?: string;
  value: string;
  canRead: boolean;
  disabled: boolean;
  onChange: (id: string) => void;
}) {
  const [rows, setRows] = useState<AgentSessionSummary[]>([]);
  const [next, setNext] = useState("");
  const [after, setAfter] = useState("");
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  // biome-ignore lint/correctness/useExhaustiveDependencies: attempt retries the same page
  useEffect(() => {
    if (!canRead) return;
    let live = true;
    setLoading(true);
    setFailed(false);
    sessionCenter
      .sessions({ roots: "true", agent: entryAgent, project, ...(after ? { after } : {}) })
      .then((page) => {
        if (!live) return;
        setRows((prev) => [
          ...prev,
          ...page.sessions.filter(
            (s) =>
              s.project === project && s.agent === entryAgent && !prev.some((p) => p.id === s.id),
          ),
        ]);
        setNext(page.next || "");
      })
      .catch(() => {
        if (live) setFailed(true);
      })
      .finally(() => {
        if (live) setLoading(false);
      });
    return () => {
      live = false;
    };
  }, [entryAgent, project, after, attempt, canRead]);
  const placeholder = !canRead
    ? "Session unavailable"
    : loading
      ? "Loading sessions…"
      : failed
        ? "Could not load sessions"
        : rows.length
          ? "Select a session"
          : "No coordinator sessions";
  return (
    <SettingRow
      field
      label="Session"
      hint={
        current && (
          <a className={textLink} href={href({ page: "conversation", id: current })}>
            Open current session
          </a>
        )
      }
      control={
        <div className="space-y-2">
          <NativeSelect
            aria-label="Session"
            disabled={disabled || !canRead || !rows.length}
            value={value}
            onChange={(e) => onChange(e.target.value)}
          >
            <NativeSelectOption value="">{placeholder}</NativeSelectOption>
            {current && !rows.some((s) => s.id === current) && (
              <NativeSelectOption value={current}>Current session</NativeSelectOption>
            )}
            {rows.map((s) => (
              <NativeSelectOption key={s.id} value={s.id}>
                {s.title || s.id}
              </NativeSelectOption>
            ))}
          </NativeSelect>
          {failed ? (
            <button type="button" className={textAction} onClick={() => setAttempt((n) => n + 1)}>
              Retry
            </button>
          ) : (
            next &&
            !loading && (
              <button type="button" className={textAction} onClick={() => setAfter(next)}>
                Load more sessions
              </button>
            )
          )}
        </div>
      }
    />
  );
}
