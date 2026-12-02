# Agent catalog and credits

Status: proposed. Nothing here is built.

This RFC replaces an earlier draft that described a hosted service with paid
listings. That service is not being built. Humagen is self-hosted open source,
and everything below runs inside one organization's own deployment. No money
moves through Humagen.

## Goal

A team in an organization builds an agent and publishes it to the
organization's catalog. Another team installs it into a project and runs it.
Each team spends from an allocation of credits that an admin sets, and the
organization sees which agents and which teams use its model spend.

## Context

- **Open source.** Public `urmzd/humagen` (Apache 2.0) is the whole platform:
  agents on any model, projects, roles, policies, budgets, a usage ledger in
  int64 micro-USD, evals, knowledge, the console and Slack.
- **One deployment per organization.** Each organization runs its own Humagen
  on its own infrastructure. Model calls are billed by the providers to the
  organization's own accounts.
- **What Humagen lacks today:** a way for one team to share an agent with
  other teams in the same deployment, an allocation that limits a team's spend
  across its projects, and a report of spend per published agent.

## Decision

Build it in three stages. Each stage is useful on its own.

| Stage | What people get | Prerequisites |
|-------|-----------------|---------------|
| **1. Catalog** | A team publishes an agent package to the deployment's catalog. Another team installs it into a project | Agent package format, eval suites as a publish gate |
| **2. Credits** | An admin allocates credits to teams. Runs spend from the allocation. The console shows spend per team and per published agent | Prices for every model in the catalog |
| **3. Sharing between deployments** | A team exports a package as a file. Another organization imports it into its own deployment | Stage 1, provenance checks on import |

## Agent packages

A package is what the catalog installs.

| Part | Content |
|------|---------|
| Definition | The agent spec Humagen already pins per run (instructions, model policy, tools, call policy) |
| Requirements | Tools and connectors it needs, each with the permission class it asks for |
| Evals | The suite a package must pass, run on publish and on every new version |
| Owner | The team that publishes and maintains it |
| Provenance | Publisher, version, digest. An install pins a version and never upgrades silently |

The format and the install command are part of Humagen. Nothing outside the
deployment is needed to publish or install a package.

## Credits

- **Allocated, not bought.** A credit is a unit of the organization's own
  model spend. An admin allocates credits to a team. Nobody pays Humagen, and
  credits are never bought, sold or paid out.
- **One ledger.** A credit is micro-USD, written to the usage ledger Humagen
  already keeps. A run's cost is its model usage at the catalog price, recorded
  so a report explains every charge.
- **Holds at admission.** Admission reserves an estimate against the team's
  allocation and settles the actual cost when the run ends. A run never starts
  on an empty allocation, and a long run stops at the limit the way budgets
  already stop runs.
- **Spend per published agent.** The console shows how much each published
  agent costs the teams that run it. The owner team sees usage of its agent
  across the organization, and an organization can use this report for its own
  internal cost allocation.

## Trust and safety

Running another team's agent with your project's data and tools is the main
risk.

- **Isolation.** Tools of an installed agent run in the sandbox the deployment
  chooses, with each person's own credential.
- **Consent per install.** Installing a package shows the tools, connectors and
  data it asks for. Granting them is explicit and revocable. A new version that
  asks for more is not adopted until the installing team agrees.
- **Review.** Every version passes its evals before it appears in the catalog.
  Admins can remove a package from the catalog.
- **Data boundaries.** The owner team never sees the installing team's runs,
  data or credentials, only usage totals and ratings.

## Alternatives

- **A hosted marketplace with paid listings.** Rejected. Humagen is
  self-hosted. There is no hosted service, and nothing is sold.
- **Projects copy agent definitions by hand.** Simple, but copies drift, carry
  no evals and show no usage. The catalog keeps one owner and one version
  history.
- **Budgets only, with no credits.** Budgets limit one project or one person.
  An allocation across all of a team's projects needs a unit above them.

## Changes

1. Agent package format and the `install` command, with eval gating.
2. The deployment catalog: publish, version, search, install counts.
3. Prices for every catalog model.
4. Credit allocations per team, holds and settlement on the usage ledger.
5. Spend per published agent in the console.
6. Package export and import between deployments.

## Open questions

- Whether an allocation belongs to a team, a project group or a role.
- Whether unspent credits carry over to the next period.
- How a package's requirements map to the tools and connectors another
  deployment has.
