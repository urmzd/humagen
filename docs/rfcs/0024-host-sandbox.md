# A host sandbox for local servers

Status: proposed. Steps 1 to 3 are in review (urmzd/humagen-sdk#311 and the change that adds the `host` sandbox kind), and so is step 4 (urmzd/humagen-sdk#313). Steps 5 and 6 are not built.

Not built from steps 1 to 3: the tool caches kept by Humagen, the locale and cache variables, and `serve` refusing `host`. Today `serve` accepts it. A command gets `PATH`, `HOME`, `TMPDIR` and `HUMAGEN_WORKDIR`.

Checked in code on `origin/main` (`de84ca3c6`, humagen-sdk v0.90.1) on 2026-12-26. Seatbelt tests ran on macOS 26.3.1. The findings below are from macOS; the SDK tests step 4 on Linux.

## Summary

A coding agent in a terminal works in your directory and needs no Docker. A local Humagen server can do one or the other:

| Tool mode | Works in your directory | Needs Docker | Confined |
|---|---|---|---|
| `docker` (default) | No | Yes | Yes |
| `local` | Yes | No | No |
| `host` (proposed) | Yes | No | Yes |

`host` runs each command as a process of your machine, inside an operating system sandbox: Seatbelt on macOS, bubblewrap on Linux. It becomes the default of `humagenctl start`. `humagenctl serve` does not change.

```mermaid
flowchart LR
  A[shell tool] --> D[host driver, in the SDK]
  D --> S[Seatbelt or bubblewrap]
  S --> C[command, in the session's directory]
  C -. blocked .-> X[ask a person to run it unconfined]
```

## What is there today

- The `local` driver (`sandbox/isolate/local`) runs commands as host processes. It enforces nothing.
- A command's environment holds only `HUMAGEN_WORKDIR`. It has no `HOME` and no chosen `PATH`.
- The file tools open the directory with `os.OpenRoot`, so they cannot leave it. They can write `.git/hooks`.
- No rule in a new workspace makes `shell` ask first, as read from the code.
- `-auth=dev` signs in every loopback request as an admin.
- The SDK's `tools/exec` already calls `sandbox-exec` and `unshare`, to deny the network only.

## Design

### Where it lives

A new `isolate.Driver`, `sandbox/isolate/host`, in humagen-sdk. It reuses the layout and process groups of `local`. Humagen adds it as the sandbox kind `host`. No caller of `isolate.Driver` changes.

### What a command may do

Everything not listed is refused.

| Resource | Allowed |
|---|---|
| Write | The session's directory, the instance directory, a private `TMPDIR`, tool caches kept by Humagen |
| Read | System and toolchain paths, the session's directory, paths the spec adds |
| Never read | `~/.config/humagen`, `~/.ssh`, `~/.gnupg`, cloud credentials, keychains |
| Never write | `.git`, a file named `HEAD`, a repository kept under another name, the hooks `core.hooksPath` names, and the files editors and coding agents run from a project, in the shell and in the file tools |
| Network | None at first. Later, only the egress gate's proxy port |
| Environment | `PATH`, `HOME`, `TMPDIR`, locale and cache variables. No variable of the server |

So `git add`, `git commit`, `git checkout`, `git init` and `git clone` need an approval. Reading works: `git status`, `git diff` and `git log`. In a git worktree, or in part of a repository, the driver also allows reading the repository.

An earlier design opened parts of `.git`, so that commits worked. Two reviews broke it. A sandbox rule judges the names an operation gives, not the files below a moved directory. A command built a hook or a config in an allowed place and moved it into an unprotected one.

Background commands are refused. A later command's sandbox cannot signal an earlier one's processes.

### When the sandbox refuses

The agent may call `shell` again and ask to run the command unconfined. A person sees the exact command and allows or denies it. The approval agent cannot answer this question. One approval covers one command.

### When the machine cannot confine

The server does not fall back to unconfined commands. The shell reports the reason, as it does today without Docker. A person may still choose `local`.

### Limits it cannot enforce

macOS gives no per-process CPU, memory or disk limit that matches `isolate.Resources`. The driver contract returns `ErrUnsupported` for a limit it cannot enforce. The `host` kind therefore states that these limits are off, as `unenforced_pids` does for Kubernetes. Timeouts and process group kill still apply.

### Not covered at first

- Stdio MCP servers hold a person's credentials. The driver refuses the connectors compartment, so they still need Docker.
- Windows. Use WSL or the image.
- Shared servers. `serve` refuses `host`.

## Seatbelt findings

| Test | Result |
|---|---|
| Write in the directory, `go build` with `TMPDIR` inside it | Works |
| Write outside it, or in `HOME` | Refused |
| Read a denied path, also through a symlink | Refused |
| Network under `deny network*` | Refused |
| Only one loopback port allowed | Works |
| All loopback allowed, then one port denied | The port stayed open |
| `git commit` with commit signing on | Fails. It works with signing off |
| `go build` with the default `TMPDIR` | Fails |
| `sandbox-exec` inside the sandbox | Fails |
| Keychain service and `launchd` under `allow default` | Reachable |
| Another process's environment under `deny default` with all of `sysctl-read` | Readable. Kernel values must be allowed by name |

Three rules follow:

1. **The profile starts with `deny default`.** A list of denials on top of `allow default` leaves system services open.
2. **Commits and nested sandboxes need an approval.** Swift Package Manager and browsers use nested sandboxes.
3. **Loopback is opt-in, and the dev server then asks for a token.** Tests need loopback to reach their own servers. An open loopback also reaches the Humagen server, as an admin, so the server requires a token kept in `~/.config/humagen`, which a command cannot read. The token does not protect other loopback services. Seatbelt's `localhost` also covers listening on every address. A browser sends the sign-in cookie to every port of `127.0.0.1`.

## Linux

bubblewrap gives a read-only view of the system, writable binds for the directory, hidden paths and no network. Landlock was not chosen: it cannot refuse `.git/hooks` inside a writable directory. Some distributions restrict the user namespaces bubblewrap needs. This is not tested.

## Order of work

1. SDK: the `host` driver on macOS, with escape tests for every row of the policy table.
2. Humagen: the `host` kind, the environment, protected paths in the file tools, the unconfined approval.
3. Humagen: the dev server token. Then allow loopback, as an opt-in.
4. SDK: Linux.
5. Humagen: make `host` the default of `start`. Offer it in the CLI's `/config`.
6. Network through the egress gate.

Without loopback, `go test` with a test server fails in the sandbox.

## Open question

Should `start` choose `host` when Docker is running? This RFC proposes yes, because only `host` can work in your directory.
