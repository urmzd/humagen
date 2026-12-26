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
  tagline: "Catch the bugs your checks miss.",
  summary:
    "Humagen reviews pull requests, fixes failing checks and answers in Slack. It is free and open source, and it runs on your own server.",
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
      line: "AI agents for GitHub and Slack, on your own server.",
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
  title: "Catch the bugs your checks miss",
  lede: "Humagen reviews pull requests, fixes failing checks and answers in Slack. It is free and open source, and it runs on your own server.",
  action: "Install Humagen",
};

/** showcase/recording.md says where each number in the film comes from. */
export const demo = {
  title: "17 checks passed. One hid a bug.",
  length: "0:31",
  play: "Play Film",
  summary:
    "A pull request passed 17 checks. One of them should have validated 162 Slack layouts, and validated none, because of one wrong name. Humagen’s review found it in 2 minutes and 39 seconds. One line fixed it.",
  source:
    "This is a real pull request to Humagen. Its numbers come from the public record, and the review is shown again in the current version.",
  link: { label: "See the pull request", href: `${site.repo}/pull/713` },
};

/**
 * What a team gains, what to type, and what comes back. Each is in a guide: docs/reference/github.md
 * ("Automatic review" and "Push a fix to a pull request's branch"), docs/guides/background.md and
 * docs/guides/schedules-from-a-conversation.md.
 */
export const asks = {
  heading: "Work you can give to Humagen",
  items: [
    {
      gain: "Get a first review in minutes",
      place: "GitHub",
      say: "@humagen review",
      does: "It reads the change and says what to fix before you merge. Automatic review can cover every pull request.",
    },
    {
      gain: "Fix a failing check from the pull request",
      place: "GitHub",
      say: "@humagen fix the failing check",
      does: "It edits and tests the change in a sandbox. You get a patch, or a commit if you allow it to push.",
    },
    {
      gain: "Stop checking if the release is out",
      place: "Slack",
      say: "@Humagen tell me when the release workflow on main passes",
      does: "It checks every 15 minutes and tells you once, when it passes.",
    },
    {
      gain: "Get the weekly update without writing it",
      place: "Slack",
      say: "@Humagen every Monday at 9, post what changed in this project",
      does: "It drafts a schedule. After you approve it, the update arrives every week.",
    },
  ] as const,
};

export const record = {
  heading: "See the line, the reason and the fix",
  body: "Ask a follow-up in the same session. Your team can see what the agent read, what it did and what it cost.",
  alt: "The review of pull request 713 in Humagen: changes requested, one error in package.json line 14 and two warnings.",
};

/** LICENSE, README.md, docs/reference/openai-compatible.md and docs/architecture/security.md. */
export const reasons = {
  heading: "Free for your whole team",
  items: [
    {
      name: "Add everyone",
      value: "There is no charge per person. You pay for your server and for the models you use.",
    },
    {
      name: "Keep your code on your server",
      value: "Only the model you choose and the tools you connect receive any of it.",
    },
    {
      name: "Use the model you want",
      value: "Anthropic, OpenAI, Google, Amazon Bedrock, or one you run yourself.",
    },
    {
      name: "Read and change all of it",
      value: "All of the code is public, under the Apache License 2.0.",
    },
  ],
};

/** docs/guides/install.md, integrations.md, deploy.md and model-data-guard.md. */
export const install = {
  heading: "Install Humagen",
  start: {
    title: "Try it on your computer",
    body: "It runs on macOS and Linux and opens in your browser. Add a model key to start.",
    commands: [
      "curl -fsSL https://raw.githubusercontent.com/urmzd/humagen/main/install.sh | sh",
      "humagenctl start",
    ],
  },
  next: [
    {
      title: "Connect GitHub or Slack",
      body: "Run one command for each. GitHub also needs a public address, so that its events can reach your server.",
      links: [
        { label: "Connect GitHub", href: `${docs.href}guides/github/` },
        { label: "Connect Slack", href: `${docs.href}guides/slack/` },
      ],
    },
    {
      title: "Share it with your team",
      body: "Use Docker or Kubernetes, with Postgres. Team sign-in also needs the data guard, which checks text before a model reads it.",
      links: [
        { label: "Deploy Humagen", href: deployment.href },
        { label: "Set up the data guard", href: `${docs.href}guides/model-data-guard/` },
      ],
    },
  ],
};
