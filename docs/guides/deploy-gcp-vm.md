# Private Google Cloud VM

Use this guide for a single private VM with Tailscale, Docker Compose, and Vertex AI. For local installs, Kubernetes, and other setups, see [Deployment](deploy.md).

One private VM per team on Google Cloud, reachable only over Tailscale. Docker Compose runs Humagen, Postgres and Caddy. People sign in with Google through OpenID Connect (OIDC). Tailscale limits who can reach the address. Gemini answers through Vertex AI with the VM's service account, so there is no model key to keep. Terraform describes all of it and GitHub Actions applies it.

**Models do not answer with these files alone.** With OIDC sign-in, Humagen sends no model request without a [model data guard](model-data-guard.md). The server starts and people sign in. Each agent run then fails with `model: data guard is not configured`. The guard guide covers Kubernetes only, and this layout does not include a guard. For a team that needs answers today, use [Kubernetes with Helm](deploy.md#kubernetes-with-helm) and turn on the guard.

This reference layout assumes you manage your own Google Cloud project, tailnet, and Terraform repository.

## Prerequisites

- A Google Cloud project with billing, and the Compute Engine, Vertex AI, Artifact Registry, Secret Manager and Cloud DNS APIs turned on.
- A Tailscale tailnet, and a reusable, tagged auth key stored in Secret Manager. It is added by hand, so it never enters Terraform state.
- A domain, or a subdomain you can delegate to a Cloud DNS zone, for the console's address and its certificate.
- A Google OAuth client of type web application, with the redirect URI `https://humagen.example.com/auth/callback`. Set its audience to internal, so only your organization can sign in.
- A GitHub repository for the Terraform, with Actions turned on.
- Terraform and `gcloud` on your machine, once, to create the state bucket and CI's identity.

The reference VM uses an `e2-medium` (2 vCPU, 4 GB) with 4 GB of swap. Size the VM for your workload.

## Architecture

People on the tailnet reach Caddy on the VM. Caddy ends TLS and proxies to Humagen on loopback. Humagen signs each person in with Google. The VM has no public address: everything it calls goes out through Cloud NAT.

### Your tailnet

- People's laptops and phones
- `https://humagen.example.com` resolves to the VM's tailnet address

### One GCE VM, no public IP

- Caddy: TLS with a certificate by DNS-01
- Humagen on `127.0.0.1:8080`
- Postgres 17 on `127.0.0.1:5432`
- `humagen-watch`: re-runs the startup script when Terraform changes it

### Outbound through Cloud NAT

- Vertex AI: Gemini and embeddings, with the VM's service account
- Artifact Registry: the Humagen and Caddy images
- Secret Manager: the Tailscale auth key and the OAuth client secret
- Cloud DNS: the tailnet address and the ACME challenge
- Google: OIDC sign-in

### GitHub Actions

- Terraform plan on pull requests, apply on main, through Workload Identity Federation
- Builds the images and pushes them to Artifact Registry

## 1. A private network and VM { #network }

Create a VPC whose firewall admits nothing but IAP SSH (`35.235.240.0/20` on port 22). Tailscale connects outbound, so it needs no inbound rule. Add a Cloud Router with Cloud NAT so the VM can reach Google APIs, Tailscale and the package mirrors.

Give the VM no access config, so it has no public address, and its own service account with only what it uses: `roles/aiplatform.user` for Vertex AI, `roles/logging.logWriter`, `roles/artifactregistry.reader` on the image repository, access to the secrets for the Tailscale key and the OAuth client secret, and `roles/dns.admin` on its own zone.

The startup script installs Docker and Tailscale, joins the tailnet once with the key from Secret Manager, writes the VM's tailnet address into the zone's A record, makes a database password that never leaves the VM, reads the OAuth client secret from Secret Manager into `.env`, writes the files below and starts the stack. The name resolves for anyone, but only tailnet members can reach the address.

## 2. Humagen, Postgres and Caddy in Compose { #compose }

Humagen uses the host network and binds to loopback. Postgres publishes its port only on loopback. Caddy accepts tailnet traffic. Before starting Compose, set `HUMAGEN_VERSION`, `POSTGRES_PASSWORD`, `HUMAGEN_POSTGRES_URL` and `HUMAGEN_OIDC_CLIENT_SECRET` in the VM’s `.env`. The database URL uses user and database `humagen` at `127.0.0.1:5432` with that password.

**compose.yaml**

```yaml
services:
  humagen:
    image: ghcr.io/urmzd/humagen:${HUMAGEN_VERSION:?set a release tag}
    network_mode: host
    command: serve -f /etc/humagen -addr 127.0.0.1:8080 -web /usr/share/humagen/web
    env_file: .env             # HUMAGEN_POSTGRES_URL and HUMAGEN_OIDC_CLIENT_SECRET
    volumes:
      - humagen-data:/var/lib/humagen
      - ./config:/etc/humagen:ro
    depends_on:
      postgres: {condition: service_healthy}

  postgres:
    image: postgres:17-alpine
    ports: ["127.0.0.1:5432:5432"]
    environment:
      POSTGRES_USER: humagen
      POSTGRES_DB: humagen
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?set a database password}
    volumes: [postgres-data:/var/lib/postgresql/data]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U humagen -d humagen"]

  caddy:
    image: REGION-docker.pkg.dev/YOUR_PROJECT/humagen/caddy:TAG
    network_mode: host
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro

volumes:
  humagen-data:
  postgres-data:
```

The image paths keep their original names (`/etc/humagen`, `/var/lib/humagen`) so older volumes and specs keep working.

## 3. The spec { #spec }

One file holds two documents. The `System` document says how Humagen runs: sign-in, stores, files, knowledge, sandbox. The `Platform` document says what the workspace offers: models and agents. Secrets are references such as `env:HUMAGEN_POSTGRES_URL`, never values.

**config/humagen.yaml**

```yaml
api_version: humagen/v1
kind: System
metadata:
  name: humagen
spec:
  server:
    public_url: https://humagen.example.com
  auth:
    kind: oidc
    oidc:
      issuer: https://accounts.google.com
      client_id: YOUR_CLIENT_ID
      client_secret: {ref: env:HUMAGEN_OIDC_CLIENT_SECRET}
      audience: YOUR_CLIENT_ID
    tenant: {fixed: default}
    policy_file: /etc/humagen/policy.authz
  stores:
    kind: postgres
    postgres: {url: {ref: env:HUMAGEN_POSTGRES_URL}}
  bus:
    kind: postgres
  blobs:
    kind: disk
  sandbox:
    kind: unisolated           # no Docker socket in the container
---
api_version: humagen/v1
kind: Platform
metadata:
  name: default
spec:
  models:
    - name: gemini
      kind: google
      google:
        vertex: {project: YOUR_PROJECT, location: global}
  agents:
    - spec:
        name: assistant
        provider: gemini
        model: YOUR_VERTEX_GEMINI_MODEL
        system_prompt: You are a helpful assistant. Answer plainly.
```

Run `humagenctl config check -f config/humagen.yaml` before you ship a change. It does not resolve references or read the files a spec names, so an unset variable shows only at start.

## 4. Sign in with Google { #sign-in }

Humagen runs the OIDC sign-in itself. Put the client ID in `config/humagen.yaml` and the client secret in `.env`. Caddy needs the certificate and the proxy only.

**Caddyfile**

```caddy
humagen.example.com {
	tls {
		dns googleclouddns {
			gcp_project YOUR_PROJECT
		}
	}

	reverse_proxy 127.0.0.1:8080
}
```

Caddy gets its certificate from Let's Encrypt with a DNS-01 challenge on Cloud DNS, so the VM never needs to be reachable from the internet. Build it with `xcaddy` and the `caddy-dns/googleclouddns` module.

A new sign-in has no role. A policy grants roles only to Humagen's own person IDs under OIDC. It cannot grant them to email addresses, domains, groups or Google account IDs: the server refuses to start. Start with a policy that grants nothing:

**config/policy.authz**

```text
role viewer { allow read on * }
role operator extends viewer {
  allow write on runs, schedules, alerts, evals, artifacts, projects, speech
}
role manager extends operator {
  allow write on agents, knowledge
  allow import on knowledge
}
role admin { allow * on * }
```

Make the first admin:

1. Start the stack.
2. Sign in at `https://humagen.example.com`.
3. Open `https://humagen.example.com/api/v1/me` and copy the `person:` subject.
4. Add `grant admin to subject "person:..."` to `config/policy.authz`, with the subject you copied.
5. Restart Humagen.

The admin then gives everyone else a role under People. See [Roles given in the console](../reference/authorization.md#roles-given-in-the-console).

## 5. Models on Vertex AI { #models }

A model of `kind: google` with a `vertex` block calls Gemini through Vertex AI with Application Default Credentials: on the VM, its service account. There is no API key to store or rotate, and calls are billed to the project.

Choose a Gemini model and location supported by Vertex AI for your project. Agents can still name other providers in the same `Platform` document, with their keys as `env:` references.

## 6. Knowledge search { #knowledge }

The spec above names no embedder, so knowledge search is lexical. With OIDC sign-in, every embedder also needs the [model data guard](model-data-guard.md). The server does not start when the spec names an embedder and no guard is configured.

## 7. CI applies Terraform and builds the images { #ci }

GitHub Actions reaches Google Cloud through Workload Identity Federation, with no service account keys. Pull requests run `terraform plan` as a read-only account and post the plan as a comment. A merge to main runs `terraform apply` in a protected `production` environment.

Pin a [published Humagen image](install.md#one-server-docker-compose). If the VM needs images from a private registry, copy that tag to Artifact Registry. Build and publish the custom Caddy image there.

On the VM, `humagen-watch`, a systemd service, waits on the instance's `startup-script` metadata. When an apply changes it, the service re-runs the script, which writes the new config, retries `docker compose pull` for up to 30 minutes until the new images exist, and restarts the stack. Upgrading is a one-line change to the pinned release. No SSH needed.

## 8. Check that it works { #verify }

`/healthz` answers `ok`. Open the console at your domain from a tailnet device and sign in with Google.

**Shell**

```sh
# From a laptop on the tailnet
curl -fsS https://humagen.example.com/healthz     # ok

# On the VM, over IAP SSH
gcloud compute ssh humagen --zone ZONE --tunnel-through-iap -- \
  'sudo docker compose -f /opt/humagen/compose.yaml ps; curl -fsS http://127.0.0.1:8080/healthz'

# Follow a rollout
gcloud compute ssh humagen --zone ZONE --tunnel-through-iap -- \
  sudo journalctl -u humagen-watch -f
```

First boot waits for the configured images to become available. Its log is `/var/log/humagen-startup.log` on the VM.

## Know before you deploy { #limits }

- This layout uses a single VM. For replicas or separate workers, see [Kubernetes with Helm](deploy.md#kubernetes-with-helm).
- Sessions are kept in the state store. With in-memory state, a restart signs everyone out.
- The Compose example uses `sandbox.kind: unisolated`. File tools and stdio MCP servers run in the Humagen container, and the shell tool is refused. See [Choosing a sandbox](deploy.md#upgrading-choose-a-sandbox).
- Agent runs need a [model data guard](model-data-guard.md), which this layout does not include.
- Google sign-in applies to the web console. See the [Slack guide](slack.md) for its own authentication and setup.

## Other deployment options { #alternatives }

Return to [Deployment](deploy.md) to compare local, Compose, Helm, Flux, and spec-driven deployments.
