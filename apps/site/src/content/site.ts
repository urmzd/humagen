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
  tagline: "Give your team agents that work together.",
  summary:
    "Ask once in Slack, GitHub or your browser. Your agents split the work and bring back one answer. Free and open source, in your own network.",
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
      line: "Ask once in Slack, GitHub or your browser. Free, in your own network.",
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
  title: "Give your team agents that work together",
  lede: site.summary,
  action: "Install Humagen",
};

/** Humagen answering three questions. showcase/recording.md says how each one was recorded. */
export const demo = {
  heading: "Three agents answer one question",
  choose: "Choose a question",
  note: "Recorded in Humagen with example data, and shown faster than it ran.",
  items: [
    {
      id: "signups",
      say: "Why did sign-ups drop on Tuesday?",
      shows:
        "Analyst finds when it dropped. Engineer checks what changed. Support reads what customers say. The answer: release 2.8 refuses email addresses with a plus sign.",
    },
    {
      id: "renewal",
      say: "Get me ready for the Acme renewal",
      shows:
        "Account reads the past meetings. Support lists their open requests. Finance checks the contract. The answer: start with the two requests that are still open.",
    },
    {
      id: "library",
      say: "Let’s open a library on our street",
      shows:
        "Builder finds a place. Librarian finds the books. Treasurer finds the money. The answer: a plan with three steps, to open in May.",
    },
  ],
} as const;

/** The film. showcase/film-credits.md lists its footage and music. A changed film needs a new file name: the deploy caches media for a year. */
export const film = {
  action: "Watch the Film",
  length: "0:30",
  title: "The Humagen film",
  file: "/demo/film-2.mp4",
  poster: "/demo/film-2.jpg",
  summary:
    "Calm piano music, and no words. A campfire, a camel caravan, a mail rider, a ship, a steam engine, a telegraph and a jet follow each other, then lines join the lights of cities. Someone types one message in Humagen, and three agents plan a library on a street. It ends in a real library, where one window becomes the Humagen mark.",
  credits: { label: "Film credits", href: doc("apps/site/showcase/film-credits.md") },
};

/** README.md, docs/architecture/overview.md (status) and docs/architecture/workbench.md. */
export const change = {
  heading: "Stop passing answers between chats",
  before: "Everyone has their own AI",
  after: "Your team shares Humagen",
  rows: [
    {
      about: "What it knows",
      before: "Each person adds their own files",
      after: "Connect your files and code once, for everyone",
    },
    {
      about: "The work",
      before: "You copy from one chat to the next",
      after: "Agents pass the work to each other",
    },
    {
      about: "The answer",
      before: "Stays with the person who asked",
      after: "Stays in a session your team can open",
    },
    {
      about: "The record",
      before: "Spread over many accounts",
      after: "Who asked, what each agent did and what it cost",
    },
  ],
};

/**
 * README.md, docs/guides/slack.md, docs/reference/github.md ("Automatic review"),
 * docs/guides/schedules-from-a-conversation.md and the action policy in docs/architecture/overview.md.
 */
export const steps = {
  heading: "How it works",
  agent: {
    name: "Make an agent for each job",
    value:
      "Start from a template or from nothing. Give it instructions, a model and the tools it may use.",
    alt: "New Agent in Humagen: your own agent, with a goal, a name and a look, from scratch or from templates such as Document Writer and Researcher.",
  },
  ask: {
    name: "Ask where you already work",
    value: "Each message opens a session. Your team can read it, join it and ask what comes next.",
  },
  approve: {
    name: "Choose what needs a yes",
    value: "You set what an agent may do on its own. For anything else, it stops and asks.",
    alt: "Engineer, an agent in Humagen, asks “Write this file?” with two buttons: Deny and Approve.",
  },
};

export const asks = [
  { place: "Slack", say: "@Humagen every Monday at 9, post what changed in this project" },
  { place: "GitHub", say: "@humagen review" },
  { place: "Browser", say: "Why did sign-ups drop on Tuesday?" },
] as const;

/** showcase/recording.md says where each number comes from. */
export const record = {
  heading: "It found the bug that 17 checks missed",
  body: "On December 4, a change to Humagen itself passed 17 checks. One of them had checked nothing. Humagen’s review found it in 2 minutes and 39 seconds, and one line fixed it.",
  link: { label: "See the pull request", href: `${site.repo}/pull/713` },
  note: "The review is shown again in the current version.",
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
      name: "Keep your data in your network",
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
