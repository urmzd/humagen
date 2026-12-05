# Deployment checks

Select the checks that match the request. Use the documentation and templates
for the version that will run. Keep sample credentials and release examples
separate from the target's actual values.

## Sign-in, state and models

- **Local trial.** Use the supported loopback setup. Development auth treats
  every request as an admin. Use the release's shared-deployment auth method
  before exposing the console to other people.
- **Shared deployment.** For OIDC, verify the issuer, client ID, audience,
  client secret reference and browser-facing `public_url`. Check that the
  provider registered that URL plus `/auth/callback` and that the role
  policy grants access to the intended users. For the chart's private
  Tailscale setup, follow its proxy and loopback requirements.
  [Sign-in and deployment](https://docs.withhumagen.com/guides/deploy/#what-to-know-first) ·
  [Tailscale sign-in](https://docs.withhumagen.com/guides/deploy/#tailscale-sign-in)
- **Persistence.** Use Postgres for work that must survive a restart. Check
  where published files and their backups live. For multiple replicas,
  verify the target chart allows the topology and provides Postgres stores,
  a shared bus and shared blobs. Check worker requirements separately.
  [Stores and Helm](https://docs.withhumagen.com/guides/deploy/#kubernetes-with-helm)
- **Model access.** A running console may still lack a usable model. Check
  the workspace's provider and the agent's selected model. Check whether the
  target process can resolve its credential references. A container must use
  references available in that container. For Slack or GitHub, follow the
  connector guide for the chosen mode.
  [Configuration reference](https://docs.withhumagen.com/reference/spec/) ·
  [Integrations](https://docs.withhumagen.com/guides/integrations/)

## Preview and upgrade

- Record the current image or binary version, source revision, and planned
  version. Read the intervening release and upgrade notes. Check whether
  old and new processes can overlap, whether a migration needs an explicit
  step, and whether the prior binary can read the resulting data.
- For a one-host shared setup, start with the OIDC Compose example in
  `deploy/compose/config/humagen.yaml`. Check it with
  `humagen config check -f deploy/compose/config` and
  `docker compose --project-directory deploy/compose config --quiet`.
  The development overlay is for loopback only. Rendering a local spec
  can preserve development auth. Set OIDC and the intended listener before
  preparing the shared plan. A valid spec or manifest does not prove the
  identity provider, database or model endpoint can be reached.
- Preview the change through the target's usual workflow. In a source
  checkout, `make chart-check` exercises the Helm examples and validates
  their rendered Humagen specs. Validate the target's real values
  separately. Use rendered specs and redacted results for review.
- For a deployment driven by infrastructure code or GitOps, prepare the
  change there. For Flux, render the intended chart revision with the target
  HelmRelease's ordered values sources and inline overrides. Use inputs
  with credential references for review. A change to a watched ref can
  trigger reconciliation. Keep a plan-only change outside that ref.
- An image rollback alone may be unsafe after changes to stored data or
  access controls. Verify the recovery path against the release notes and
  backups before executing it.
  [Upgrade guide](https://docs.withhumagen.com/guides/upgrading/) ·
  [Versioned releases](https://github.com/urmzd/humagen/releases)

## Diagnose by what fails

| Observation | Next check |
| --- | --- |
| Process fails to start | Check the spec with the matching binary. Read a redacted startup error. Verify the mounts, listener and named credential references in the process environment. |
| Liveness passes and readiness fails | Check startup or drain status, database access and the event bus. The target version's probe configuration may use a pod-local listener. |
| Health checks pass and sign-in fails | Check the URL the browser actually uses, the callback and proxy path, and the user's role grants. |
| Sign-in works and a session cannot answer | Check the model provider, the agent's model and run status. For tool calls, check sandbox and tool permissions. |
| Sessions work and an integration fails | Check the selected connector mode, installation or connection state, permissions and the first relevant delivery error. |

Use `/healthz` for process liveness and `/readyz` for readiness on releases
that expose them. Use the authorized route and inspect the workload status
and recent errors. Check actual sign-in and a sample result separately.
Workers have no HTTP listener. Check their process and observable work.
[Probes](https://docs.withhumagen.com/guides/deploy/#probes-and-shutdown) ·
[Process roles](https://docs.withhumagen.com/guides/deploy/#process-roles)
