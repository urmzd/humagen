import { defaultCopy } from "@humagen/components";
import { ChevronRightIcon } from "@humagen/renderweb";
import { Button } from "@humagen/renderweb/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@humagen/renderweb/ui/collapsible";
import { Input } from "@humagen/renderweb/ui/input";
import { Label } from "@humagen/renderweb/ui/label";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@humagen/renderweb/ui/select";
import { Switch } from "@humagen/renderweb/ui/switch";
import { Fragment, useEffect, useState } from "react";
import type {
  AutomationRule,
  HousekeepingUsage,
} from "../../../packages/client/src/generated/types.ts";
import type { AgentJob } from "./agentJobs.ts";
import { call, type Revision, type Settings } from "./api.ts";
import { agentShown } from "./branding.ts";
import { dollars } from "./format.ts";
import { href, type Route } from "./route.ts";
import { SettingRow } from "./SettingsParts.tsx";
import { AgentMark, boxedRows } from "./ui.tsx";
import { useAgentJobs } from "./workers.ts";

const words = defaultCopy.preferences.platformAgents;
const platformAgent = (agent: Revision) => agent.package?.name.startsWith("humagen/") ?? false;

/**
 * The hooks an admin assigns (RFC 0019): jobs that run on their own after
 * something happens, each described by its trigger, and what each counts of
 * the jobs GET /api/usage reports. Memory and alert triage are off until a
 * switch turns them on, which chooses the housekeeper. The memory agent also
 * summarizes history. Session naming is automatic: every session is named on
 * small models, and an agent chosen here names the runs index too.
 */
const hooks = [
  {
    key: "memory_agent",
    id: "memory",
    copy: words.memory,
    jobs: ["memory", "summaries"],
    switched: true,
  },
  { key: "triage_agent", id: "triage", copy: words.triage, jobs: ["triage"], switched: true },
  { key: "title_agent", id: "title", copy: words.naming, jobs: ["naming"], switched: false },
] as const;

/** A group's name inside Assignments: Default agents, Hooks. */
const groupTitle = "pt-5 pb-1 text-aui-xs font-medium text-aui-muted";

/** The approval agent and the skill runner each do one job of their own, never housekeeping. */
const ONE_JOB: ReadonlySet<AgentJob> = new Set<AgentJob>(["approval", "skill_runner"]);

function role(agent: Revision) {
  if (agent.package?.name === "humagen/entry") return words.coordinator;
  return words.roles[agent.spec.name as keyof typeof words.roles] ?? words.specialist;
}

function eligible({ spec }: Revision, rule?: AutomationRule) {
  return (
    (!rule?.require_instructions || !!spec.system_prompt?.trim()) &&
    (rule?.required_tools ?? []).every((tool) => spec.tools?.includes(tool))
  );
}

function Requirements({
  id,
  saved,
  agent,
  canEdit,
  onSave,
}: {
  id: string;
  saved?: AutomationRule;
  agent?: Revision;
  canEdit: boolean;
  onSave: (rule: AutomationRule) => void;
}) {
  const [instructions, setInstructions] = useState(saved?.require_instructions ?? false);
  const [tools, setTools] = useState(saved?.required_tools?.join(", ") ?? "");
  const requiredTools = [
    ...new Set(
      tools
        .split(",")
        .map((name) => name.trim())
        .filter(Boolean),
    ),
  ].sort();
  const draft = { require_instructions: instructions, required_tools: requiredTools };
  const changed =
    instructions !== (saved?.require_instructions ?? false) ||
    requiredTools.join(",") !== (saved?.required_tools ?? []).join(",");
  const problem =
    requiredTools.length > 32
      ? words.tooManyTools
      : agent && !eligible(agent, draft)
        ? words.chooseEligible
        : undefined;
  return (
    <Collapsible className="group/requirements w-full border-t border-aui-border">
      <CollapsibleTrigger asChild>
        <Button
          variant="ghost"
          size="sm"
          className="w-full min-w-0 justify-between rounded-t-none px-3 font-normal text-aui-muted group-data-[state=open]/requirements:rounded-b-none hover:text-aui-fg focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg focus-visible:ring-0"
        >
          {words.requirements}
          <ChevronRightIcon className="size-4 opacity-60 transition-transform group-data-[state=open]/requirements:rotate-90" />
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent>
        <div className="flex flex-col gap-3 border-t border-aui-border p-3">
          <div className="flex items-center justify-between gap-3">
            <Label htmlFor={`${id}-instructions`}>{words.requireInstructions}</Label>
            <Switch
              id={`${id}-instructions`}
              checked={instructions}
              onCheckedChange={setInstructions}
              disabled={!canEdit}
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor={`${id}-tools`}>{words.requiredTools}</Label>
            <Input
              id={`${id}-tools`}
              value={tools}
              onChange={(event) => setTools(event.target.value)}
              aria-describedby={`${id}-tools-hint`}
              disabled={!canEdit}
              className="focus-visible:border-aui-fg focus-visible:ring-0"
            />
            <p id={`${id}-tools-hint`} className="text-aui-xs text-aui-muted">
              {words.toolsHint}
            </p>
          </div>
          {problem && <p className="text-aui-xs text-aui-muted">{problem}</p>}
          {canEdit && (
            <Button
              className="self-start focus-visible:border-aui-fg focus-visible:ring-0"
              variant="secondary"
              size="sm"
              disabled={!changed || !!problem}
              onClick={() => onSave(draft)}
            >
              {words.saveRequirements}
            </Button>
          )}
        </div>
      </CollapsibleContent>
    </Collapsible>
  );
}

/** What the housekeeping jobs started and spent, for a reader who may see usage. */
function useHousekeepingUsage(allowed: boolean): HousekeepingUsage | undefined {
  const [usage, setUsage] = useState<HousekeepingUsage>();
  useEffect(() => {
    if (!allowed) return;
    let live = true;
    call<{ housekeeping?: HousekeepingUsage }>("GET", "/api/usage")
      .then((r) => live && setUsage(r.housekeeping))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [allowed]);
  return usage;
}

export function WorkspaceAgentSettings({
  agents,
  value,
  canEdit,
  canReadUsage = false,
  onSave,
  onNavigate,
}: {
  agents: Revision[];
  value: Settings;
  canEdit: boolean;
  /** billing:read: each job says what it started and spent over 7 days. */
  canReadUsage?: boolean;
  onSave: (patch: Partial<Settings>) => void;
  onNavigate?: (route: Route) => void;
}) {
  const jobs = useAgentJobs();
  const usage = useHousekeepingUsage(canReadUsage);
  /** A job's last 7 days, in words, once usage is read. */
  const week = (of: readonly string[]) => {
    // The coordinator's turns are the workspace's own work, not a job's.
    if (!usage || of.length === 0) return undefined;
    const counted = usage.jobs.filter((j) => of.includes(j.job));
    return words.week(
      counted.reduce((n, j) => n + j.runs, 0),
      dollars(counted.reduce((n, j) => n + j.spend_micros, 0)),
    );
  };
  const described = (hint: string | undefined, of: readonly string[]) =>
    [hint, week(of)].filter(Boolean).join(" ") || undefined;
  // The approval agent and the skill runner are never offered for housekeeping.
  const offered = agents.filter((agent) => {
    const job = jobs[agent.spec.name];
    return !job || !ONE_JOB.has(job);
  });
  const platform = agents.filter(platformAgent);
  const groups = [
    { label: words.title, agents: offered.filter(platformAgent) },
    { label: words.workspace, agents: offered.filter((agent) => !platformAgent(agent)) },
  ];
  // The default agents, each with what it answers: the coordinator, then the
  // approval agent. A platform agent with no trigger of its own, such as the
  // housekeeper the hooks start on, is not a row: each hook names its agent.
  const defaults: { role: string; hint: string; jobs: readonly string[] }[] = [
    { role: words.coordinator, hint: words.coordinatorHint, jobs: [] },
    { role: words.roles.approver, hint: words.approvalHint, jobs: ["approval"] },
  ];
  const platformRow = (agent: Revision, hint: string, counted: readonly string[]) => {
    const { spec } = agent;
    const id = `workspace-platform-${spec.name}`;
    const name = agentShown(spec.name);
    const route: Route = { page: "agent", name: spec.name, tab: "model" };
    return (
      <SettingRow
        key={spec.name}
        label={role(agent)}
        hint={described(hint, counted)}
        field
        control={
          <Button
            asChild
            variant="outline"
            className="h-auto min-h-9 w-full min-w-0 justify-start gap-2 px-3 py-2 text-left font-normal focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg focus-visible:ring-0"
          >
            <a
              id={id}
              href={href(route)}
              aria-label={words.modelSettings(name)}
              onClick={(event) => {
                if (
                  !onNavigate ||
                  event.button !== 0 ||
                  event.metaKey ||
                  event.ctrlKey ||
                  event.shiftKey ||
                  event.altKey
                )
                  return;
                event.preventDefault();
                onNavigate(route);
              }}
            >
              <AgentMark name={spec.name} size={16} />
              <span className="min-w-0 flex-1">
                <span className="block truncate">{name}</span>
                <span className="block truncate text-aui-xs text-aui-muted" title={spec.model}>
                  {spec.model || words.unconfigured}
                </span>
              </span>
              <ChevronRightIcon className="size-4 opacity-60" />
            </a>
          </Button>
        }
      />
    );
  };
  return (
    <section aria-labelledby="agent-assignments" className="min-w-0">
      {/* Focused when Settings opens here (`/settings/workspace/assignments`). */}
      <h2 id="agent-assignments" tabIndex={-1} className="font-medium text-aui-base outline-none">
        {words.assignments}
      </h2>
      <h3 className={groupTitle}>{words.defaults}</h3>
      <div className={boxedRows}>
        {defaults.flatMap(({ role: name, hint, jobs: counted }) =>
          platform
            .filter((agent) => role(agent) === name)
            .map((agent) => platformRow(agent, hint, counted)),
        )}
      </div>
      <h3 className={groupTitle}>{words.hooks}</h3>
      <div className={boxedRows}>
        {hooks.map(({ key, id, copy, jobs: counted, switched }) => {
          const control = `workspace-${id}-agent`;
          const configured = value[key];
          const rule = value.automation_rules?.[id];
          const current = agents.find(({ spec }) => spec.name === configured);
          const choices = groups.map((group) => ({
            ...group,
            agents: group.agents.filter((agent) => eligible(agent, rule) || agent === current),
          }));
          const picker = (
            <div className="min-w-0 rounded-md border border-input bg-aui-surface">
              <Select
                value={configured || "none:"}
                disabled={!canEdit}
                onValueChange={(name) => onSave({ [key]: name === "none:" ? "" : name })}
              >
                <SelectTrigger
                  id={control}
                  aria-describedby={switched ? undefined : `${control}-hint`}
                  className="w-full min-w-0 rounded-b-none border-0 px-3 shadow-none focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-aui-fg focus-visible:ring-0 dark:bg-transparent"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent align="start">
                  {/* A switch turns a job off; Session naming is Automatic without an agent. */}
                  {!switched && <SelectItem value="none:">{copy.none}</SelectItem>}
                  {configured && !agents.some(({ spec }) => spec.name === configured) && (
                    <SelectItem value={configured}>{configured}</SelectItem>
                  )}
                  {choices
                    .filter((group) => group.agents.length > 0)
                    .map((group) => (
                      <SelectGroup key={group.label}>
                        <SelectLabel>{group.label}</SelectLabel>
                        {group.agents.map((agent) => (
                          <SelectItem
                            key={agent.spec.name}
                            value={agent.spec.name}
                            disabled={!eligible(agent, rule)}
                          >
                            <AgentMark name={agent.spec.name} size={16} />
                            {agentShown(agent.spec.name)}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    ))}
                </SelectContent>
              </Select>
              {current && !eligible(current, rule) && (
                <p className="px-3 pb-2 text-aui-xs text-aui-muted">{words.assignmentPaused}</p>
              )}
              <Requirements
                key={JSON.stringify(rule)}
                id={control}
                saved={rule}
                agent={current}
                canEdit={canEdit}
                onSave={(next) =>
                  onSave({ automation_rules: { ...value.automation_rules, [id]: next } })
                }
              />
            </div>
          );
          if (!switched)
            return (
              <SettingRow
                key={key}
                id={control}
                label={copy.label}
                hint={described(copy.hint, counted)}
                field
                control={picker}
              />
            );
          // Turning the job on chooses the housekeeper, else the first agent that may do it.
          const eligibleNow = choices
            .flatMap((group) => group.agents)
            .filter((a) => eligible(a, rule));
          const preset =
            eligibleNow.find((agent) => jobs[agent.spec.name] === "housekeeper") ?? eligibleNow[0];
          const on = !!configured;
          const toggle = `workspace-${id}-on`;
          return (
            <Fragment key={key}>
              <SettingRow
                id={toggle}
                label={copy.label}
                hint={described(copy.hint, counted)}
                control={
                  <Switch
                    id={toggle}
                    aria-describedby={`${toggle}-hint`}
                    checked={on}
                    disabled={!canEdit || (!on && !preset)}
                    onCheckedChange={(next) =>
                      onSave({ [key]: next ? (preset?.spec.name ?? "") : "" })
                    }
                  />
                }
              />
              {on && (
                <SettingRow
                  id={control}
                  label={words.agentFor(copy.label)}
                  field
                  control={picker}
                />
              )}
              {/* What the memory agent proposes, kept with the memory hook. */}
              {on && id === "memory" && (
                <SettingRow
                  id="workspace-memory-approve"
                  label={words.memoryReview.label}
                  hint={words.memoryReview.hint}
                  control={
                    <Switch
                      id="workspace-memory-approve"
                      aria-describedby="workspace-memory-approve-hint"
                      checked={value.memory_auto_approve}
                      disabled={!canEdit}
                      onCheckedChange={(next) => onSave({ memory_auto_approve: next })}
                    />
                  }
                />
              )}
            </Fragment>
          );
        })}
      </div>
    </section>
  );
}
