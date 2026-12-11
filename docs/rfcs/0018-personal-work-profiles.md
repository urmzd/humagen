# Personal work profiles

Status: proposed. The built-in agent and skill changes ship separately from
profile import, environment composition and setup execution.

## Goal

A person can teach Humagen how they work and carry those choices into a new
private session. A company controls what a run can access and execute. A team's
approved environment is useful even when a person has shared no history.

```text
Organization policy → project restrictions → run ceiling
Reviewed environment → image and setup digest → isolated run
Person's choices → preferences and skill pins → private root
```

## Evidence and shipped defaults

AgentSpec 0.17.0 enumerated and scanned 1,141 local sessions without reaching
its search limit. A local scan of 1,955 Codex files, including 1,801 compressed
files, found 923 additional session IDs with user messages. The archive pass
read text messages and kept one record per session ID. AgentSpec supplied
bounded user-message excerpts for the other tools.

The design cohort covers 476 sessions whose working directory or retained
messages mention Humagen, Dotfiles or AgentSpec. To reduce imported history
and mirrors, the sample excludes recognizable instruction blocks, approval
review transcripts, agent handoffs and messages outside 12 to 2,500
characters. It deduplicates sessions with the same normalized first three
retained messages. The following counts are keyword matches per session.
A session can count in multiple rows. They show where to look and do not
measure task success or how many people want a feature.

| Theme | Sessions | Design response |
|---|---:|---|
| Delivery | 148 | Carry authorized work through the requested endpoint. Use `/write-handoff` when a person needs to resume it. |
| Governance | 135 | Keep permissions in the host. Require explicit scope for new access. |
| Verification | 105 | Use `/verify-work` to report what was observed at the selected revision or destination. |
| Continuity | 54 | Use `/recover-context` to find the person's decision and recheck current state. |
| Personalization | 25 | Let a person review and select how they work. Keep those choices scoped. |
| Brevity | 21 | Lead with the result and expand on request. |

The audit covers local sources, with partial protection against forwarded
messages. It excludes web chat history and image content. The repository
contains aggregate evidence and generalized workflows. Raw traces stayed
local during the audit.

Humagen remains the entry agent and the approval agent retains its policy
role. The Core and Review packages already supply specialist roles. The entry
agent carries scope and decisions forward, continues authorized work and
protects private context. The writer checks the saved artifact. The analyst
names denominators and evidence gaps. The reviewer ties claims to the reviewed
commit. The three workflow skills publish in the existing workspace library
and use the selected agent's current capabilities. Workspaces with a full
library can use their existing skills.

## What Dotfiles contributes

| Dotfiles concept | Humagen application |
|---|---|
| Catalog and selectable packs | Offer named environment and skill bundles. A person can decline an optional offer. |
| Plan before apply | Show selected files, skill revisions, image, setup digest, requested grants and policy refusals before activation. |
| Once and on-change hooks | Build verified setup output by digest. Reuse it when the inputs match. Retry failed builds and preserve the last approved revision. |
| Machine and pack layers | Apply organization policy and project restrictions before a person's permitted choices. |
| Managed files and backups | Version every approved manifest and allow authorized rollback to a still-approved revision. |

The portable input is a bounded manifest. Import selected language, response
detail, verification preferences and AgentSpec skill sources from a local
review step. Resolve referenced skill content to a digest at admission. Keep
the source and revision visible to its owner. Apply repository scope rules
from [RFC 0014](0014-repository-instructions-and-skills.md). A personal
skill can narrow behavior inside existing grants. The library enforces its
scope and ownership.

Dotfiles can run programs during rendering and apply. Humagen's importer
parses the manifest as data. It accepts declared files and choices in a
bounded schema. Template expressions, hooks, host mounts, shell startup
files, arbitrary environment variables and credential values are outside
that schema. Organization package publishers may propose executable setup
through the reviewed environment path below.

## Authority and privacy

| Owner | Decisions |
|---|---|
| Organization or workspace admin | Approved publishers, model providers, tools, registries, images, egress, retention and spend. |
| Project owner | Approved environment revision, repository, narrower tool grants and project data policy. |
| Person | Preferred language, response format, approved skills, private notes and environment choice within policy. |
| Run host | Check principal and actor, intersect effective grants, pin versions, enforce current policy on every use and audit the decision. |

Start with opt-in private profiles keyed by tenant and actor. Reuse
`pkg/prefs` for explicit preferences and `pkg/runctx` for binding context.
Only an eligible private root receives the profile. A shared thread, called
run, schedule or unmapped actor gets the project defaults. Carry the
existing private-context restrictions through prompt assembly, caching,
replay, tool arguments, artifact publication and sharing. Pin references
and digests. Keep private values out of audit records.

Trace analysis runs locally and suggests short preferences for the owner
to accept, edit or discard. For example, a person can approve “Open the
artifact and report the check before calling it done.” Source snippets
stay local. Conversation evidence stays in its authorized scope. A person
can see, edit, disable and delete approved preferences. Restart and replay
must respect current revocation and the workspace's retention rules.

An administrator may distribute a shared profile with their own reviewed
instructions. Sharing requires a distinct publish action with permission
and a preview of the exact public content. A personal profile revision is
never a shared profile revision.

## Sandbox setup

Extend [RFC 0013](0013-reusable-environments.md) using the existing sandbox
image review and SDK isolation paths. An administrator approves a
repository publisher, immutable setup revision, base image digest, resolved
dependency pins and build network policy. Show that plan before building.
Run setup in a disposable, least-privileged build environment with no
personal credentials, runtime connector grants, project files or access to
the host socket. Check resulting files and publish an approved image digest
through the existing image approval path. A failed build publishes nothing.

The cache key includes tenant or approved sharing scope, platform, base
image, setup tree, dependency pins and build policy. Keep a last successful
revision for rollback under current policy. An ordinary run mounts only its
approved project and conversation files, with a fresh lease and credentials
resolved at the authorized tool boundary. A preference cannot trigger
installation, grant egress or widen filesystem access. Revocation prevents
new leases and invalidates affected cached build approvals.

## First release and acceptance

1. Write a small manifest for response style, verification choices and
   approved skill pins. Import it through a local preview and explicit save.
   Demonstrate the same person's preferences across two private sessions.
2. Add one workspace-owned environment bundle with an approved image and
   a concrete dependency setup. Show its resolved plan and reuse the built
   revision in two fresh isolated runs.
3. Test different people, tenants, called runs and shared threads against
   the same profile ID. Prove they cannot load the person's private context.
   Repeat after revoke, share, retry and restart.
4. Test a pack requesting excess tools or egress, revoked image selection,
   failed setup, hostile manifest content and a cache under changed policy.
   Require an audited refusal before use.
5. Compare repeated work with and without an approved profile. Measure
   clarification turns and verified task completion. Inspect whether the
   output follows the chosen preferences and respects policy in both runs.
