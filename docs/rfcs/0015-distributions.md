# Distributions: adapt Humagen without a fork

Status: steps 1 (public option types), 2 (the template) and 4 (the contract)
are built. Steps 3, 5 and 6 are proposed.

## Goal

An enterprise adapts Humagen to its own systems, and still takes every
release. It does so with a **distribution**: a small program in its own
repository that imports the `humagen` package, registers its own parts in Go,
and selects them in a spec file. The enterprise forks a template of that
program. It never forks Humagen.

```
the enterprise's repository (forked from the template)
├── main.go          humagen.Main(version, options...)
├── kinds/           the enterprise's own parts, one package each
├── humagen.yaml     the spec: selects each part by kind
├── policy.authz     who may do what
├── Dockerfile       the distribution's binary, plus the released console
└── go.mod           requires github.com/urmzd/humagen at one version

github.com/urmzd/humagen (required, never forked)
```

A fork is still possible: the repository is public under Apache 2.0. This RFC
makes it unnecessary for the cases an enterprise has.

## What exists

- **The seam.** `humagen.Main` runs the same command tree as the binary, with
  options a program passes (`humagen.go`). The package comment states the
  intent: "an import and a few options instead of a fork".
- **Slots.** `pkg/spec/system.go` names 13 slots. A spec file selects a kind
  in each. Nine of them reach the kind registry (`build` in
  `internal/app/config.go`): `blobs`, `bus`, `connectors`, `embedder`,
  `extensions`, `models`, `sandbox`, `speech` and `tools`. Four do not:
  `auth`, `stores`, `egress` and `deploy`.
- **Settings.** The spec holds sign-in, stores, models, tools, agents,
  surfaces and `branding` (name, logo, icons, palette and fonts in
  `pkg/spec/branding.go`). The policy language decides roles and permissions
  (`docs/reference/authorization.md`). `deploy` takes the image to run
  (`image` in `pkg/spec/system.go`), so a distribution's own image needs no
  code.
- **Release.** A release tags the Go module and pushes one image to the
  Artifact Registry the deploy pulls from (`.github/workflows/release.yml`).
  The repository is public. The module is at v0.217.0.

## What is missing

1. **Four options cannot be called from another module.** Their signatures
   name types under `internal/`, which Go refuses to import from outside the
   module:

   | Option | Type it needs |
   |---|---|
   | `WithToolProvider` | `internal/toolprovider.Provider`, `.Tool` |
   | `WithToolProviderStore` | `internal/toolprovider.Store` |
   | `WithCredentialResolver` | `internal/mcptools.Resolver`, whose method returns `mcptools.Secret` |
   | `WithPlatform` | `internal/platform.Config` |

   A program in another module that names one fails to build:

   ```
   main.go:8:2: use of internal package github.com/urmzd/humagen/internal/mcptools not allowed
   ```

   `WithConnector` takes `internal/platform.Peer`. A type in another module
   can satisfy that interface, but it cannot name it, and no document
   describes it.
2. **Nothing proves the seam from outside.** The repository has one `go.mod`.
   The only callers of `humagen.Main` are `cmd/humagenctl` and
   `scripts/screens/fixture-host`, both inside the module. A change that adds
   an internal type to an option passes every check today.
3. **The seam is partly undocumented.** `humagen.go` exports a constant for
   seven of the nine open slots: `embedder` and `connectors` work only as
   bare strings. The table in `docs/reference/spec.md#extending-it` lists
   five.
4. **A distribution cannot get the console.** The binary serves the console
   from a directory (`-web`, `HUMAGEN_WEB_DIR`). The `Dockerfile` builds
   `apps/console` and copies `apps/console/dist` into the image. No release publishes
   the built console where a distribution can fetch it, so a distribution
   must clone and build this repository.
5. **Sign-in is closed.** `newAuthn` in `internal/app/authn.go` is a switch
   over `dev`, `tailscale`, `oidc` and `mock`. An enterprise with SAML, mutual
   TLS or a header from its own proxy has no kind to register.
6. **An extension can only run.** `Extension` is `Run(ctx) error`. It cannot
   serve a route under the platform's sign-in, and it cannot add a page to
   the console.
7. **Nothing is promised.** No document says which packages a distribution
   may depend on, and no check finds a breaking change to them.

## Decision

### 1. Every public option takes public types

- `internal/toolprovider` moves to `pkg/toolprovider`, with its
  `toolprovidertest` suite. A distribution that keeps provider records in its
  own store runs that suite against it. About 45 files change one import.
- `Secret`, `Resolver` and `ResolverFunc` move from `internal/mcptools` to
  `pkg/secret`. `internal/mcptools` keeps them as aliases, so its other
  importers do not change.
- `humagen.go` gains `type Peer = platform.Peer`, and the constants
  `Embedder` and `Connectors`.
- `WithPlatform` leaves the `humagen` package. `platform.Config` names
  `internal/wire`, which only the seam may touch, so it cannot become public.
  `scripts/screens/fixture-host` sets `app.Options.Platform` directly. A seam
  a distribution needs later gets a named option.
- A test, `TestPublicFaceNamesNoInternalType`, reads the exported signatures
  of package `humagen` with `go/types`. It fails when one names a type that
  is declared under `internal/` and has no exported alias in `humagen`.

### 2. A template distribution, built from another module

`examples/distribution` is a complete distribution with its own `go.mod`:

```
examples/distribution/
├── go.mod           requires github.com/urmzd/humagen
├── main.go          humagen.Main with one option of each kind below
├── kinds/embedder   a registered `embedder` kind, with its strict block
├── kinds/tools      a registered `tools` kind
├── humagen.yaml     selects both kinds; sets `branding`
├── policy.authz
└── Dockerfile
```

- Its `go.mod` replaces Humagen with the repository root, so CI builds it
  against the commit under test (`make distribution`). CI then runs
  `config check -f humagen.yaml` with the built binary, checks that the stock
  binary refuses that spec, starts the template, and reads `/healthz`.
- The template is the compile contract. It fails when an option stops being
  callable from outside, which the in-module tests cannot see.
- `docs/guides/distribution.md` tells an enterprise how to start: copy the
  directory, set the module path and the Humagen version, add kinds.
- A copy drops the `replace` line and requires a release with `go get`. No
  release step edits the template: `sr` sets versions in package manifests,
  not in a `go.mod` requirement.

### 3. The console ships with each release

- The release publishes the image to a public registry under the release tag,
  beside the push to the deploy's registry. The template's `Dockerfile` copies
  the console directory out of that image at the version its `go.mod`
  requires. A distribution builds only its own Go program.
- The console build records the version it was built at. A server whose
  console is from another version refuses to start, and the error gives both
  versions. The API has one contract, so a console from another release is a
  fault, not a warning.
- A distribution changes how the console looks through `branding`. It does
  not rebuild the console.

### 4. Sign-in becomes an open slot

- A registered `auth` kind returns an `auth.Verifier`: given a request, it
  returns the caller's **verified claims** (subject, name, groups, and the
  tenant claim), or an error.
- The kind never returns roles. The platform builds the `Principal` from the
  claims, takes the tenant as it does for `oidc`, and applies the policy
  file. A caller in no mapped group holds no role. Default deny and
  "tenant comes from the Principal" stay the platform's, not the kind's.
- A kind that needs a sign-in flow also returns its routes, mounted under
  `/auth/<kind>/`.
- `humagen.go` gains the constant `Auth`.

### 5. Slots that stay closed

| Slot | Why it stays closed |
|---|---|
| `stores` | A run is accepted and its event is published in one transaction (the outbox, RFC 0006). State, the run ledger, the queue, the bus, the counters and the notices are on one Postgres database (`internal/platform/backends.go`). A registered `state.Store` alone would split them. A Postgres-compatible database already works through the `postgres` kind |
| `egress` | The gate is the only way out of a sandbox. Its settings are spec fields. A second implementation is a second place for the boundary to fail |
| `deploy` | A distribution deploys with its own tools, or with the built-in kinds and its own `image` |

### 6. An extension serves routes and pages

This is the largest step and the least certain. It may need its own RFC
before work starts.

- An `Extension` may also declare routes. Each route has a method, a path and
  **one permission**. The server mounts it at `/ext/<name>/` through the same
  wrapper as its own routes (`authed` in `internal/httpapi/server.go`), and
  the handler receives the `Principal`. A route with no permission stops the
  server at start.
- The policy language gains one resource per registered extension,
  `ext_<name>`. Today an unknown resource stops the server, so a policy file
  could not grant an extension's routes.
- Extension routes are outside `api/openapi.yaml`. The extension owns that
  contract. The metrics label is the route pattern.
- An extension reaches the platform's data through the public API with a
  machine credential, as `apps/slack` does. It gets no handle on the stores.
- `GET /api/extensions` lists each extension's pages: a title, a path and the
  permission that shows it. The console adds one route, `/x/<name>/...`, in
  `apps/console/src/route.ts`, one lazy page in `pages.ts`, and one sidebar
  group.
- A page is a sandboxed frame without `allow-same-origin`. The frame holds no
  credential. It asks the console by message, and the console calls only that
  extension's routes. The page is headed by one title through `Page`.

### 7. The contract

- `docs/reference/extending.md` names the **stable surface**: package
  `humagen`; the spec's documents at their `api_version`; the policy
  language; `api/openapi.yaml`; and the types a factory returns or an option
  takes (`blob.Store`, `knowledge.Embedder`, `knowledge.Provider`,
  `catalog.Crawler`, `catalog.Querier`, `speech.Transcriber`,
  `auth.Verifier`, `clients.Store`, `clients.Secrets`, `toolprovider.Store`,
  `secret.Resolver`). Other packages
  under `pkg/` can be imported and are not promised.
- `api/public-face.txt` records that surface, written from the code: each
  exported name of package `humagen`, and each type of this module a program
  must implement, fill or write. A test holds the record to the code. CI
  fails a pull request that removes a line from it, unless the pull request
  has a breaking title and adds to `docs/guides/upgrading.md`. This replaces
  the `apidiff` comparison first proposed here: the record needs no second
  checkout, and a reviewer reads the change in the pull request.
- Several of those types come from the Humagen SDK (`bus.Bus`, `native.ProviderFunc`,
  `runtime.Catalog`, `turn.Runtime`, `isolation.Leaser`). A distribution
  builds against the SDK version Humagen requires. An SDK release that
  breaks one of them is a breaking change to Humagen.
- While the module is at v0, a breaking change raises the minor version.

## Where it lands

| Piece | Where | New or changed |
|---|---|---|
| Public option types | `pkg/toolprovider`, `pkg/secret`, `humagen.go`, `options_test.go` | packages moved; `Peer`, `Embedder`, `Connectors` added; `WithPlatform` removed |
| Template | `examples/distribution`, `Makefile`, `.github/workflows/ci.yml`, `docs/guides/distribution.md` | new module, new CI job |
| Console delivery | `.github/workflows/release.yml`, `apps/console` build, `internal/httpapi/server.go` (`spa`) | public image; version check at start |
| Sign-in slot | `pkg/auth` (`Verifier`), `internal/app/authn.go`, `internal/httpapi`, `docs/reference/spec.md` | new interface; the switch's default reads the registry |
| Extension routes | `internal/app/config.go` (`Extension`), `internal/httpapi/server.go`, `pkg/authz` | optional routes; extension resources |
| Extension pages | `api/openapi.yaml` (`/api/extensions`), `apps/console/src/route.ts`, `pages.ts`, the sidebar | new route, page and manifest |
| Contract | `docs/reference/extending.md`, `api/public-face.txt`, `publicface_record_test.go`, `scripts/public-face-breaking.sh`, `.github/workflows/ci.yml` | new document, record, test and CI job |

## Sequence and acceptance

Each step ships on its own. Steps 1 to 3 make a distribution possible. Steps 4
to 6 make it enough for an enterprise.

| # | Step | Accepted when |
|---|---|---|
| 1 | Public option types | `TestPublicFaceNamesNoInternalType` passes. A program in another module calls every option in `humagen.go` and builds |
| 2 | Template | The CI job builds `examples/distribution`, checks its spec, starts it and reads `/healthz`. Adding an internal type to an option fails that job |
| 3 | Console delivery | The template's image is built without a checkout of Humagen and serves the console with the template's branding. A console from another version stops the start, and the error gives both versions |
| 4 | Contract | The `Public face` job fails a pull request that removes a line from `api/public-face.txt` without a breaking title and a note in the upgrading guide. `TestPublicFaceIsRecorded` fails when the record and the code differ |
| 5 | Sign-in slot | A registered `auth` kind signs a person in. A caller it verifies who is in no mapped group is refused on every route. A kind cannot set a role or a tenant the policy does not grant, and a test holds that |
| 6 | Extension routes and pages | An extension route refuses a caller without its permission and answers 404 for another tenant's object. A route with no permission stops the start. An extension page opens at its address, and a request from its frame to `/api/` carries no credential |

`docs/architecture/overview.md#status` gains a row as each step lands.

## Risks

- **A promise slows change.** The stable surface is small on purpose. A
  package joins it only when a slot or an option needs it.
- **The Humagen SDK is half the surface.** Its types cross the seam, and it has its own
  releases. The template catches a break at build, not before.
- **A registered sign-in kind is trusted code.** It can claim any subject and
  any group. The platform limits what a claim grants, not whether the claim
  is true. `docs/guides/distribution.md` says so.
- **Extension pages are a new boundary.** The frame's sandbox and the message
  bridge keep a person's session from an extension's script. A fault there
  exposes the whole API, so step 6 needs a security review of its own.
- **Old paths in the image.** The image keeps the console at a path with the
  product's old name (`legacy.WebDir`), which stored deployments depend on.
  The template takes that path as one build argument and does not spell it.

## Open questions

1. Does an extension need events in process, or is the event stream of the
   public API enough? This RFC assumes the API is enough.
2. Should the template live in this repository only, or also as a template
   repository an enterprise can fork with one click? This RFC assumes the
   directory, copied by hand.
