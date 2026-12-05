<p align="center">
  <h1 align="center">Humagen</h1>
  <p align="center">
    A shared workspace where people and agents work together on projects.
    <br /><br />
    <a href="#quick-start">Quickstart</a> &middot;
    <a href="https://docs.withhumagen.com/">Documentation</a> &middot;
    <a href="docs/guides/deploy.md">Deploy</a>
  </p>
</p>

<p align="center">
  <a href="https://github.com/urmzd/humagen/actions/workflows/ci.yml"><img src="https://github.com/urmzd/humagen/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  &nbsp;
  <a href="LICENSE"><img src="https://img.shields.io/github/license/urmzd/humagen" alt="License"></a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="apps/site/src/assets/demo/parallel-dark-wide.png">
    <img src="apps/site/src/assets/demo/parallel-light-wide.png" alt="Two agents working on a release handoff in Humagen" width="80%">
  </picture>
</p>
<p align="center"><em>Two agents work on the same release handoff. See more recorded workflows at <a href="https://withhumagen.com/#request">withhumagen.com</a>.</em></p>

| I want to | Start here |
| --- | --- |
| Try a workflow without credentials | [Render the review example](#render-a-review). |
| Run a workspace locally | [Start Humagen](#quick-start). |
| Use it with my team | [Connect GitHub or Slack](docs/guides/integrations.md) or [deploy Humagen](docs/guides/deploy.md). |

## Render a review

Run this command from a checkout to see how Humagen formats a GitHub review.

```sh
go run ./examples/github-review
```

<img src="docs/brand/github-review.png" alt="A fixture review returns Needs changes and lists three findings by severity" width="551">

The example uses fixture findings and needs no credentials. [Read the full report](examples/github-review/preview.md).

## Features

- **Agents that work together**: tag an `@agent`, or let every available agent decide whether to join. Agents call each other as subagents, handoffs or delegations, and wait for a person when they need an approval or an answer.
- **Any model, per agent**: Anthropic, OpenAI, Google Gemini directly or through Vertex AI, or any OpenAI-compatible server such as Ollama. Each agent names its own model and its fallbacks.
- **Self-hosted**: one process and Postgres, on a laptop, a VM or Kubernetes. Your data stays on machines you own.
- **Rules you set**: tenant permissions, per-project limits, action policies and admission checks. Nothing is allowed until it is granted, and spend is counted per run.
- **A record of every run**: traces, the journal, alerts, usage and spend show who asked, which agent answered, what it called and what it cost. Runs are durable and replay after a crash.
- **Where people already work**: the web console, a Slack app in channels and threads, and GitHub comments, all showing the same events.
- **Answers from your knowledge**: projects hold knowledge sources searched by vectors and keywords, and search returns only what the person asking may read.
- **Tools that act as you**: MCP tools run in a sandbox with each person's own credential, never a shared one.
- **Agents with a lifecycle**: revisions, deterministic evals, schedules and analytics. A run keeps the definition it started with.

What is built, and its current limits, is in the [status table](docs/architecture/overview.md#status).

## Installation

```sh
curl -fsSL https://raw.githubusercontent.com/urmzd/humagen/main/install.sh | sh
humagen start
```

One binary for Linux or macOS with the web console inside; open <http://127.0.0.1:8080>. For a server, the image is `ghcr.io/urmzd/humagen` and the Helm chart is `oci://ghcr.io/urmzd/charts/humagen`. See [Install](docs/guides/install.md) for local, Docker Compose, Kubernetes and Google Cloud, and for the agent skills (`npx skills add urmzd/humagen`).

### From source

#### Prerequisites

| Requirement | Version |
|-------------|---------|
| Go | from [`go.mod`](go.mod) |
| Node.js | 22.12+ or 24+ |
| pnpm | from [`package.json`](package.json) |

```sh
git clone https://github.com/urmzd/humagen.git
cd humagen
go mod download
pnpm install
```

## Quick Start

From a checkout (with the binary from `install.sh`, `humagen start` is all of it):

```sh
pnpm --filter @humagen/console build
go run ./cmd/humagen start
```

Open <http://127.0.0.1:8080>. `humagen start` runs everything in one process: loopback sign-in, in-memory stores, an example project, and the console. Agents need a model: enable a provider in Settings, under Model providers (an Anthropic, OpenAI or Google key, Vertex AI, or an OpenAI-compatible server such as Ollama). A new workspace has the entry agent, `humagen`, and the approval agent; the writer, the analyst and the code reviewers are packages to install from the Store on the Agents page. The built-in agents run as soon as one their models name is enabled.

On a terminal, the first start asks a few questions (name, model providers, MCP tools, sign-in, Slack) and writes `humagen.yaml` to your config directory.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="apps/site/src/assets/demo/agents-dark.png">
    <img src="apps/site/src/assets/demo/agents-light.png" alt="The Agents page: each agent with its health, runs, success rate and median time over 24 hours" width="30%">
  </picture> &nbsp;
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="apps/site/src/assets/demo/usage-dark.png">
    <img src="apps/site/src/assets/demo/usage-light.png" alt="The Usage page: runs, how many finished without help, failures, spend and tokens" width="30%">
  </picture> &nbsp;
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="apps/site/src/assets/demo/policies-dark.png">
    <img src="apps/site/src/assets/demo/policies-light.png" alt="The action policy: whether agents may read context, write files, publish, send messages or call other agents" width="30%">
  </picture>
</p>
<p align="center"><em>Agents &middot; Usage &middot; Policies</em></p>

## Examples

| Example | Description |
|---------|-------------|
| [`github-review`](examples/github-review/) | Review agent, fixer agent and GitHub App manifest. `go run ./examples/github-review` renders a token-free preview |
| [`slack`](examples/slack/) | Slack app manifest |
| [`ui/basic`](examples/ui/basic/) | Render shared UI components |

## Usage

### Start a conversation

`POST /api/runs` takes `agent`, `text`, and optionally `after` and `project`.

- `agent` names who answers, or `*` to ask every available agent whether to join; each that does answers in the same conversation (the first run is returned), and with none the answer is 409. Routing is the entry agent's: until it lands, `*` asks agents only where a program built on Humagen supplies its own asker.
- Leave `agent` out and the nearest default answers: the project's, its ancestors', then the workspace's. With none set, the answer is 409.
- `after` names the turn the message follows. Naming a turn that already has a reply starts a branch.

### Use a real model

Set `ANTHROPIC_API_KEY` before starting and configure an agent with provider `anthropic`.

### Connect Slack and GitHub

A workspace answers through one or more [clients](docs/reference/clients.md): a Slack app or a GitHub installation, each with its own identity, secrets, agents and limits. Run `humagen install slack` or `humagen install github` and follow the [Slack](docs/guides/slack.md) or [GitHub](docs/guides/github.md) guide. The references are [Slack](docs/reference/slack.md) and [GitHub](docs/reference/github.md).

### Manage the workspace from an MCP client

`POST /api/mcp` is the humagen MCP. Each management operation of the API is a tool: agents, evals, sessions and runs, messages, alerts, connections, model providers, schedules and settings. A call is made as you, through the same route, so you are offered only what your permissions allow. Add it to an MCP client with your workspace's address and a bearer token, for example in Claude Code:

```sh
claude mcp add --transport http humagen https://YOUR_HOST/api/mcp --header "Authorization: Bearer $HUMAGEN_TOKEN"
```

A local preview with dev sign-in needs no token.

### Deploy

Run the same config on your own infrastructure with compose, Helm or Flux. Point `stores` at Postgres, `blobs` at S3 and `auth` at your identity provider. See [deploy](docs/guides/deploy.md) and [security](docs/architecture/security.md) for real sign-in, roles and machine tokens.

## How it works

One repository holds the platform. [saige](https://github.com/urmzd/saige) is its dependency: Saige provides `orchestration` for events and connectors, `durable` for replay, and `sandbox` confines them (formerly sandbox).

| Concept | What it is |
|---------|------------|
| **Event** | One envelope (`id`, `source`, `type`, `channel`, `time`, `hops`, `data`). `type` is the only discriminator and carries the version, such as `message.posted.v1` or `run.completed.v1`. A type this build does not know is kept as raw bytes, never guessed |
| **Channel** | Where an event is published, such as `slack://T01/C02`. One bus carries every event; a subscriber names channels and type prefixes, and an empty subscription receives nothing |
| **Definition** | An agent is a saige definition, stored per workspace and versioned. A run pins its name, version and digest, and fails rather than replay a prompt that moved |
| **Runtime** | One turn of a run. The default wraps saige's agent loop inside a saige sandbox; `humagen.WithRuntime` plugs in another. saige's `durable` keeps runs durable |

A message in the console, Slack or GitHub is an event, the agent's answer streams back as `run.*` events on the same channel, and each surface renders them. See [architecture](docs/architecture/overview.md) and [flow's event design](https://github.com/urmzd/saige/blob/main/docs/architecture/orchestration-events.md).

## Configuration

One file, two documents:

| Document | Controls |
|----------|----------|
| `System` | Sign-in, stores, bus, files, voice notes, limits |
| `Platform` | Models, tools, agents, Slack, GitHub, workspace settings (one per workspace) |

Name where each secret lives (`env:NAME`, `keychain:SERVICE`, `op://VAULT/ITEM/FIELD`). Humagen reads it when used and never stores it. Flags override the file (`humagen start -addr 127.0.0.1:9090`). See [the spec](docs/reference/spec.md).

## API

[`api/openapi.yaml`](api/openapi.yaml) is the contract: every route, its permission, request, response and event stream. Tests fail when it and the server disagree. [`packages/client`](packages/client) is the generated TypeScript client. See [the API guide](docs/reference/api.md).

| Route | Permission |
|-------|------------|
| `GET /api/me` | Signed in |
| `GET`, `POST /api/agents`, `PUT /api/agents/{name}`, `GET /api/agents/{name}/history` | `agents:read`, `agents:write` |
| `GET`, `POST /api/runs`, `GET /api/runs/{id}`, `/tree`, `/trace` | `runs:read`, `runs:write` |
| `GET /api/threads`, `GET /api/threads/{id}` | `runs:read` |
| `GET /api/join?q=&project=`, `GET`, `PUT /api/settings`, `PUT /api/agents/{name}/home` | `agents:read`, `agents:write` |
| `GET`, `PUT /api/projects/{name}/agents` | `projects:read`, `projects:write` |
| `GET`, `PUT /api/projects/{name}/knowledge` | `projects:read`, `projects:write` (naming sources also takes `knowledge:read`) |
| `GET /api/people`, `GET /api/people/{handle}/photo` | `people:read` |
| `GET /api/voice`, `POST /api/voice/transcriptions` | `speech:write` |
| `GET`, `POST /api/evals`, `PUT`, `DELETE /api/evals/{name}`, `POST .../run`, `GET .../runs` | `evals:read`, `evals:write` |
| `GET`, `PUT /api/preferences`, `GET`, `PUT`, `DELETE /api/preferences/photo` | Signed in, the caller's own |
| `POST /api/runs/{id}/calls` | `runs:write` |
| `GET /api/events?channel=&type=&run=&from=&inbox=` | `runs:read`, server-sent events of the event union |
| `GET /api/analytics?window=1h` | `runs:read` |
| `GET /api/journal?agent=&run=&type=&origin=&q=&window=` | `runs:read` |
| `GET`, `POST /api/schedules`, `DELETE /api/schedules/{name}`, `POST .../pause`, `.../resume`, `.../run` | `schedules:read`, `schedules:write` |
| `GET /api/alerts`, `POST /api/alerts/{id}/ack`, `GET`, `POST`, `DELETE /api/alert-rules` | `alerts:read`, `alerts:write` |
| `GET`, `POST /api/knowledge`, `.../{name}/documents`, `GET /api/knowledge/search?q=` | `knowledge:read`, `knowledge:write` |
| `POST /api/knowledge/{name}/imports`, `PUT .../imports/{id}` | `knowledge:import` (the platform also requires `knowledge:write`) |

## Development

Run the backend and the console with hot reload in two terminals, then open <http://127.0.0.1:5173>:

```sh
make dev
make web
```

To keep conversations across restarts, run Postgres in a container and point the backend at it:

```sh
docker run -d --name humagen-postgres -p 127.0.0.1:5432:5432 \
  -e POSTGRES_USER=humagen -e POSTGRES_PASSWORD=humagen -e POSTGRES_DB=humagen postgres:17-alpine
HUMAGEN_POSTGRES_URL='postgres://humagen:humagen@127.0.0.1:5432/humagen?sslmode=disable' make dev
```

If you use [Tilt](https://docs.tilt.dev/), `make tilt` starts all three and restarts each as you edit. It's optional. See [docs/guides/develop.md](docs/guides/develop.md).

| Task | Command |
|------|---------|
| Set up hooks and modules | `make init` |
| Format, lint and test | `make check` |
| Test with race detection | `make test` |
| Web typecheck and tests | `cd apps/console && pnpm typecheck && pnpm test` |
| Adapter typecheck and tests | `cd packages/adapter && pnpm typecheck && pnpm test` |
| Slack app lint, typecheck and tests | `cd apps/slack && pnpm exec biome check && pnpm typecheck && pnpm test` |
| Regenerate the TypeScript client | `make client` |
| Client typecheck and tests | `make client-check` |
| Lint the API spec | `make spec-lint` |
| Regenerate the README and site captures | [Record the four chapter frames](#record-the-chapter-frames), then run `teasr run` |

### Record the chapter frames

Start `make dev-live` with a model provider and run `make web`. Use the
[examples](examples/) to run a request, a parallel task, a task that pauses
for approval, and a task with a saved result. Use public or example input
files so the captures can be published. Leave the approval waiting.

Pass the four resulting conversation IDs to the capture host:

```sh
SHOWCASE_SESSIONS='{"request":"s_…","parallel":"s_…","approval":"th-…","record":"th-…"}' make showcase-frames
```

With the host still running, run `teasr run` with teasr 0.24 or later.
It writes the two themes and sizes for each chapter and the current Agents,
Usage and Policies screens in `apps/site/src/assets/demo/`. The site and
README share those images. Set `CHROMIUM` if the capture host should run an
installed Chromium in place of Chrome.

## Documentation

The [Humagen guide](https://docs.withhumagen.com/) walks through rendering a local review and opening your first session. The documentation workflow checks the guide on pull requests and publishes changes from `main` to [docs.withhumagen.com](https://docs.withhumagen.com/).

Build the documentation from the repository root with [uv](https://docs.astral.sh/uv/). The static site is written to `site/`. The preview command prints the local address.

```sh
uvx --from zensical==0.1.2 zensical build
uvx --from zensical==0.1.2 zensical serve
```

The guide's logo, fonts and colors live in `docs/brand/`, copied from the shared theme in [urmzd.com](https://github.com/urmzd/urmzd.com/tree/main/docs-site/public/brand), so a local preview shows the same theme as the published guide.

- [Roadmap](docs/plans/roadmap.md)
- [Architecture and status](docs/architecture/overview.md)
- [API contract and events](docs/reference/api.md)
- [The spec](docs/reference/spec.md)
- [saige flow: events, channels, definitions and the Runtime](https://github.com/urmzd/saige/blob/main/docs/architecture/orchestration-events.md)
- [Projects](docs/architecture/projects.md)
- [Agent calls](docs/architecture/agent-calls.md)
- [Authorization](docs/reference/authorization.md)

## License

[Apache-2.0](LICENSE)
