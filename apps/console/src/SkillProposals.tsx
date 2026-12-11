import { defaultCopy } from "@humagen/components";
import { Markdown } from "@humagen/primitives";
import { WebSurface } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import { Textarea } from "@humagen/renderweb/ui/textarea";
import { Drawer, DrawerFooter } from "@humagen/web";
import { type ReactNode, useEffect, useState } from "react";
import type {
  LibrarySkillUses,
  SkillEvidence,
  SkillFinding,
  SkillProposal,
  SkillProposalCheck,
} from "../../../packages/client/src/generated/types.ts";
import { Pill } from "./cards.tsx";
import { ago } from "./format.ts";
import { skillProposalApi as api } from "./skillProposalApi.ts";
import { Problem, SkeletonRows } from "./ui.tsx";

/*
 * Share a skill (RFC 0020): a skill's uses, Propose to Workspace for an
 * owner of its project, and Review Proposal for the people who may write
 * the workspace's skills. The server checks and decides; these sheets show
 * what it answered and send what the person chose.
 */

const copy = defaultCopy.skillsLibrary;

/** A finding's word as the server compares it: case-folded, one space. */
export function fold(word: string): string {
  return word.trim().split(/\s+/).join(" ").toLowerCase();
}

/** The distinct project terms a proposal's findings name, folded, in the order found. */
export function termWords(findings: SkillFinding[]): string[] {
  const out: string[] = [];
  for (const f of findings)
    if (f.kind === "term" && f.word && !out.includes(fold(f.word))) out.push(fold(f.word));
  return out;
}

/** A skill's uses in the last 13 weeks, in one quiet line. */
export function UsageLine({ usage }: { usage: LibrarySkillUses }) {
  return <p className="text-sm text-muted-foreground">{copy.used(usage)}</p>;
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-2" aria-label={title}>
      <h3 className="text-sm font-medium">{title}</h3>
      {children}
    </section>
  );
}

/** What a reviewer weighs a proposal by: its test, its uses, its ratings and its sessions. */
export function Evidence({ evidence }: { evidence: SkillEvidence }) {
  return (
    <Section title={copy.evidence}>
      <ul className="space-y-1 text-sm">
        <li>{evidence.tested ? copy.tested : copy.untested}</li>
        <li>{copy.used(evidence.uses)}</li>
        {evidence.uses.named.length > 0 && (
          <li className="text-muted-foreground">
            {copy.inProjects(evidence.uses.named.map((p) => p.title).join(", "))}
          </li>
        )}
        <li>{copy.ratings(evidence.up, evidence.down)}</li>
      </ul>
      {(evidence.sessions.length > 0 || evidence.hidden_sessions > 0) && (
        <div className="space-y-1 text-sm">
          <h4 className="text-muted-foreground">{copy.sessions}</h4>
          <ul className="flex flex-wrap gap-x-3 gap-y-1">
            {evidence.sessions.map((s, i) =>
              s.thread ? (
                <li key={s.run}>
                  <a
                    className="underline underline-offset-4"
                    href={`/conversations/${encodeURIComponent(s.thread)}`}
                  >
                    {copy.openSession(i + 1)}
                  </a>
                </li>
              ) : null,
            )}
          </ul>
          {evidence.hidden_sessions > 0 && (
            <p className="text-muted-foreground">{copy.hiddenSessions(evidence.hidden_sessions)}</p>
          )}
        </div>
      )}
    </Section>
  );
}

/**
 * The content check's findings. A personal one blocks; a term waits for a
 * reviewer. With allowed and onAllow, each distinct term word has an Allow
 * checkbox, as the reviewer sees them.
 */
export function Findings({
  findings,
  allowed,
  onAllow,
}: {
  findings: SkillFinding[];
  allowed?: string[];
  onAllow?: (word: string, on: boolean) => void;
}) {
  const words = termWords(findings);
  return (
    <Section title={copy.findings}>
      {findings.length === 0 ? (
        <p className="text-sm text-muted-foreground">{copy.checkClean}</p>
      ) : (
        <ul className="space-y-3 text-sm">
          {findings.map((f) => (
            <li
              key={`${f.kind}:${f.label}:${f.word ?? ""}:${f.file}:${f.line}`}
              className="space-y-1"
            >
              <p className="flex flex-wrap items-center gap-2">
                <Pill tone={f.kind === "personal" ? "bad" : "warn"}>
                  {f.kind === "personal" ? copy.personalFinding(f.label) : f.word}
                </Pill>
                {f.kind === "term" && (
                  <span>{copy.termFinding(f.word ?? "", f.label, copy.termLabels)}</span>
                )}
              </p>
              <p className="text-muted-foreground">{copy.where(f.file, f.line)}</p>
              {f.kind === "personal" && (
                <p className="text-muted-foreground">{copy.personalBlocks}</p>
              )}
              {f.kind === "term" && !onAllow && (
                <p className="text-muted-foreground">{copy.termWaits}</p>
              )}
            </li>
          ))}
        </ul>
      )}
      {onAllow && words.length > 0 && (
        <fieldset className="space-y-2 text-sm">
          {words.map((word) => (
            <label key={word} className="flex items-center gap-2">
              <input
                type="checkbox"
                checked={allowed?.includes(word) ?? false}
                onChange={(event) => onAllow(word, event.target.checked)}
              />
              {copy.allow(word)}
            </label>
          ))}
        </fieldset>
      )}
    </Section>
  );
}

/** Propose to Workspace: the evidence and the check's findings, then Send, off while a finding blocks. */
export function ProposeSheet({
  open,
  skill,
  version,
  onClose,
}: {
  open: boolean;
  skill: string;
  version: number;
  onClose: () => void;
}) {
  const [check, setCheck] = useState<SkillProposalCheck | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  useEffect(() => {
    let live = true;
    setCheck(null);
    setProblem(null);
    setSent(false);
    if (open)
      api
        .check(skill, version)
        .then((value) => {
          if (live) setCheck(value);
        })
        .catch((error) => {
          if (live) setProblem(error instanceof Error ? error.message : copy.proposeFailed);
        });
    return () => {
      live = false;
    };
  }, [open, skill, version]);
  const send = async () => {
    setBusy(true);
    setProblem(null);
    try {
      await api.propose(skill, version);
      setSent(true);
    } catch (error) {
      setProblem(error instanceof Error ? error.message : copy.proposeFailed);
    } finally {
      setBusy(false);
    }
  };
  return (
    <Drawer open={open} title={copy.propose} onClose={onClose}>
      <div className="flex flex-col gap-6">
        {open && (
          <div className="space-y-6">
            <Problem message={problem} />
            {!check && !problem ? (
              <SkeletonRows count={3} />
            ) : check ? (
              <>
                <Evidence evidence={check.evidence} />
                <Findings findings={check.findings} />
              </>
            ) : null}
          </div>
        )}
        <DrawerFooter>
          <div className="flex flex-wrap items-center gap-3">
            <Button
              disabled={!check || check.blocked || !!check.open || busy || sent}
              onClick={() => void send()}
            >
              {copy.send}
            </Button>
            {sent && <output className="text-sm">{copy.sent}</output>}
            {!sent && check?.open && (
              <output className="text-sm text-muted-foreground">{copy.waiting}</output>
            )}
          </div>
        </DrawerFooter>
      </div>
    </Drawer>
  );
}

/**
 * Review Proposal: the proposal beside the skill, its evidence and findings,
 * one Allow for each word that names its project, its text, then Approve,
 * off until each word is allowed, and Decline, which needs a reason.
 */
export function ReviewSheet({
  id,
  onClose,
  onApproved,
  onDeclined,
}: {
  id: string;
  onClose: () => void;
  onApproved: (proposal: SkillProposal) => void;
  onDeclined?: () => void;
}) {
  const [proposal, setProposal] = useState<SkillProposal | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [allowed, setAllowed] = useState<string[]>([]);
  const [reason, setReason] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let live = true;
    setProposal(null);
    setProblem(null);
    setAllowed([]);
    setReason("");
    if (id)
      api
        .get(id)
        .then((value) => {
          if (live) setProposal(value);
        })
        .catch((error) => {
          if (live) setProblem(error instanceof Error ? error.message : copy.proposalFailed);
        });
    return () => {
      live = false;
    };
  }, [id]);
  const words = proposal ? termWords(proposal.findings) : [];
  const open = proposal?.state === "open" && proposal.may_review;
  const decide = async (approve: boolean) => {
    if (!proposal) return;
    setBusy(true);
    setProblem(null);
    try {
      if (approve) onApproved(await api.approve(proposal.id, allowed));
      else {
        await api.decline(proposal.id, reason.trim());
        (onDeclined ?? onClose)();
      }
    } catch (error) {
      setProblem(error instanceof Error ? error.message : copy.proposalFailed);
    } finally {
      setBusy(false);
    }
  };
  const reasonOK = reason.trim().length > 0 && reason.trim().length <= 300;
  return (
    <Drawer
      open={!!id}
      wide
      title={
        proposal ? copy.proposalTitle(proposal.project_title, proposal.source.name) : copy.proposals
      }
      onClose={onClose}
    >
      <div className="flex flex-col gap-6">
        {id && (
          <div className="space-y-6">
            <Problem message={problem} />
            {!proposal && !problem && <SkeletonRows count={4} />}
            {proposal && (
              <>
                <p className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
                  {copy.proposedBy(proposal.by_name, ago(proposal.at))}
                  {proposal.state !== "open" && (
                    <Pill tone={proposal.state === "approved" ? "ok" : "neutral"}>
                      {copy.proposalStates[proposal.state] ?? proposal.state}
                    </Pill>
                  )}
                </p>
                {proposal.reason && <p className="text-sm">{proposal.reason}</p>}
                <Evidence evidence={proposal.evidence} />
                <Findings
                  findings={proposal.findings}
                  allowed={allowed}
                  onAllow={
                    open
                      ? (word, on) =>
                          setAllowed((current) =>
                            on ? [...current, word] : current.filter((w) => w !== word),
                          )
                      : undefined
                  }
                />
                {proposal.skill && (
                  <Section title={proposal.skill.name}>
                    <p className="text-sm">{proposal.skill.description}</p>
                    <WebSurface>
                      <Markdown text={proposal.skill.instructions ?? ""} />
                    </WebSurface>
                  </Section>
                )}
                {open && (
                  <label className="flex flex-col gap-2 text-sm">
                    {copy.declineReason}
                    <Textarea
                      maxLength={300}
                      value={reason}
                      onChange={(event) => setReason(event.target.value)}
                    />
                  </label>
                )}
              </>
            )}
          </div>
        )}
        {open && (
          <DrawerFooter>
            <div className="flex flex-wrap items-center gap-3">
              <Button
                disabled={busy || words.some((word) => !allowed.includes(word))}
                onClick={() => void decide(true)}
              >
                {copy.approve}
              </Button>
              <Button
                variant="outline"
                disabled={busy || !reasonOK}
                onClick={() => void decide(false)}
              >
                {copy.decline}
              </Button>
            </div>
          </DrawerFooter>
        )}
      </div>
    </Drawer>
  );
}

/** The open proposals, for a reviewer on the workspace's Skills: each opens its review sheet. */
export function ProposalRows({
  proposals,
  onOpen,
}: {
  proposals: SkillProposal[];
  onOpen: (id: string) => void;
}) {
  if (proposals.length === 0) return null;
  return (
    <section className="space-y-2" aria-label={copy.proposals}>
      <h2 className="text-sm font-medium">{copy.proposals}</h2>
      <ul className="humagen-glass divide-y divide-border overflow-hidden rounded-aui-lg">
        {proposals.map((p) => (
          <li key={p.id}>
            <button
              type="button"
              onClick={() => onOpen(p.id)}
              className="flex w-full flex-wrap items-center justify-between gap-2 px-4 py-3 text-left text-sm hover:bg-accent focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
            >
              <span className="font-medium">
                {copy.proposalTitle(p.project_title, p.source.name)}
              </span>
              <span className="text-muted-foreground">{copy.proposedBy(p.by_name, ago(p.at))}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}
