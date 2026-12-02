# The public face

A [distribution](../guides/distribution.md) is a program in another module
that builds on the `humagen` package. This page says what such a program can
depend on, and how a change to it is caught.

## What is promised

| Part | Where it is defined |
|---|---|
| Package `humagen`: `Main`, every option, every slot constant | `humagen.go` |
| The types an option takes or a kind returns, and what a program must implement, fill or write to use them | [`api/public-face.txt`](https://github.com/urmzd/humagen/blob/main/api/public-face.txt) |
| The spec's documents at their `api_version` | [Configuration](spec.md) |
| The policy language | [Permissions](authorization.md) |
| The HTTP API | [`api/openapi.yaml`](https://github.com/urmzd/humagen/blob/main/api/openapi.yaml) |

Other packages under `pkg/` can be imported. They are not promised: a release
can change them with no notice.

Several types in the public face are saige's (`bus.Bus`,
`native.ProviderFunc`, `runtime.Catalog`, `turn.Runtime`,
`isolation.Leaser`). The record names them and does not hold their insides. A
distribution builds against the saige version Humagen requires.

## The record

`api/public-face.txt` is written from the code. It holds:

- one line for each exported name of package `humagen`;
- one line for the type a kind returns in each slot (`kind blobs returns
  pkg/blob.Store`);
- one block for each type of this module that an option or a kind reaches: an
  interface's methods, a struct's exported fields, and the methods a program
  calls on a value.

Four checks keep it true:

| Check | What fails it |
|---|---|
| `TestPublicFaceNamesNoInternalType` | A type under `internal/` in something a program must write. Go refuses that import from another module |
| `TestEverySlotSaysWhatItsKindsReturn` | A slot constant with no kind type, or a kind type that needs a type under `internal/` |
| `TestPublicFaceIsRecorded` | The code and the record differ |
| The `Public face` job in CI | A line removed from the record, without a breaking title and a note in the upgrading guide |

The `Distribution` job is the fifth check: it builds
`examples/distribution` from its own module.

## Change the public face

1. Change the code.
2. Write the record again:

   ```sh
   go test -run TestPublicFaceIsRecorded -update-public-face .
   ```

3. Read the difference in `api/public-face.txt`.

| The difference | What it is | What to do |
|---|---|---|
| Only added lines | A compatible change | Nothing more |
| A removed or changed line | A **breaking change**: a program can no longer use a name, a method or a field | Do the two steps below |
| An interface's first line changed (`interface, N methods`) | A breaking change: a program that implements it no longer builds | Do the two steps below |

For a breaking change:

1. Give the pull request a breaking title: `feat(humagen)!: ...`. The
   repository squashes a pull request to its title, and the release reads it.
2. Add a section to [upgrading](../guides/upgrading.md) that says what a
   program built on `humagen` does.

`scripts/public-face-breaking.sh <base-ref> "<title>"` runs the same check
as CI.

While the module is at version 0, a breaking change raises the minor version.
