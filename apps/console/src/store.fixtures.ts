import type { StoreAgent, StorePackage } from "./api.ts";

/**
 * Store packages for the gallery. Core copies what the server ships
 * (internal/platform/builtin.go); `generatedPackages` are made up, to show a
 * fuller catalog, and are named as such wherever they are drawn.
 */
const chain = {
  provider: "anthropic",
  model: "claude-sonnet-5-5",
  fallbacks: [
    { provider: "openai", model: "gpt-6.2-sol" },
    { provider: "google", model: "gemini-4-hydrogen" },
  ],
};

function agent(name: string, description: string, over: Partial<StoreAgent> = {}): StoreAgent {
  return {
    name,
    description,
    installed: false,
    customized: false,
    update_available: false,
    taken: false,
    ...chain,
    tools: [],
    access: {},
    connectors: [],
    tool_servers: [],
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

const specialists = ["security-reviewer", "architect-reviewer", "qa-reviewer"];

export function corePackage(): StorePackage {
  return {
    name: "humagen/core",
    title: "Core",
    description: "Agents for everyday work: writing, analysis, code and pull request reviews.",
    version: "sha256:a90a780c41d2",
    installed: false,
    missing: ["humagen-writer", "humagen-analyst", "humagen-coder", ...specialists, "skill-runner"],
    agents: [
      agent("humagen-writer", "Writes documents, reports and tables, and publishes them as files", {
        tools: writing,
      }),
      agent(
        "humagen-analyst",
        "Answers questions about runs, failures, speed, spend and alerts, writes reports and project recaps",
        { tools: ["runs_summary", "list_alerts", "project_changes", ...writing] },
      ),
      agent(
        "humagen-coder",
        "Writes, tests and reviews code: changes in an isolated workspace, approved draft pull requests, recorded demos of an app or a site, and reviews with specialist findings in one verdict",
        {
          tools: [
            "shell",
            "file_write",
            "publish_artifact",
            "github_open_draft_pull_request",
            "github_push_pr_branch",
            "github_workflow_status",
            ...reading,
            "web_search",
            "web_fetch",
            "start_review",
            "submit_review",
            "use_skill",
          ],
          connectors: ["github"],
          access: { spawn: specialists },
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
      agent(
        "qa-reviewer",
        "Reviews behavior, regressions, reproductions and test coverage",
        github,
      ),
      agent(
        "skill-runner",
        "Runs one library skill another agent loads, and returns its findings",
        github,
      ),
    ],
  };
}

/** A package as the workspace has it once installed. */
export function installed(pkg: StorePackage, over: Record<string, Partial<StoreAgent>> = {}) {
  return {
    ...pkg,
    installed: true,
    missing: [],
    agents: pkg.agents.map((a) => ({ ...a, installed: true, ...over[a.name] })),
  };
}

/** Made up, not shipped: only here to show the catalog with more than one package. */
export function generatedPackages(): StorePackage[] {
  const made = (
    name: string,
    title: string,
    description: string,
    agents: StoreAgent[],
  ): StorePackage => ({
    name: `example/${name}`,
    title,
    description,
    version: "sha256:0000000generated",
    installed: false,
    missing: agents.map((a) => a.name),
    agents,
  });
  return [
    made(
      "support",
      "Support (generated)",
      "Answers customer questions in Slack from your help center and files what it cannot answer.",
      [
        agent("support-desk", "Answers questions from the help center", {
          tools: ["source_search", "slack_reply"],
          connectors: ["slack"],
          access: { spawn: ["support-triage"] },
        }),
        agent("support-triage", "Files what could not be answered", {
          tools: ["source_search", "record_outcome"],
          connectors: ["slack"],
        }),
      ],
    ),
    made("releases", "Releases (generated)", "Drafts release notes from merged pull requests.", [
      agent("release-notes", "Drafts release notes from merged pull requests", {
        tools: [...reading, "file_write", "publish_artifact"],
        connectors: ["github"],
      }),
    ]),
    made(
      "research",
      "Research (generated)",
      "Reads the web and your sources, and writes a cited brief.",
      [
        agent("researcher", "Reads the web and your sources", {
          tools: ["web_search", "web_fetch", "source_search"],
          provider: "openai",
          model: "gpt-6.2-sol",
          fallbacks: [],
        }),
        agent("brief-writer", "Writes a cited brief", { tools: writing }),
      ],
    ),
  ];
}

export const storeAgentNames = [
  ...corePackage().agents,
  ...generatedPackages().flatMap((p) => p.agents),
].map((a) => a.name);
