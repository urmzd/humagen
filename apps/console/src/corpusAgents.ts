import { crew } from "./agentJobs.ts";
import { api, type Corpus, type Revision } from "./api.ts";
import { entryOf } from "./workers.ts";

/**
 * Giving a knowledge base to agents takes two things: the grant, which its
 * owner makes, and the tool that searches it, which the agent's own setup
 * names (internal/platform/corpus_search.go). Granting alone leaves an agent
 * that cannot search, so both are done together wherever agents are picked.
 */
const SEARCH = "corpus_search";
/** Reads a warehouse's rows, for one that holds a warehouse. */
const QUERY = "corpus_query";

/**
 * The agents that may answer from a knowledge base, the one that answers first.
 * The platform's approver and housekeeper read for no one. A server marks them
 * `specialist`, as it does its other agents, so they are known by name (workers.ts).
 */
export function searchers(agents: Revision[]): Revision[] {
  const readsForNoOne = (name: string) =>
    ["approver", "housekeeper"].includes(name) && crew.builtin.includes(name);
  const first = entryOf();
  return agents
    .filter((a) => !readsForNoOne(a.spec.name))
    .sort((a, b) => Number(b.spec.name === first) - Number(a.spec.name === first));
}

/** The tools an agent needs for a knowledge base and does not have. */
function lacks(agent: Revision, corpus: Corpus): string[] {
  const needs = corpus.members.some((m) => m.kind === "catalog") ? [SEARCH, QUERY] : [SEARCH];
  return needs.filter((tool) => !agent.spec.tools?.includes(tool));
}

/** What picking an agent can do, in the order the lists show them. */
export const PICKING = ["ready", "given", "builtIn", "needsAdmin"] as const;

/**
 * What picking an agent for a knowledge base does: nothing more, as it can search
 * already (`ready`); gives it the tool (`given`), which for one the platform keeps up
 * to date ends its automatic updates (`builtIn`, internal/platform/builtin.go); or
 * leaves it unable to search, as this person may not change agents (`needsAdmin`).
 */
export function pickingDoes(
  agent: Revision,
  corpus: Corpus,
  canEdit: boolean,
): (typeof PICKING)[number] {
  const missing = lacks(agent, corpus);
  if (missing.length === 0) return "ready";
  if (!canEdit) return missing.includes(SEARCH) ? "needsAdmin" : "ready";
  return agent.package && !agent.customized ? "builtIn" : "given";
}

/**
 * Gives a knowledge base to `picked` and to no other agent. Each of `give` that
 * lacks a tool it needs is given it first, so a refusal leaves no agent with a
 * knowledge base it cannot use. `changed` says an agent was changed.
 */
export async function grantTo(
  corpus: Corpus,
  picked: string[],
  {
    agents,
    give = picked,
    canEdit,
    changed,
  }: { agents: Revision[]; give?: string[]; canEdit: boolean; changed?: () => void },
): Promise<Corpus> {
  const lacking = agents.filter((a) => give.includes(a.spec.name) && lacks(a, corpus).length > 0);
  if (canEdit)
    try {
      for (const agent of lacking)
        await api.reviseAgent(
          { ...agent.spec, tools: [...(agent.spec.tools ?? []), ...lacks(agent, corpus)] },
          agent.rev,
        );
    } finally {
      if (lacking.length) changed?.();
    }
  return api.updateCorpus(corpus.name, { agents: picked, version: corpus.version });
}
