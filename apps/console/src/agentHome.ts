import { type AgentHome, call } from "./api.ts";

// Where an agent lives and answers. Only pages read on demand set either, so
// these calls stay out of api.ts, which Home loads (entry-graph.test.ts).

const put = (agent: string, input: object) =>
  call<AgentHome>("PUT", `/api/v1/agents/${encodeURIComponent(agent)}/home`, input);

/** Says who sees an agent: a project's members, Private in a Personal project, or "~" for the workspace. */
export const setAgentHome = (agent: string, project: string) => put(agent, { project });

/** Holds an agent to one session, one project or the workspace. */
export const setAgentScope = (
  agent: string,
  input: {
    project: string;
    scope: NonNullable<AgentHome["scope"]>;
    session?: string;
    approve_expansion?: boolean;
  },
) => put(agent, input);
