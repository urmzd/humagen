import type {
  StoreAgent,
  StoreInstall,
  StorePackage,
  StoreRemoval,
} from "../../../packages/client/src/generated/types.ts";
import { call } from "./api.ts";

export type { StoreAgent, StorePackage };

/** What a built-in agent is for in a workspace, in the order they are listed. */
export const PARTS = ["coordinator", "recommended", "optional"] as const;
export type Part = (typeof PARTS)[number];

/** The package every built-in agent comes in, or undefined on a server that has none. */
export const builtinIn = (packages: StorePackage[] | null | undefined): StorePackage | undefined =>
  packages?.find((p) => p.name === "built-in");

/** The agents one of the parts has. */
export const partOf = (pkg: StorePackage, part: Part): StoreAgent[] =>
  pkg.agents.filter((a) => a.part === part);

/** Whether Add can add it now: the workspace does not have it, its name is free and a model can run it. */
export const canAdd = (agent: StoreAgent): boolean =>
  !agent.installed && !agent.taken && !agent.model_issue;

/**
 * The agents it calls that the workspace does not have: adding it adds them.
 * The coordinator brings none, since it calls whichever the workspace has.
 */
export const bringsWith = (pkg: StorePackage, agent: StoreAgent): StoreAgent[] =>
  agent.part === "coordinator"
    ? []
    : (agent.access.spawn ?? []).flatMap((name) =>
        pkg.agents.filter((a) => a.name === name && canAdd(a)),
      );

/** The query that names agents one by one. */
function chosen(agents: string[] = [], force = false): string {
  const q = new URLSearchParams(agents.map((a) => ["agent", a]));
  if (force) q.set("force", "true");
  return q.size ? `?${q}` : "";
}
const at = (name: string) => `/api/v1/store/packages/${encodeURIComponent(name)}`;

/** The built-in agents' package, and which of them the workspace has. */
export const readBuiltins = () =>
  call<{ packages: StorePackage[] }>("GET", "/api/v1/store/packages").then((r) => r.packages);

/** Adds the agents named, or every one the workspace does not have. One it has is left as it is. */
export const addBuiltins = (name: string, agents?: string[]) =>
  call<StoreInstall>("POST", `${at(name)}/install${chosen(agents)}`);

/** Retires the agents named; `force` retires those changed in the workspace too. */
export const removeBuiltins = (name: string, agents: string[], force = false) =>
  call<StoreRemoval>("DELETE", `${at(name)}${chosen(agents, force)}`);
