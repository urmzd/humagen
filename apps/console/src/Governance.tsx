import { defaultCopy } from "@humagen/components";
import { useCallback, useEffect, useState } from "react";
import {
  ApiError,
  api,
  type CallApproval,
  type CallCallers,
  type CallPolicy,
  type CallPolicyInput,
  callGovernance,
  type Judgement,
  type QueuedApproval,
  type Reach,
  type Revision,
} from "./api.ts";
import { ApproversField, ROLES } from "./approvers.tsx";
import { settingName } from "./SettingsFormRow.tsx";
import { SettingRow, SettingsGroup } from "./SettingsParts.tsx";
import { TokenField } from "./TokenField.tsx";
import { AgentMark, ago, boxedRow, button, field, Problem, primary, rows, Section } from "./ui.tsx";

const HOURS = [1, 4, 24, 72, 168];
const waitWords = (seconds: number) =>
  seconds % 86400 === 0
    ? `${seconds / 86400} ${seconds === 86400 ? "day" : "days"}`
    : `${seconds / 3600} hours`;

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
                HOURS.map((h) => [String(h * 3600), waitWords(h * 3600)]),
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

/**
 * The calls waiting on a person: ones this agent wants to make, and ones that
 * would call it. Each is answered here, in its task, or in the inbox; an answer
 * in one place settles it everywhere. Only what the reader may answer is listed.
 */
/**
 * What the approval agent said about a call: its decision and reason, each
 * field the workspace's schema adds as a label and value, and what it rests on.
 */
function JudgementNote({ judgement: j }: { judgement: Judgement }) {
  const words = defaultCopy.judgement;
  const label = "font-medium text-aui-fg";
  return (
    <div className="flex flex-col gap-1 text-aui-xs text-aui-muted">
      <p>
        <span className={label}>{words.by}:</span> {words.decision[j.decision]}: "{j.reason}"
      </p>
      {j.fields?.length ? (
        <p className="flex flex-wrap gap-x-3 gap-y-1">
          {j.fields.map((f) => (
            <span key={f.name} className="min-w-0 break-words">
              <span className={label}>{f.label}:</span> {f.value}
            </span>
          ))}
        </p>
      ) : null}
      {j.references?.length ? <p className="break-words">{words.basedOn(j.references)}</p> : null}
    </div>
  );
}

/**
 * An agent's approvals waiting on a person. viewer is the signed-in person's
 * subject: a run whose answers may reach someone's own credentials takes a
 * note only from them (`steered_for`, by subject), so nobody else is offered
 * one, and the queue says so by what they are called (`steered_for_name`).
 */
export function ApprovalQueue({
  agent,
  viewer,
  onOpenTask,
  onCount,
}: {
  agent: string;
  viewer?: string;
  onOpenTask?: (thread: string) => void;
  onCount?: (n: number) => void;
}) {
  const [state, setState] = useState<"open" | "resolved">("open");
  const [items, setItems] = useState<QueuedApproval[] | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [notes, setNotes] = useState<Record<string, string>>({});

  const load = useCallback(() => {
    callGovernance
      .approvalQueue(agent, state)
      .then((r) => {
        setItems(r.messages);
        if (state === "open") onCount?.(r.messages.length);
      })
      .catch((e) => setProblem(e instanceof ApiError ? e.message : "The queue could not be read."));
  }, [agent, state, onCount]);
  useEffect(load, [load]);

  // Anyone may add a note, unless the run takes words only from its person.
  const mayNote = (q: { steered_for?: string }) => !q.steered_for || q.steered_for === viewer;

  const decide = (m: QueuedApproval, action: "approve" | "deny") => {
    const q = m.parts.find((p) => p.question)?.question;
    if (!q) return;
    setBusy(m.id);
    setProblem(null);
    const note = mayNote(q) ? notes[m.id]?.trim() || undefined : undefined;
    api
      .answer({ run: q.run, question: q.id, body: { action, note } })
      .then(load)
      .catch((e) => setProblem(e instanceof ApiError ? e.message : "The answer was not taken."))
      .finally(() => setBusy(null));
  };

  return (
    <Section
      title="Approval queue"
      hint="Calls waiting for a person, ones this agent would make and ones that would call it. Answering here, in the conversation, or in the inbox settles it everywhere."
      actions={
        <span className="flex gap-1.5">
          {(["open", "resolved"] as const).map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={state === s}
              className={`${button} h-7 px-2.5 text-aui-xs aria-pressed:border-aui-accent`}
              onClick={() => setState(s)}
            >
              {s === "open" ? "Waiting" : "Answered"}
            </button>
          ))}
        </span>
      }
    >
      <Problem message={problem} />
      {items === null ? null : items.length === 0 ? (
        <p className="text-aui-sm text-aui-muted">
          {state === "open" ? "Nothing is waiting on you here." : "Nothing answered yet."}
        </p>
      ) : (
        <ul className={rows} aria-label={`Approvals for ${agent}`}>
          {items.map((m) => {
            const q = m.parts.find((p) => p.question)?.question;
            const caller = m.source.agent;
            const callee = m.source.target;
            return (
              <li key={m.id} className="flex flex-col gap-2 py-3">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-aui-sm text-aui-fg">
                  {caller && <AgentMark name={caller} size={12} />}
                  <span className="font-medium">{caller ?? "An agent"}</span>
                  {callee && (
                    <>
                      <span className="text-aui-muted">would call</span>
                      <AgentMark name={callee} size={12} />
                      <span className="font-medium">{callee}</span>
                    </>
                  )}
                  {m.source.project && (
                    <span className="text-aui-xs text-aui-muted">in {m.source.project}</span>
                  )}
                </div>
                <p className="whitespace-pre-wrap text-aui-sm text-aui-muted">
                  {q?.prompt ?? m.subject}
                </p>
                {q?.judgement && <JudgementNote judgement={q.judgement} />}
                <div className="flex flex-wrap items-center gap-2">
                  {m.source.thread && onOpenTask && (
                    <button
                      type="button"
                      className={button}
                      onClick={() => onOpenTask(m.source.thread as string)}
                    >
                      Open Conversation
                    </button>
                  )}
                  {state === "open" && q && (
                    <>
                      {mayNote(q) && (
                        <input
                          aria-label="Note with the answer"
                          className={`${field} h-8 max-w-xs flex-1`}
                          placeholder="Note (optional)"
                          value={notes[m.id] ?? ""}
                          onChange={(e) => setNotes((n) => ({ ...n, [m.id]: e.target.value }))}
                        />
                      )}
                      <button
                        type="button"
                        className={button}
                        disabled={busy === m.id}
                        onClick={() => decide(m, "deny")}
                      >
                        Deny
                      </button>
                      <button
                        type="button"
                        className={primary}
                        disabled={busy === m.id}
                        onClick={() => decide(m, "approve")}
                      >
                        Approve
                      </button>
                    </>
                  )}
                  {q?.expires_at && state === "open" && (
                    <span className="text-aui-xs text-aui-muted">
                      Denied {ago(q.expires_at)} if nobody answers
                    </span>
                  )}
                  {state === "resolved" && (
                    <span className="text-aui-xs text-aui-muted">{m.state}</span>
                  )}
                </div>
                {q?.tool?.acts_for_person && (
                  <p className="text-aui-xs text-aui-muted">{defaultCopy.actsForPerson}</p>
                )}
                {state === "open" && q && !mayNote(q) && (
                  <p className="text-aui-xs text-aui-muted">
                    Only {q.steered_for_name || "the person it acts for"} may add a note: this run
                    uses their own credentials. Approve or deny it as asked.
                  </p>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}
