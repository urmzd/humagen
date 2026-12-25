# Team packages and credits

Status: proposed. Humagen's own agents are one list each workspace
chooses from ([built-in agents](../architecture/overview.md#built-in-agents)).
Publishing by a workspace's own teams, the spend report per package and
package export are not.

This RFC replaces an earlier draft that described a hosted service with paid
listings. That service is not being built. Humagen is self-hosted open source,
and everything below runs inside one workspace of an organization's own
deployment. No money moves through Humagen.

## Goal

A team in a workspace builds agents and publishes them as a package to the
workspace's agent store. An installer adds the package, and another team
enables its agents in its own project. Each team spends within the credits an
admin gives it, and the workspace sees which packages and which teams use its
model spend.

In this RFC a **team** is a project of kind `team`. A **package** holds one or
more agents, and its **owning project** is the team that publishes it. An
**installer** is anyone with `agents:write`, such as an admin or a manager.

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
- **What Humagen lacks today:** a way for a team to publish its own package to
  the store, and a report of what each package costs the teams that run it.

## Decision

Build it in three stages. Each stage is useful on its own.

| Stage | What people get | Prerequisites |
|-------|-----------------|---------------|
| **1. Team packages** | A team publishes a package to the workspace's agent store. An installer adds it, and other teams enable its agents in their projects | Eval suites as a publish gate |
| **2. Credits and the spend report** | An admin gives each team its credits. The console shows spend per team and per package | Model prices for every model a package's agents use |
| **3. Sharing between workspaces** | A team exports a package as a file. Another workspace, in the same deployment or another one, imports it | Stage 1, provenance checks on import |

## Team packages

A team package has the parts of a platform package, plus an owning project and
an eval gate. Unlike a platform package, it never upgrades on its own.

| Part | Content |
|------|---------|
| Definition | Each agent's spec, which Humagen already pins per run: `system_prompt`, `provider`, `model`, `fallbacks`, `tools` and `access.spawn` |
| Grants | Tools, connectors and tool servers it needs, shown on the package card before install as they are today |
| Evals | The suite a package must pass, run on publish and on every new version |
| Owning project | The team that publishes and maintains it |
| Provenance | Publisher and version, a SHA-256 hash of the specifications. An install stays at its version until an installer upgrades it |

Nothing outside the workspace is needed to publish or install a team package.

## Credits

- **Credits are spend limits.** A team's credits are the `spend_limit` of a
  policy on its team, per day or per month. The limit already covers
  every project below the team, so credits add no new unit and no new ledger.
- **Allocated, not bought.** An admin sets them from the organization's own
  model spend. Nobody pays Humagen, and credits are never bought, sold or paid
  out.
- **Spend per package.** The console shows how much each package costs the
  teams that run it, from the usage ledger Humagen already keeps. The
  organization can use this report for its own internal cost allocation.

## Trust and safety

Running another team's agent with your project's data and tools is the main
risk.

- **Isolation.** Tools of an installed agent run in the sandbox the deployment
  chooses, with the credential scope its tool provider has.
- **Consent per install.** The package card shows what installing grants.
  Granting it is explicit and revocable. A new version that asks for more is
  not adopted until an installer agrees.
- **Review.** Every version passes its evals before it appears in the store.
  Admins can remove a team package from the store.
- **Data boundaries.** Publishing a package gives the owning project no access
  to other teams' runs, data or credentials. The spend report shows the owning
  project its package's spend per project. A project its members may not read
  appears as one row with no name. This relaxes today's rule, which hides the
  usage of a project the reader may not read, to totals only. People who also
  hold a role in another team's project keep the access that role gives.

## Alternatives

- **A hosted marketplace with paid listings.** Rejected. Humagen is
  self-hosted. There is no hosted service, and nothing is sold.
- **Projects copy agent definitions by hand.** Simple, but copies drift, carry
  no evals and show no usage. A team package keeps one owner and one version
  history.
- **A separate credit balance.** Rejected. A policy on a team already
  limits spend for the team and the projects below it.
- **One store for the whole deployment.** Rejected. It would cross workspace
  isolation. Sharing between workspaces goes through export and import.

## Changes

1. Publish from a team to the workspace's agent store, with eval gating and
   an owning project.
2. Team packages stay at their version until an installer upgrades them.
3. Model prices for every model a package's agents use.
4. Spend per team and per package in the console, with unreadable projects
   as one row with no name.
5. Package export and import between workspaces.

## Open questions

- Who in a team may publish: any of its owners, or only people an admin names.
- Whether removing a team package from the store also retires its installed
  copies, or only stops new installs.
- How a package's grants map to the tools and connectors another workspace has,
  and how a named model policy or call policy resolves there.
