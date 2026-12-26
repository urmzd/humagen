// Every fact the site states lives here, so the pages, their metadata and
// llms.txt say the same thing. Inline code is written in backticks and
// rendered by src/lib/inline.ts. The repository is the source of truth:
// README.md, docs/guides/deploy.md, docs/reference/spec.md and the status
// table in docs/architecture/overview.md. The terms page's text is in
// terms.ts, beside this file, so its history is its own.

export const site = {
  name: "Humagen",
  url: "https://withhumagen.com",
  repo: "https://github.com/urmzd/humagen",
  license: "Apache-2.0",
  releases: "https://github.com/urmzd/humagen/releases",
  tagline: "Build AI agents on your terms.",
  summary:
    "Humagen is a free, open source workspace where your team and its AI agents work in one session. Run it on your own machine or server.",
};

/** A link into the repository's docs on GitHub. */
export const doc = (path: string) => `${site.repo}/blob/main/${path}`;

/** A page's social preview card (src/lib/og.ts): a title and one line. */
export type Card = { title: string; line: string };

export type Page = { path: string; title: string; description: string; card?: Card };

export const pages = {
  home: {
    path: "/",
    title: `Humagen | ${site.tagline}`,
    description: site.summary,
    card: {
      title: site.tagline,
      line: "Free and open source. Your team and its agents in one session.",
    },
  },
  terms: {
    path: "/terms",
    title: "Terms | Humagen",
    description:
      "What the Apache License 2.0 gives you, what an AI answer is, and who answers for a Humagen deployment.",
    card: {
      title: "Terms",
      line: "Open source under the Apache License 2.0, self-hosted. AI answers can be wrong.",
    },
  },
} satisfies Record<string, Page>;

/** The published guides, and where questions go. */
export const docs = { label: "Docs", href: "https://docs.withhumagen.com/" };
export const deployment = {
  href: `${docs.href}guides/deploy/`,
  privateVmHref: `${docs.href}guides/deploy-gcp-vm/`,
};
export const help = { label: "Ask on GitHub", href: `${site.repo}/issues` };

export const hero = {
  title: site.tagline,
  lede: "Humagen is a free, open source workspace where your team and its AI agents work in one session.",
  action: "Start Free",
  note: "No account. No card. Bring any model.",
};

export const demo = {
  title: "Build a shift handoff agent",
  length: "0:33",
  setup:
    "Qwen3 8B streamed the reply on a Mac, through Ollama and a custom adapter. We joined three clips and shortened pauses. The people and notes are fictional.",
};

export const problem = {
  heading: "An AI chat belongs to one person. The work belongs to a team.",
  body: "In a private chat, the next shift never sees what was found. Humagen keeps the agent, its answer and the people in the same session.",
};

export const journey = {
  heading: "How a team catches a missed task",
  chapters: [
    {
      id: "setup",
      title: "Set the rule once",
      body: "Tell your agent, Shift Lead, to list each task with its owner and deadline. If nobody has claimed it, mark it “Unassigned.”",
      alt: "Shift Lead’s saved instructions in revision 2, including the rule for unassigned work.",
    },
    {
      id: "result",
      title: "Spot the gap",
      body: "Mia pastes the morning notes. Shift Lead flags the noon freezer check as unassigned.",
      alt: "Shift Lead lists Leo and Mia’s tasks and marks the noon freezer check as unassigned.",
    },
    {
      id: "together",
      title: "Close it together",
      body: "Leo sees the same answer and takes the task. A person decides, and the whole team can see it.",
      alt: "In the same session, Leo takes the freezer check and Mia thanks him.",
    },
  ],
};

/**
 * What a team gets, each line from its guide: docs/guides/slack.md and github.md, push-notifications.md,
 * docs/reference/openai-compatible.md, docs/reference/authorization.md (scopes and invites) and docs/architecture/security.md.
 */
export const features = {
  heading: "Everything is included",
  items: [
    {
      icon: "message",
      title: "Slack and GitHub",
      body: "Add Humagen to a channel or a repository. Each gets a project that keeps its conversations.",
    },
    {
      icon: "bell",
      title: "Your phone",
      body: "Turn on notifications to hear when work needs you. Reply or approve in the same session.",
    },
    {
      icon: "server",
      title: "Any model",
      body: "Add a hosted model, or run a compatible one yourself. Connected tools can still send data elsewhere.",
    },
    {
      icon: "shield",
      title: "Permissions",
      body: "Choose which tools each agent can use, where it may work and when it must ask for approval.",
    },
    {
      icon: "users",
      title: "Team sign-in",
      body: "Use Okta, Google, GitHub, Slack or an email code. Invite people by email and choose their role.",
    },
    {
      icon: "code",
      title: "All the source",
      body: "Review a run, then change the instructions, or the code itself.",
    },
  ] as const,
};

/** docs/guides/install.md, "On your machine". */
export const start = {
  heading: "Free. All of it.",
  body: "Every feature is in the open source code, under the Apache License 2.0. You pay only for the servers and AI models you choose.",
  commands: [
    "curl -fsSL https://raw.githubusercontent.com/urmzd/humagen/main/install.sh | sh",
    "humagenctl start",
  ],
  systems: "For macOS and Linux. It opens in your browser.",
  link: { label: "Read the Install Guide", href: `${docs.href}guides/install/` },
};
