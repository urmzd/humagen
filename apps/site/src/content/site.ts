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
  tagline: "Run AI agents on your own server.",
  summary:
    "Humagen agents review pull requests, answer in Slack and watch your releases. It is free, open source and runs on your own server.",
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
      line: "They review pull requests, answer in Slack and watch your releases.",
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
  title: "Run AI agents on your own server",
  lede: "They review pull requests, answer in Slack and watch your releases. Humagen is free and open source.",
  action: "Install Humagen",
};

/** showcase/recording.md says where each number in the film comes from. */
export const demo = {
  title: "17 checks passed",
  length: "0:31",
  play: "Play Film",
  summary:
    "A pull request passed 17 checks. One of them should have validated 162 Slack layouts, and validated none, because of one wrong name. Humagen’s review found it. One line fixed it.",
  source:
    "This is a real pull request to Humagen. Its numbers come from the public job logs, and the review is shown again in the current version.",
  link: { label: "See the pull request", href: `${site.repo}/pull/713` },
};

/**
 * What to type, and what comes back. Each is in a guide: docs/reference/github.md ("Reply or review" and
 * "Push a fix to a pull request's branch"), docs/guides/background.md and docs/guides/schedules-from-a-conversation.md.
 */
export const asks = {
  heading: "What you can ask",
  items: [
    {
      place: "GitHub",
      say: "@humagen review",
      does: "It reads the change and posts a review. Each finding names its file and line.",
    },
    {
      place: "GitHub",
      say: "@humagen fix the failing check",
      does: "It edits and tests the change in a sandbox, then pushes one commit to the pull request.",
    },
    {
      place: "Slack",
      say: "@Humagen tell me when the release workflow on main passes",
      does: "It checks every 15 minutes and tells you once, when it passes.",
    },
    {
      place: "Slack",
      say: "@Humagen every Monday at 9, post what changed in this project",
      does: "It drafts a schedule. After you approve it, the update arrives every week.",
    },
  ] as const,
};

export const record = {
  heading: "See what each agent did",
  body: "Every request opens a session in the console. Your team can read the findings, ask a follow-up and see what it cost.",
  alt: "The review of pull request 713 in Humagen: changes requested, one error in package.json line 14 and two warnings.",
};

/** README.md, docs/guides/install.md, docs/reference/openai-compatible.md, docs/architecture/security.md and docs/guides/model-data-guard.md. */
export const facts = {
  heading: "Price and requirements",
  rows: [
    {
      name: "Price",
      value: "Free. You pay for your server and for the models you use.",
    },
    { name: "License", value: "Apache License 2.0, for all of the code." },
    { name: "Runs on", value: "macOS or Linux, Docker, or Kubernetes. A team needs Postgres." },
    {
      name: "Models",
      value: "Anthropic, OpenAI, Google, Amazon Bedrock, or a compatible server you run yourself.",
    },
    {
      name: "Your data",
      value:
        "Stays on your server. Prompts go to the model you choose, and connected tools can send data elsewhere.",
    },
    {
      name: "Team sign-in",
      value:
        "Okta, Google, GitHub, Slack or a code by email. It also needs the data guard, which checks text before a model reads it.",
      link: { label: "Set up the data guard", href: `${docs.href}guides/model-data-guard/` },
    },
  ] as { name: string; value: string; link?: { label: string; href: string } }[],
};

/** docs/guides/install.md, github.md and slack.md. */
export const install = {
  heading: "Install Humagen",
  steps: [
    {
      title: "Install and start it",
      commands: [
        "curl -fsSL https://raw.githubusercontent.com/urmzd/humagen/main/install.sh | sh",
        "humagenctl start",
      ],
    },
    {
      title: "Connect GitHub",
      commands: [
        "humagenctl install github --webhook-url https://hooks.example.com/connectors/github",
      ],
    },
    { title: "Connect Slack", commands: ["humagenctl install slack"] },
  ],
  link: { label: "Read the Install Guide", href: `${docs.href}guides/install/` },
};
