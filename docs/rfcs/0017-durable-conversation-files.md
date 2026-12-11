# Durable conversation files and run checkpoints

Status: proposed. Nothing described here is implemented by this RFC. Issue
[#647](https://github.com/urmzd/humagen/issues/647) states the problem.

## Goal

A conversation's working files are the same in every process, survive any
restart, and can be put back to an earlier version. A run that loses its
instance keeps the work of the tool calls it finished.

No new storage system is added. The files become a versioned tree in
`pkg/drive`, the store that already keeps memory: the manifest in the
database, the content by hash in the blob store.

## What exists

- A conversation's files are a directory on the disk of the process that
  ran the last turn: `<workspace>/sandboxes/<tenant>/<conversation>`
  (`internal/platform/sandbox.go`). It holds at most 200 files of 2 MiB,
  20 MiB in all, and is removed after seven days untouched.
- With `blobs.kind` `s3` or `gcs` the Helm chart makes the workspace an
  `emptyDir`. Every restart of a pod erases every conversation's files, and
  each server and worker pod has a directory of its own.
- An isolated run copies the directory into its instance's work directory
  when it leases the instance, and copies changed files back when the
  instance is released (`runFiles`, `internal/platform/isolation.go`). A
  file that changed in the directory meanwhile is not overwritten: the run's
  copy is refused and its record says so (`ErrWorkspaceConflict`,
  `Runs.RecordSandbox`). The refused content is destroyed with the
  instance. The check compares against one process's directory, under one
  process's lock (`workspaceMu`).
- A file comes back as a regular file of mode `0600`. An executable bit is
  lost between runs.
- An unisolated run's file tools write to the directory directly.
- The Files panel reads and writes the directory of the process that
  answers (`internal/platform/workspace_files.go`), with a save that names
  the content hash it read.
- `pkg/drive` keeps versioned trees for memory. `Install` writes a tree's
  head into a `Target`, an instance or a host directory, and returns the
  base; `Finish` diffs against that base and commits on the version that
  was installed, so two writers from one head cannot both win. It never
  removes content from the blob store.
- A turn is one workflow in the Humagen SDK's `durable`. The agent loop, with every
  model call and tool call in it, is **one** recorded activity
  (`orchestration/runtime`, `ActivityAgent`). When a worker dies inside it, the next
  attempt runs the loop again from its start, on the history pinned when the
  run was accepted. A turn that parks on a person ends its activity, and
  continues in another one (`ActivityResume`).
- `orchestration/isolation.Run` leases one instance for a run. When that instance
  dies (`isolate.ErrInstanceDied`) the run does not lease another: every
  later tool call of the turn fails, and the copy back reads nothing.

## The tree

A new kind beside the four in `pkg/drive`:

| | Value |
|---|---|
| Kind | `files`, one tree for each conversation: `drive.Files(thread)` |
| Read and write | Whoever may read, or change, the conversation's files today (`workspaceThread`, `workspaceMayWrite`). No proposals |
| Bounds | 200 files, 2 MiB a file, 20 MiB in all: the bounds the directory has now. They are the kind's own, so memory's bounds do not change |
| Versions | The last 200 in history, plus any older base still pinned by a run |
| Entry | A path, the content's hash, and whether the file is executable |

Only regular files are kept, as now. A link is not a file.

The directory on a host stops being the truth. A process may keep one as a
copy, and may lose it.

## A run's files

```text
lease        base ──Install──▶ instance /work
tool call    /work ──diff──▶ the run's checkpoint       content ──▶ blob store
release      /work ──diff──▶ staged changes
outcome      recorded activity ──Commit on base──▶ a new version, or a conflict
```

### The base is pinned

The first lease of a run installs the tree's head and writes what it
installed, `drive.Installed`, in the run's record. Each activity writes its
pin once. Every later attempt of that activity installs the pinned version,
even if it has aged out of the last 200. The base stays available for
conflict checks until no activity can retry or commit against it.

This follows the rule flow already holds for history: an attempt made a day
later asks the model what the first attempt asked. A second attempt runs the
loop from its start, so it must start from the files the first one started
from. Today it starts from whatever the directory holds at that time.

Retire the pin when the activity's file outcome is durable, or when the
activity ends without a commit and cannot retry. A parked turn commits
before it shows the question, so people see its files while it waits. The
continuation is a separate activity and pins the head it finds.

### Commit and conflicts

At release the platform reads every file in `/work` and stages the
difference on the base. The recorded activity outcome identifies its staged
changes. After `durable` records a completed or parked outcome, the workflow
publishes those changes before exposing the result or question. Failed or
superseded attempts leave their staged changes outside the conversation.

Publish under a key for the activity that stays the same across retries.
Store the file outcome (the version and any conflicts) with the tree
mutation under that key, including an outcome that writes no new version.
If the worker dies before the activity outcome is recorded, its retry
still sees the pinned base and no published changes from its lost attempt.
If the outcome was recorded, replay publishes the same changes or reads
the recorded file outcome without running the model again. Retain the
file outcome until the workflow can no longer replay the publish step.

`drive` applies the difference to the head, or reports each path that both
sides changed. The rule is today's: the later change to one path is not
applied. Two things are new:

- The rule holds between processes, because the head is in the database.
- The run's content for a refused path is already in the blob store. The
  run's record keeps its hash, so the Files panel can show the run's copy
  beside the kept one and a person can take either.

### Checkpoints

A checkpoint is one record for each run: the attempt, the base version and
the manifest of `/work` as the platform last saw it. It is replaced each
time, so a long run does not use up the tree's versions. Its content is
uploaded by hash like any other.

| After | The platform knows | Cost |
|-------|--------------------|------|
| `file_write` | The path and the bytes | One upload, one record |
| `shell`, a person's command | Nothing | One command in the instance that lists paths, sizes and hashes; one read and one upload for each changed file; one record |

A listing runs at most once in an interval. Five seconds is the proposed
default. The release reads every file whatever the interval left out.

The hashes in a listing come from inside the instance, so the platform uses
them only to choose which files to read. It hashes every byte it uploads
itself. Normal staging reads the files directly. If the instance is gone,
staging uses the last checked checkpoint, which can be stale if the workload
reported false hashes. The listing cannot point the checkpoint at content
that the platform did not verify.

What a checkpoint is for:

1. **The instance is gone at release.** The platform stages the checkpoint
   instead of reading `/work`. The run's record says that files written
   after the last checkpoint were not kept.
2. **The instance dies during the loop.** With the change to the Humagen SDK below,
   the run leases another instance and the platform installs the checkpoint
   into it. The loop continues with the files its finished tool calls left.
3. **A new attempt** does not install the checkpoint. It installs the base,
   and its first checkpoint replaces the earlier attempt's. The loop starts
   again and does not remember the earlier attempt's tool calls, so files
   those calls left would be files it never wrote.

A turn does not continue from the middle after its worker dies. That needs
the agent loop to record each step, which is flow's to decide and is not
proposed here.

### Without an instance

An unisolated run gets a working copy: a host directory for that run, filled
with `drive.Install` through `drive.RootTarget`. Its file tools work there.
The platform stages changes from that copy and publishes them from the
recorded activity outcome, as for an isolated run. Today an unisolated run's
writes are in the conversation at once, and stay there when the turn fails.

## The Files panel

`WorkspaceFiles`, `WorkspaceFile` and `WorkspaceFileBytes` read the head.
`WriteWorkspaceFile` and `DeleteWorkspaceFile` commit one change, refused
when the file's hash at the head is not the revision the caller read: the
contract the API has now. `PublishWorkspaceFile` reads the content by hash.
`PutFile` commits.

The guard that refuses a person's change while a run is active
(`workspaceIdle`) is no longer needed for correctness: a run commits on its
base and a conflict is reported. It stays until the panel shows a run's
refused copy.

History and restore are `drive`'s (`History`, `FileHistory`, `Restore`) and
need routes and a place in the panel. They are the last step below.

## Keeping and removing

- **Retention.** The process that holds leadership drops a files tree with
  `drive.Drop` after seven days untouched if no activity still holds a base
  pin. Check for pins as part of dropping the tree so a concurrent lease
  cannot pin a tree that the drop removes. `sweepSandboxes` then removes only
  host copies.
- **Content nothing refers to.** `pkg/drive` never deletes content. Memory
  changes slowly; files do not. The leader collects for one tenant at a
  time. Kept versions, open proposals, pinned bases, checkpoints, staged
  changes awaiting publish and refused file copies in retained run records
  all keep their content live. The sweep removes unreferenced content older
  than a day. Coordinate deletion
  with writes that upload or publish a reference to the same hash: a writer
  that adds a reference during a sweep must still have the content when it
  publishes. Content is shared within a tenant only, so one tenant's
  collection never reads another's trees. The sweep pages, and logs when it
  stops at its bound.
- **What is on a disk now.** The first time a conversation with no files
  tree is opened by a process that has its directory, the directory is
  committed as version 1 and marked as moved. A deployment whose pods lose
  their disks has nothing to move.

## What the Humagen SDK changes

In `orchestration/runtime`, carry the staged file reference from instance release
into the recorded agent or resume outcome. After the outcome is recorded,
call the platform to publish its files before announcing the result or
showing the question. Use the durable activity's identity across retries.

In `orchestration/isolation`, a `Run` whose instance died closes it, leases another
and calls `Files.Load` again. The platform's `Load` installs the run's
checkpoint when the attempt has one, else the base. Until that change lands,
use 1 of a checkpoint still holds.

Nothing changes in `sandbox` or `durable`.

## What a deployment needs

Nothing new: the database and the blob store it has. With `blobs.kind:
disk` the files are as durable as that volume, which is one host. With `s3`
or `gcs` they are in the bucket, and the chart's refusal of several replicas
without shared blobs already covers them.

A sandbox host keeps nothing. A run's volume there is a copy of the base and
the run's changes, and is destroyed with the instance.

## Not in this RFC

- A turn that continues from the middle after its worker dies.
- What a run changed in a repository checkout and did not commit
  (`pkg/checkouts`). The checkout itself is fetched again by commit.
- Larger files. A deliverable belongs in an artifact.
- Two people editing one file at once.
- A bucket mounted as a file system.
  [RFC 0004](0004-isolated-runs-and-person-context.md) rejected a live mount for
  memory; the reasons hold here.

## Sequence and acceptance

| Step | What lands | Done when |
|------|------------|-----------|
| 1 | The `files` kind with its bounds and the executable bit; `runFiles` with the pinned base on every sandbox kind; a `orchestration/runtime` outcome that publishes staged changes; the Files panel on the tree; the move of a directory; retention by `Drop` | Two platforms on one database and one blob store: a file a run writes through one is read through the other, and after both restart. Two runs on two platforms that change different files both keep them; two that change one file leave a conflict whose refused content can still be read. A second attempt installs the version the first installed, though the head moved. Kill a worker before recording the outcome, after recording it and before publish, and after publish. Each completed activity publishes once, replay neither repeats the committed model work nor conflicts with its own writes, and a pending question appears after its files. A script written executable runs on the next turn |
| 2 | Checkpoints after `file_write`, `shell` and a person's command; stage from a checkpoint when the instance is gone | An instance destroyed after a tool call: a completed or parked outcome publishes the checkpoint and the run's record says what was not kept. False listing hashes affect only the run's checkpoint freshness. Both normal staging and the fallback publish only content checked by the platform |
| 3 | The Humagen SDK: a `Run` replaces an instance that died | An instance destroyed between two tool calls: the second call runs in a new instance and reads what the first wrote |
| 4 | Collection of content nothing refers to | Content of an unpinned, pruned version is gone after the grace. An active retry can read its pinned base after 200 later versions and seven days. A retained run can still read its refused copy after the grace. Race a new reference to an old hash with a sweep and read the content after both finish. A checkpoint, another tree and a second tenant with the same bytes each keep their content |
| 5 | History and restore in the API and the Files panel | A person puts a file back to an earlier version, and the change is a new version |

Each step updates `docs/architecture/overview.md#status`. Step 1 removes
"Host-local scratch" from it.

## Open questions

- **The interval.** Five seconds is a guess. The cost of one listing on a
  remote daemon is one `docker exec`; it should be measured on a sandbox
  host before the default is set.
- **Showing a refused copy.** Where in the Files panel, and for how long is
  its content kept? The proposal keeps it as long as the run's record.
- **A parked turn's commit.** People see a waiting run's files, which this
  RFC treats as wanted. A run that parks many times makes many versions.
