# Team packages and credits

Status: proposed. The agent store and its platform packages are built
([platform agent packages](../architecture/overview.md#platform-agent-packages)).
Publishing by a workspace's own teams, the spend report per published agent and
package export are not.

This RFC replaces an earlier draft that described a hosted service with paid
listings. That service is not being built. Humagen is self-hosted open source,
and everything below runs inside one workspace of an organization's own
deployment. No money moves through Humagen.

## Goal

A team in a workspace builds an agent and publishes it to the workspace's agent
store. Another team installs it into its project and runs it. Each team spends
within the credits an admin gives it, and the workspace sees which published
agents and which teams use its model spend.

## Context

- **Open source.** Public `urmzd/humagen` (Apache 2.0) is the whole platform:
  agents on any model, projects, roles, policies, a usage ledger in int64
  micro-USD, evals, knowledge, the console and Slack.
- **One deployment, many workspaces.** An organization runs Humagen on its own
  infrastructure. A deployment holds one or more workspaces, and each workspace
  is isolated from the others. Model calls are billed by the providers to the
  organization's own accounts.
- **The agent store exists.** The platform ships its agents as versioned
  packages, such as `humagen/core` and `humagen/review`. A package's version is
  a SHA-256 hash of its specifications. `GET /api/store/packages` lists the
  packages, each package card shows what installing grants, and
  `POST /api/store/packages/{name}/install` installs one.
- **Spend limits exist.** A policy on a project sets a `spend_limit` per day or
  per month, and it applies to that project and every project below it. A team
  is a project kind.
- **What Humagen lacks today:** a way for a team to publish its own agent to
  the store, and a report of what each published agent costs the teams that
  run it.

## Decision

Build it in three stages. Each stage is useful on its own.

| Stage | What people get | Prerequisites |
|-------|-----------------|---------------|
| **1. Team packages** | A team publishes an agent from its project to the workspace's agent store. Another team installs it into its project | Eval suites as a publish gate |
| **2. Credits and the spend report** | An admin gives each team its credits. The console shows spend per team and per published agent | Model prices for every model a published agent uses |
| **3. Sharing between workspaces** | A team exports a package as a file. Another workspace, in the same deployment or another one, imports it | Stage 1, provenance checks on import |

## Team packages

A team package has the same parts as a platform package, plus an owner and an
eval gate.

| Part | Content |
|------|---------|
| Definition | The agent spec Humagen already pins per run (instructions, model policy, tools, call policy) |
| Grants | Tools, connectors and tool servers it needs, shown on the package card before install as they are today |
| Evals | The suite a package must pass, run on publish and on every new version |
| Owner | The team project that publishes and maintains it |
| Provenance | Publisher, version and digest. An install pins a version and never upgrades silently |

Nothing outside the workspace is needed to publish or install a team package.

## Credits

- **Credits are spend limits.** A team's credits are the `spend_limit` of a
  policy on its team project, per day or per month. The limit already covers
  every project below the team, so credits add no new unit and no new ledger.
- **Allocated, not bought.** An admin sets them from the organization's own
  model spend. Nobody pays Humagen, and credits are never bought, sold or paid
  out.
- **Spend per published agent.** The console shows how much each published
  agent costs the teams that run it, from the usage ledger Humagen already
  keeps. The owner team sees usage of its agent across the workspace, and the
  organization can use this report for its own internal cost allocation.

## Trust and safety

Running another team's agent with your project's data and tools is the main
risk.

- **Isolation.** Tools of an installed agent run in the sandbox the deployment
  chooses, with the credential scope each tool declares.
- **Consent per install.** The package card shows what installing grants.
  Granting it is explicit and revocable. A new version that asks for more is
  not adopted until the installing team agrees.
- **Review.** Every version passes its evals before it appears in the store.
  Admins can remove a team package from the store.
- **Data boundaries.** Publishing an agent gives the owner team no access to
  the installing team's runs, data or credentials. The spend report shows the
  owner team usage totals only. People who also hold a role in the installing
  project keep the access that role gives.

## Alternatives

- **A hosted marketplace with paid listings.** Rejected. Humagen is
  self-hosted. There is no hosted service, and nothing is sold.
- **Projects copy agent definitions by hand.** Simple, but copies drift, carry
  no evals and show no usage. A team package keeps one owner and one version
  history.
- **A separate credit balance.** Rejected. A policy on a team project already
  limits spend for the team and the projects below it.
- **One store for the whole deployment.** Rejected. It would cross workspace
  isolation. Sharing between workspaces goes through export and import.

## Changes

1. Publish from a team project to the workspace's agent store, with eval
   gating and an owner.
2. Model prices for every model a published agent uses.
3. Spend per team and per published agent in the console.
4. Package export and import between workspaces.

## Open questions

- Who may publish: any project owner, or only owners of a team project.
- Whether removing a team package from the store also retires its installed
  copies, or only stops new installs.
- How a package's grants map to the tools and connectors another workspace has.
