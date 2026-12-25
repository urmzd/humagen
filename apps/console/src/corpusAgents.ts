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

/** Whether an agent can search the knowledge bases it is given. */
export const canSearch = (agent: Revision) => !!agent.spec.tools?.includes(SEARCH);

/** Changing one the platform keeps up to date ends its automatic updates (internal/platform/builtin.go). */
export const updatesEnd = (agent: Revision) => !!agent.package && !agent.customized;

/**
 * Gives a knowledge base to `picked` and to no other agent. Each of `give` that
 * cannot search is given the tool first, so a refusal leaves no agent with a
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
  const tools = corpus.members.some((m) => m.kind === "catalog") ? [SEARCH, QUERY] : [SEARCH];
  const lacking = agents.filter((a) => give.includes(a.spec.name) && !canSearch(a));
  if (canEdit)
    try {
      for (const { spec, rev } of lacking)
        await api.reviseAgent(
          { ...spec, tools: [...new Set([...(spec.tools ?? []), ...tools])] },
          rev,
        );
    } finally {
      if (lacking.length) changed?.();
    }
  return api.updateCorpus(corpus.name, { agents: picked, version: corpus.version });
}
