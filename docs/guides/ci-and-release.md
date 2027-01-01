# CI and release

Two main workflows check and ship Humagen: CI (`.github/workflows/ci.yml`) on
every pull request and push to main, and Release
(`.github/workflows/release.yml`) on every push to main.

## The Go tests

The Go tests run with `-race` against a pgvector Postgres, in three shards
that run at the same time. Each shard has its own runner and its own
Postgres.

| Shard | Packages |
|-------|----------|
| `Test (platform)` | `internal/platform` |
| `Test (httpapi)` | `internal/httpapi` |
| `Test (rest)` | Every other package that `go list ./...` finds |

A new package goes into `rest` with no change to the workflow. A package
gets 20 minutes (`-timeout 20m`).

The job named **Test** needs the three shards and is the one check to read.
It fails when:

1. A shard did not pass.
2. A package from `go list ./...` ran in no shard, or in more than one.
3. A Postgres suite skipped in any shard. A suite skips when its variable
   (`HUMAGEN_POSTGRES_TEST_URL`, `HUMAGEN_RUNS_POSTGRES_TEST_URL`) is unset, so a
   renamed variable would otherwise pass in silence.

Test also records the tree the run checked out as the `tested-tree`
artifact. On a pull request that tree is the head merged into the base.

## Release

```
push to main
  -> tested: a successful CI run on this exact tree?
       yes -> release
       no  -> ci (the whole CI, again) -> release
  -> release: urmzd/sr tags the version and creates a draft GitHub release
  -> image: build once, push to ghcr.io/urmzd/humagen
       -> chart: package deploy/helm/humagen at the version, push to oci://ghcr.io/urmzd/charts
  -> binaries: upload the archives, installer and checksums, then publish the draft
  -> browser: build, smoke-test and push the browser worker
  -> verify-guard: check recall and mutual TLS
       -> publish-guard: publish the tested image
  -> slack-bundle: build the Slack app bundle from the tag
       -> npm: publish it as humagen-slack (npm trusted publishing)
```

**The rule: a tree is never tagged before CI has passed on that tree.**
The `tested` job compares the tree of the pushed commit
(`git rev-parse HEAD^{tree}`) with the `tested-tree` of successful CI runs
on:

1. The pushed commit itself, from a push or a manual run.
2. The head of the pull request that the pushed commit merged.

A match skips the second CI run. A pull request run matches only when main
did not move between that run and the merge. If main moved, for example by
another merge or a release commit, the trees differ and CI runs again
before the tag. To skip the second run, update the branch with main and let
its CI pass before you merge. If the lookup fails, CI runs.

## The release image

When sr cuts a release, the Image job builds the image from the release tag
for linux/amd64 and linux/arm64, and pushes it to GHCR:

```
ghcr.io/urmzd/humagen:<X.Y.Z>
ghcr.io/urmzd/humagen:<vX.Y.Z>
ghcr.io/urmzd/humagen:latest
```

It builds with buildx and the GitHub Actions cache, and passes
`VERSION=<tag>` and `COMMIT=<SHA>`. A version tag is written once. If a
re-run finds `vX.Y.Z`, it points the other two tags at that image and builds
nothing. The job fails if it cannot tell whether the tag exists.

## What a release publishes

| Job | Publishes | Where |
|-----|-----------|-------|
| Release | Tag `vX.Y.Z`, floating `vX`, changelog, draft GitHub release | This repository |
| Publish tested browser worker | The smoke-tested browser image tagged `vX.Y.Z` | `ghcr.io/urmzd/humagen-browser` |
| Publish tested computer image | The smoke-tested image people's own computers run, tagged `vX.Y.Z` | `ghcr.io/urmzd/humagen-computer` |
| Publish tested guard | The Linux AMD64 guard image verified by the release recall and mutual TLS tests | `ghcr.io/urmzd/humagen-data-guard`, digest in the job summary |
| Image | The image for linux/amd64 and linux/arm64, tagged `X.Y.Z`, `vX.Y.Z`, `latest` | `ghcr.io/urmzd/humagen` (public) |
| Chart | The chart, `version` and `appVersion` both `X.Y.Z` | `oci://ghcr.io/urmzd/charts/humagen` |
| Binaries | `humagen_{linux,darwin}_{amd64,arm64}.tar.gz`, `install.sh`, `SHA256SUMS` | The GitHub release |
| npm | The Slack app bundle as `humagen-slack@X.Y.Z` | npm (public) |

sr writes the version into the `package.json` files and the changelog and
makes the release commit. It does not build or upload anything here: the jobs
after it check out the tag, so what they build carries that commit's
changelog and version. The Go module needs no publishing; the tag is the
version `go get` resolves.

The binaries carry the web console and the Slack app. The job builds
`apps/console/dist` and `apps/slack/dist/main.mjs` (the Slack app bundled into
one file by esbuild, so it runs with Node.js alone), copies them to
`internal/console/dist` and `internal/slackapp/dist`, and builds with
`-tags "embedconsole embedslack"` (`make release-build` locally). The image
runs the same bundle.

The npm job publishes the bundle that the Slack app bundle job built from the
tag. It signs in with npm trusted publishing: npm trusts `release.yml` in the
`release` environment of this repository, so no npm token is stored. It skips
a version already on npm, so a re-run is safe. It is apart from the image and
binaries jobs, so a failed publish holds back nothing else.

GHCR jobs sign in with the workflow's own token (`packages: write`), so no
secret is stored. A package GitHub creates on its first push is private: make
`humagen`, `humagen-data-guard` and `charts/humagen` public once, in each
package's settings, and link them to this repository. Until then pulls need
a token.

`helm push` of the same version replaces the chart, and the binaries job
uploads with `--clobber`.

GHCR sometimes takes a chart and then answers `not found` when Helm tags it.
The chart job pushes up to four times before it fails. If it still fails,
choose **Re-run failed jobs** on the Release run.

## Recover a draft release

The **Binaries** job publishes the draft only after it uploads all four
archives, `install.sh` and `SHA256SUMS`. If it fails, open the original
Release run and choose **Re-run failed jobs**. Re-running all jobs can
leave the draft unpublished because sr sees the existing tag, reports
`released=false` and skips **Binaries**.

After the retry, set `TAG` to the release tag and check that the release is public and lists all six files.

```sh
gh release view "$TAG" -R urmzd/humagen --json isDraft,assets --jq '{draft: .isDraft, files: [.assets[].name]}'
```
