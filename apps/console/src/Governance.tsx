import { useEffect, useState } from "react";
import {
  ApiError,
  type CallApproval,
  type CallCallers,
  type CallPolicy,
  type CallPolicyInput,
  callGovernance,
  type Reach,
  type Revision,
} from "./api.ts";
import { ApproversField, ROLES } from "./approvers.tsx";
import { settingName } from "./SettingsFormRow.tsx";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { TokenField } from "./TokenField.tsx";
import { AgentMark, ago, boxedRow, button, field, Problem, primary } from "./ui.tsx";

const HOURS = [1, 4, 24, 72, 168];
/** A wait in the largest unit that holds it whole: "1 hour", "2 days", "90 minutes". */
const waitWords = (seconds: number) => {
  const [n, unit] =
    seconds % 86400 === 0
      ? [seconds / 86400, "day"]
      : seconds % 3600 === 0
        ? [seconds / 3600, "hour"]
        : seconds % 60 === 0
          ? [seconds / 60, "minute"]
          : [seconds, "second"];
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
};
/** The waits offered: the usual ones, and a saved one among them where it is not one of them. */
const waitChoices = (saved: number): [string, string][] =>
  [...new Set([...HOURS.map((h) => h * 3600), saved])]
    .sort((a, b) => a - b)
    .map((s) => [String(s), waitWords(s)]);

/** A policy as the form edits it. */
function inputOf(p: CallPolicy): CallPolicyInput {
  return {
    callers: p.callers,
    allow: p.allow ?? [],
    approval: p.approval,
    trusted: p.trusted ?? [],
    approvers: p.approvers ?? [],
    self_approval: p.self_approval,
    expires_seconds: p.expires_seconds || 86400,
  };
}

/** Only the fields the chosen modes use, so a stale list never rides along. */
function bodyOf(p: CallPolicyInput): CallPolicyInput {
  return {
    callers: p.callers,
    ...(p.callers === "listed" ? { allow: p.allow ?? [] } : {}),
    approval: p.callers === "none" ? "never" : p.approval,
    ...(p.callers !== "none" && p.approval === "unlisted" ? { trusted: p.trusted ?? [] } : {}),
    ...(p.callers !== "none" && p.approval !== "never"
      ? {
          approvers: p.approvers ?? [],
          self_approval: p.self_approval ?? false,
          expires_seconds: p.expires_seconds ?? 86400,
        }
      : {}),
  };
}

/** What a policy means, in a sentence. */
export function policyWords(p: CallPolicyInput): string {
  const who =
    p.callers === "none"
      ? "No agent may call it."
      : p.callers === "listed"
        ? `Only ${(p.allow ?? []).join(", ") || "the agents listed"} may call it.`
        : "Any agent that lists it may call it.";
  if (p.callers === "none" || p.approval === "never")
    return `${who} Calls run without asking anyone.`;
  const approvers =
    (p.approvers ?? []).length === 0
      ? "a manager or an admin"
      : (p.approvers ?? []).map((a) => ROLES.find((r) => r.value === a)?.label ?? a).join(", ");
  const which =
    p.approval === "always"
      ? "Every call"
      : `A call from anyone but ${(p.trusted ?? []).join(", ") || "its trusted callers"}`;
  return `${who} ${which} waits for ${approvers} to approve it, for up to ${waitWords(p.expires_seconds ?? 86400)}.`;
}

/**
 * Who may call an agent, and when a call waits for a person. The agent being
 * called decides; callers only see the agents that would take their call. It
 * applies to calls from the moment it is saved, not with the agent's next
 * revision.
 */
export function CallPolicyEditor({
  agent,
  agents,
  canWrite,
}: {
  agent: string;
  agents: Revision[];
  canWrite: boolean;
}) {
  const [saved, setSaved] = useState<CallPolicy | null>(null);
  const [draft, setDraft] = useState<CallPolicyInput | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let live = true;
    callGovernance
      .policy(agent)
      .then((p) => {
        if (!live) return;
        setSaved(p);
        setDraft(inputOf(p));
      })
      .catch(
        (e) =>
          live &&
          setProblem(e instanceof ApiError ? e.message : "The call policy could not be read."),
      );
    return () => {
      live = false;
    };
  }, [agent]);

  if (!draft || !saved) return <Problem message={problem} />;
  const set = (patch: Partial<CallPolicyInput>) => setDraft((d) => (d ? { ...d, ...patch } : d));
  const next = bodyOf({ ...draft, approvers: [...new Set(draft.approvers ?? [])] });
  const dirty = JSON.stringify(next) !== JSON.stringify(bodyOf(inputOf(saved)));
  const others = agents
    .filter((a) => a.spec.name !== agent)
    .map((a) => ({
      value: a.spec.name,
      label: a.spec.name,
      hint: a.spec.description || undefined,
      mark: <AgentMark name={a.spec.name} size={14} />,
    }));

  const save = () => {
    setSaving(true);
    setProblem(null);
    callGovernance
      .setPolicy(agent, next)
      .then((p) => {
        setSaved(p);
        setDraft(inputOf(p));
      })
      .catch((e) =>
        setProblem(e instanceof ApiError ? e.message : "The call policy could not be saved."),
      )
      .finally(() => setSaving(false));
  };

  const select = (
    label: string,
    value: string,
    options: [string, string][],
    onPick: (v: string) => void,
  ) => (
    // One width for every choice in the group, so their edges line up down the box.
    <select
      aria-label={label}
      className={`${field} !w-60 max-w-full`}
      disabled={!canWrite}
      value={value}
      onChange={(e) => onPick(e.target.value)}
    >
      {options.map(([v, l]) => (
        <option key={v} value={v}>
          {l}
        </option>
      ))}
    </select>
  );

  return (
    <div className="flex flex-col gap-3">
      <SettingsGroup
        title="Who can hand it work"
        hint={<span data-testid="call-policy-words">{policyWords(next)}</span>}
        actions={
          canWrite ? (
            <span className="flex gap-2">
              {dirty && (
                <button type="button" className={button} onClick={() => setDraft(inputOf(saved))}>
                  Discard
                </button>
              )}
              <button type="button" className={primary} disabled={!dirty || saving} onClick={save}>
                Save Call Policy
              </button>
            </span>
          ) : undefined
        }
      >
        <SettingRow
          label="Callers"
          control={select(
            "Callers",
            draft.callers,
            [
              ["anyone", "Any agent"],
              ["listed", "Only these agents"],
              ["none", "No agent"],
            ],
            (callers) => set({ callers: callers as CallCallers }),
          )}
        />
        {draft.callers === "listed" && (
          <div className={`${boxedRow} flex-col items-stretch`}>
            <TokenField
              label={`Agents that may call ${agent}`}
              value={draft.allow ?? []}
              options={others}
              placeholder="Add an agent"
              empty="None yet, so nobody can call it."
              disabled={!canWrite}
              onChange={(allow) => set({ allow })}
            />
          </div>
        )}
        {draft.callers !== "none" && (
          <SettingRow
            label="Ask a person first"
            control={select(
              "Ask a person first",
              draft.approval,
              [
                ["never", "Never"],
                ["unlisted", "Unless the caller is trusted"],
                ["always", "Always"],
              ],
              (approval) => set({ approval: approval as CallApproval }),
            )}
          />
        )}
        {draft.callers !== "none" && draft.approval === "unlisted" && (
          <div className={`${boxedRow} flex-col items-stretch`}>
            <TokenField
              label={`Callers ${agent} trusts`}
              value={draft.trusted ?? []}
              options={others}
              placeholder="Add an agent"
              empty="None yet, so every call waits."
              disabled={!canWrite}
              onChange={(trusted) => set({ trusted })}
            />
          </div>
        )}
        {draft.callers !== "none" && draft.approval !== "never" && (
          <>
            <div className={`${boxedRow} flex-col items-stretch`}>
              <span className={settingName}>Who approves</span>
              <ApproversField
                label="Who approves a call"
                value={draft.approvers}
                disabled={!canWrite}
                emptyRoles="No role chosen: managers and admins approve."
                onChange={(approvers) => set({ approvers })}
              />
            </div>
            <SettingRow
              label="The person who started the conversation can approve"
              control={
                <input
                  type="checkbox"
                  className="humagen-switch"
                  aria-label="The person who started the conversation can approve"
                  checked={draft.self_approval ?? false}
                  disabled={!canWrite}
                  onChange={(e) => set({ self_approval: e.target.checked })}
                />
              }
            />
            <SettingRow
              label="Deny if nobody answers within"
              control={select(
                "Deny if nobody answers within",
                String(draft.expires_seconds ?? 86400),
                waitChoices(saved.expires_seconds ?? 86400),
                (v) => set({ expires_seconds: Number(v) }),
              )}
            />
          </>
        )}
      </SettingsGroup>
      <Problem message={problem} />
      <p className="text-aui-xs text-aui-muted">
        {saved.version === 0
          ? "Not set yet: any agent that lists it may call it."
          : `Saved ${saved.updated_at ? ago(saved.updated_at) : ""}${saved.updated_by ? ` by ${saved.updated_by_name || saved.updated_by}` : ""}. Applies to calls from now on.`}
      </p>
    </div>
  );
}

/** For an agent as a caller: which agents it may reach, so it is only offered those. */
export function useReach(agent: string | null, signal?: unknown): Reach[] | null {
  const [reach, setReach] = useState<Reach[] | null>(null);
  // biome-ignore lint/correctness/useExhaustiveDependencies: signal is the reason to look again
  useEffect(() => {
    if (!agent) return setReach(null);
    let live = true;
    callGovernance
      .reachable(agent)
      .then((r) => live && setReach(r.agents))
      .catch(() => live && setReach(null));
    return () => {
      live = false;
    };
  }, [agent, signal]);
  return reach;
}
