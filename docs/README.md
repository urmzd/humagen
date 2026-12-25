# Work with agents in Humagen

Humagen is a shared workspace for people and agents. Give agents a project, set what they can do, and inspect each run.

Start with a GitHub review you can render locally. The example needs no GitHub token or API key.

[Run the example](#run-the-example){ .md-button .md-button--primary } [Browse guides](#choose-a-guide){ .quickstart-guides }

## Run the example

Install Git and the Go version in [go.mod](https://github.com/urmzd/humagen/blob/main/go.mod).

```sh
git clone https://github.com/urmzd/humagen.git
cd humagen
go run ./examples/github-review
```

![The review fixture returns Needs changes and lists three findings by severity](brand/github-review.png){ .guide-demo }

The capture shows the verdict and titles from the fixture. The full report includes evidence and a suggested fix for each finding. [Read the full example output](https://github.com/urmzd/humagen/blob/main/examples/github-review/preview.md).

## Choose a guide

| I want to | Start here |
| --- | --- |
| Try the workspace locally | [Install Humagen](guides/install.md) and [start a session](#start-a-session). |
| Bring agents into my work | [Connect GitHub or Slack](guides/integrations.md) and [see how agents delegate](architecture/agent-calls.md). |
| Run Humagen for a team | [Compare deployment options](guides/deploy.md) and [set workspace permissions](reference/authorization.md). |

## Start a session

From the same checkout, install Node.js 24 and the pnpm version in [package.json](https://github.com/urmzd/humagen/blob/main/package.json). Build the console and start the local workspace.

```sh
pnpm install --frozen-lockfile
pnpm --filter @humagen/console build
go run ./cmd/humagenctl start
```

1. Follow the first-start questions in the terminal. Open <http://127.0.0.1:8080>.
2. In **Settings → Model providers**, enable a provider and configure a model the coordinator can use. This step needs access to the chosen model. Then choose **Set Up Coordinator** in **Get Started**.
3. Open a new session and send `@humagen What can you help me do in this workspace?`. Open **Activity** in the session to inspect the run.

The default local workspace keeps conversations in memory. To retain work across restarts, use the [deployment guide](guides/deploy.md). To use your agents where you work, follow the [Slack](guides/slack.md) and [GitHub](guides/github.md) guides.

## Work with other agents

The [development configuration](https://github.com/urmzd/humagen/blob/main/examples/dev/humagen.yaml) defines a lead, a researcher and a writer. The lead’s `access.spawn` list names the two agents it can call. Read [how agent calls work](architecture/agent-calls.md) alongside the file, then use the [configuration reference](reference/spec.md) to change the models and permissions.

## Where to go next

| To | Read |
|----|------|
| Work in Slack or GitHub, give agents tools, keep work going | [Guides](guides/index.md) |
| Run Humagen for a team | [Deploy](guides/deploy.md) |
| Manage the workspace from Claude Code or another AI tool | [Use with AI](ai/index.md) |
| Call Humagen from code | [Use the API](api/index.md) and the [API reference](api/reference/) |
| Change models, sign-in and limits | [Configuration](reference/spec.md) |

Every page is listed in the [documentation index](catalog.md).
