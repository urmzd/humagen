import type { StoreAgent, StorePackage } from "./builtin.ts";

/** The built-in agents for tests and the gallery, as the server ships them (internal/platform/builtin.go). */
const chain = {
  provider: "anthropic",
  model: "claude-sonnet-5-5",
  fallbacks: [
    { provider: "openai", model: "gpt-6.2-sol" },
    { provider: "google", model: "gemini-4-hydrogen" },
  ],
};

function agent(name: string, description: string, over: Partial<StoreAgent> = {}): StoreAgent {
  const effect = (tool: string) =>
    ["shell", "github_open_draft_pull_request", "github_push_pr_branch"].includes(tool)
      ? "destructive"
      : /read|list|search|fetch|status|summary|changes/.test(tool)
        ? "read"
        : "write";
  return {
    name,
    description,
    part: "optional",
    installed: false,
    customized: false,
    update_available: false,
    taken: false,
    ...chain,
    tools: [],
    access: {},
    connectors: [],
    tool_servers: [],
    tool_effects: Object.fromEntries((over.tools ?? []).map((tool) => [tool, effect(tool)])),
    ...over,
  };
}

const writing = [
  "file_write",
  "file_read",
  "file_list",
  "publish_artifact",
  "record_outcome",
  "web_search",
  "web_fetch",
];
const reading = ["file_read", "file_list", "github_read_context", "github_read_file"];
const github = { tools: reading, connectors: ["github"] };

const reviewers = ["security-reviewer", "architect-reviewer", "qa-reviewer"];

/** The built-in agents as a workspace with none of them is told of them. */
export function builtinPackage(): StorePackage {
  const agents = [
    agent("humagen", "Coordinates work and helps you set up the workspace", {
      part: "coordinator",
      tools: ["list_agents", "add_builtin_agent", "save_agent", "agent", "ask_person"],
      access: { spawn: ["writer", "analyst", "coder"] },
    }),
    agent("writer", "Writes documents, reports and tables, and publishes them as files", {
      tools: writing,
    }),
    agent(
      "analyst",
      "Answers questions about runs, failures, speed, spend and alerts, writes reports and project recaps",
      { tools: ["runs_summary", "list_alerts", "project_changes", ...writing] },
    ),
    agent(
      "coder",
      "Writes, tests and reviews code: changes in an isolated workspace, approved draft pull requests, recorded demos of an app or a site, and reviews with specialist findings in one verdict",
      {
        tools: [
          "shell",
          "file_write",
          "publish_artifact",
          "github_open_draft_pull_request",
          "github_push_pr_branch",
          "github_workflow_status",
          "github_ci_log",
          "github_rerun_ci",
          ...reading,
          "web_search",
          "web_fetch",
          "start_review",
          "submit_review",
          "use_skill",
        ],
        connectors: ["github"],
        access: { spawn: reviewers },
      },
    ),
    agent(
      "security-reviewer",
      "Reviews security: authentication, permissions, passwords and hashing, cryptography, secrets, untrusted input and dependencies, with concrete exploit scenarios",
      github,
    ),
    agent(
      "architect-reviewer",
      "Reviews architecture, boundaries and contract compatibility",
      github,
    ),
    agent("qa-reviewer", "Reviews behavior, regressions, reproductions and test coverage", github),
    agent(
      "skill-runner",
      "Runs one library skill another agent loads, and returns its findings",
      github,
    ),
    agent("approver", "Decides approvals in sessions set to Auto", { part: "recommended" }),
    agent("housekeeper", "Keeps agents, notes and knowledge tidy, and proposes fixes", {
      part: "recommended",
      tools: ["list_agents", "list_alerts", "read_agent"],
    }),
  ];
  return {
    name: "built-in",
    title: "Built-in",
    description: "The platform's own agents.",
    version: "sha256:a90a780c41d2",
    installed: false,
    missing: agents.map((a) => a.name),
    agents,
  };
}

/** The package as the workspace has it once these agents, or all of them, are added. */
export function having(
  pkg: StorePackage,
  names: string[] = pkg.agents.map((a) => a.name),
  over: Record<string, Partial<StoreAgent>> = {},
): StorePackage {
  const agents = pkg.agents.map((a) => ({
    ...a,
    installed: a.installed || names.includes(a.name),
    ...over[a.name],
  }));
  return {
    ...pkg,
    agents,
    installed: agents.some((a) => a.installed),
    missing: agents.filter((a) => !a.installed && !a.taken).map((a) => a.name),
  };
}
