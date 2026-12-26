# Build a distribution

A **distribution** is a program of your own that runs Humagen with parts you
add. It imports the `humagen` package, registers each part in Go, and a spec
file selects each part by its kind. You keep your code in your repository and
take every Humagen release. You do not fork Humagen.

```
your repository
├── main.go          humagen.Main(version, options...)
├── kinds/           your parts, one package each
├── humagen.yaml     the spec: selects each part by kind
└── go.mod           requires github.com/urmzd/humagen at one version
```

Most changes need no Go. A spec file sets sign-in, stores, models, MCP tools,
agents, surfaces and branding ([configuration](../reference/spec.md)). Write a
distribution when you need a part the file cannot name: a model provider, an
embedder, a tool, a connector, a blob store or a sandbox of your own.

## Start one

[`examples/distribution`](https://github.com/urmzd/humagen/tree/main/examples/distribution)
is a complete distribution with two parts: an embedder and a tool. Start from
a copy of it.

1. Copy `examples/distribution` to a new repository.
2. Set your module path: `go mod edit -module example.com/acme/workspace`.
   Change the two import paths in `main.go` to match.
3. Drop the line that points at the Humagen checkout:
   `go mod edit -dropreplace github.com/urmzd/humagen`.
4. Require a release: `go get github.com/urmzd/humagen@latest`, then
   `go mod tidy`. Use a release that holds `examples/distribution`.
5. Build it: `go build -o workspace .`
6. Check the spec: `./workspace config check -f humagen.yaml`.
7. Start it: `./workspace start -f humagen.yaml`.

The program has the same commands as `humagenctl`
([commands](../reference/cli.md)): `start`, `serve`, `worker`, `config`,
`deploy` and the rest.

## Add a part

A part is a **kind** in a **slot**. Register it in `main.go`:

```go
humagen.WithKind(humagen.Embedder, embedder.Kind, embedder.New)
```

Select it in the spec:

```yaml
knowledge:
  embedder: {kind: trigram, trigram: {dimensions: 128}}
```

- The function you register is a `humagen.Factory`. It receives its block of
  the spec as JSON.
- Decode the block strictly. An unknown field must be an error, as it is for
  a built-in kind. `kinds/embedder` in the template shows how.
- Return the type the slot takes. The table in
  [Extending it](../reference/spec.md#extending-it) lists each slot and its
  type.
- A kind the spec selects but the program did not register stops the start,
  and the error lists the kinds the program has.

Other parts are options, not kinds:

| Option | What it adds |
|---|---|
| `WithModelProvider`, `WithOpenAICompatible` | A model provider a spec names |
| `WithTools`, `WithToolSource` | Tools for every turn, or chosen for each turn |
| `WithToolProvider`, `WithToolProviderStore` | An MCP server and the tools accepted from it; where those records are kept |
| `WithCredentialResolver` | How a tool provider's credential reference is read |
| `WithSourceProvider` | A knowledge source importer |
| `WithConnector` | A surface of your own, as a `humagen.Peer` |
| `WithBlobStore`, `WithStore` | Where published files, client records and client secrets are kept |
| `WithRuntime` | Your own turn in place of the native one |

Every option takes types your module can import. A test in Humagen,
`TestPublicFaceNamesNoInternalType`, fails when one does not.

## The console

The program serves the console from a directory: `-web <dir>`, or
`HUMAGEN_WEB_DIR`. The Go module
does not carry the built console. The release image holds it at
`/usr/share/humagen/web`. You can also build it from a Humagen checkout at the
version your `go.mod` requires:

```sh
pnpm install && pnpm --filter @humagen/console build   # writes apps/console/dist
```

Use a console from the same version as the module. The API has one contract,
and a console from another release can call routes your program does not
have.

Change how the console looks with `branding` in the spec: the name, logo,
icons, palette and fonts. Do not rebuild the console for that. To ship your
own icons, copy a directory of them into your image beside the spec and name
it in `branding.icons` ([file names](../reference/spec.md#branding)).

## Stay current

- Take a release with `go get github.com/urmzd/humagen@<version>`, then
  `go mod tidy`, then rebuild the console at that version.
- Read [upgrading](upgrading.md) before each release you take.
- Humagen builds on the Humagen SDK (`github.com/urmzd/humagen-sdk`), and several slot types
  come from the Humagen SDK. Your program builds against the SDK version Humagen
  requires. Do not require another.
- For local work, [the Tilt extension](develop.md) runs your program and your
  spec with hot reload.

## What Humagen checks

The `Distribution` job in CI runs `make distribution` on every change:

1. It vets, tests and builds the template from its own module.
2. It checks the template's spec with the binary it built.
3. It checks that the stock `humagenctl` binary refuses that spec.
4. It starts the template and reads `/healthz` and the spec's agent.

The template can import nothing under `internal/`, so a change that makes an
option unusable from your module fails that job.

## Limits

- Sign-in, stores, egress and deploy are built in. A distribution cannot
  register a kind for them. [RFC 0015](../rfcs/0015-distributions.md) gives
  the reason for each, and proposes sign-in as an open slot.
- An extension (`system.extensions[]`) runs beside the server. It cannot add
  a route or a console page yet.
- Humagen is at version 0. A release can change a package you import. The
  `humagen` package and the spec are the parts meant for you; RFC 0015
  proposes a stated stable surface.
