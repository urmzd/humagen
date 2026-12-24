import type { StoreAgent, StorePackage } from "./api.ts";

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

/**
 * The names three built-in agents had while the brand was in them. A
 * workspace from then has them under these until its data is moved
 * (`humagenctl migrate builtin-names`).
 */
const FORMER: Record<string, string> = {
  writer: "humagen-writer",
  analyst: "humagen-analyst",
  coder: "humagen-coder",
};

/** The name the workspace has a built-in agent under, or undefined when it has not got it. */
export function builtinAgent(name: string, has: (name: string) => boolean): string | undefined {
  return [name, FORMER[name]].find((n) => n !== undefined && has(n));
}
