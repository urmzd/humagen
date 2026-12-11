import { useSyncExternalStore } from "react";
import { type AgentJob, crew, crewListeners, keepCrew } from "./agentJobs.ts";
import { opening, type Revision } from "./api.ts";
import { workspaceCoordinator } from "./branding.ts";

/*
 * The crew's jobs (RFC 0019), as pickers read them. The entry agent
 * coordinates. The approval agent, the housekeeper and the skill runner are
 * platform roles: they do jobs of the platform's own and take no work, so no
 * picker of an agent to give work to offers one, and the server refuses one
 * with 400. A store agent is a specialist; every other agent is the
 * workspace's own. App keeps the agents list's jobs and the workspace's
 * default agent (agentJobs.ts), so every picker reads one value.
 */

/** The jobs that are platform roles. */
const ROLES: ReadonlySet<AgentJob> = new Set<AgentJob>(["approval", "housekeeper", "skill_runner"]);

/** An agent's job, or undefined while the list has not said. */
export const agentJob = (name: string): AgentJob | undefined =>
  Object.hasOwn(crew.jobs, name) ? crew.jobs[name] : undefined;

/** Whether an agent is a platform role, which takes no work. */
export function isPlatformRole(name: string): boolean {
  const job = agentJob(name);
  return job !== undefined && ROLES.has(job);
}

/** The agents of `names` that may be given work: every one but a platform role, in order. */
export function workers(names: readonly string[]): string[] {
  return names.filter((name) => !isPlatformRole(name));
}

/** The entry agent: the one the list marks as the coordinator, else the branding's. */
export function entryOf(): string {
  return (
    Object.keys(crew.jobs).find((name) => crew.jobs[name] === "coordinator") ??
    workspaceCoordinator()
  );
}

/**
 * The agent a picker of `names` starts on: the workspace's default, else the
 * entry agent, else the first it offers. A platform role is never one.
 */
export function preferredWorker(names: readonly string[]): string {
  const offered = workers(names);
  for (const want of [crew.fallback, entryOf()]) if (want && offered.includes(want)) return want;
  return offered[0] ?? "";
}

/** Reads the agents list for a picker that reads its own: the names that may be given work. */
export async function readWorkers(): Promise<string[]> {
  const list = await opening<{ agents: Revision[]; jobs?: Record<string, AgentJob> }>(
    "/api/agents",
  );
  if (list.jobs) keepCrew({ jobs: list.jobs });
  return workers(list.agents.map((agent) => agent.spec.name));
}

/** Each agent's job, kept current. */
export function useAgentJobs(): Readonly<Record<string, AgentJob>> {
  return useSyncExternalStore(
    (listener) => {
      crewListeners.add(listener);
      return () => crewListeners.delete(listener);
    },
    () => crew.jobs,
    () => crew.jobs,
  );
}

/** The system events each agent acts on, by agent, kept current (RFC 0021). */
export function useActsOn(): Readonly<Record<string, readonly string[]>> {
  return useSyncExternalStore(
    (listener) => {
      crewListeners.add(listener);
      return () => crewListeners.delete(listener);
    },
    () => crew.actsOn,
    () => crew.actsOn,
  );
}
