# Your computer in a shared session

People in a session talk to the same agents and read the same answers. Each
of them also has a computer of their own there, with their own files,
sign-ins and processes. **It is on when you join.** You do not create it,
name it or choose an image. Nobody else can connect to it.

What you do on your computer stays out of the session. You share by writing
in the session, or by asking its agent to use one of your side threads.

| The session | Your computer |
| --- | --- |
| ![Expanded list of six specialists below a coordinator reply](../assets/private-computers/coordinator.png) | ![My Computer with Browser, Terminal and Files tabs, open on what was loaded from the session](../assets/private-computers/computer.png) |

The pictures use a recorded response and a test computer.

## What is in it

Open **My Computer** (the monitor in the session's header, or in the session
menu on a phone). It has three tabs from the start:

| Tab | What it is |
| --- | --- |
| Browser | A browser that runs on the computer. Sign in there to work as yourself. It needs an image with a browser ([Give computers a browser](#give-computers-a-browser)) |
| Terminal | A shell on the same computer |
| Files | What was loaded when it turned on, and what was not |

The computer starts with the session in it:

| From the session | Where |
| --- | --- |
| Its files | `/work` |
| Its repositories, checked out as its agents get them | A directory each, listed in Files |
| Its conversation as text, up to the newest 512 KiB | `/me/conversation.md` |

An answer made with anyone's private context, yours included, is left out of
`/me/conversation.md`, since every program on the computer can read it. A repository that could not be checked out is named in
Files with the reason. Each is the files of one commit, without git history or
a GitHub credential. To push, sign in as yourself and clone it. Nothing on the computer is copied back to the session.

**Open a Tab** (the plus) adds another browser window or terminal, the
desktop, an SSH command for the local
[SSH client](https://github.com/urmzd/humagen/blob/main/deploy/computer/ssh.md),
or one of your side threads. All tabs are on the same machine. Browser
windows share one profile, so a sign-in in one is there in all of them, and
in the terminal.

## When it turns off

- After 15 minutes with nobody connected to it.
- One hour after it turned on, in any case.
- Sooner, when you have been away for a minute and somebody waits for room.
- When you choose **Start Over** in Files, which gives you a new one.

If it ends while you have the session open, a new one takes its place and
says so. What was in the old one is gone, so save work you need by posting it
or by pushing it to a repository.

A connection that drops comes back to the same shell or window by itself. It
does not when the shell or window ended, or when the same tab was opened in
another browser window.

When there is no room, your computer waits in line and opens by itself. You
can keep working in the session. Limits are four computers per person per
tenant, waiting ones included, and 32 running per tenant with as many
waiting. Computers also hold at most half of the sandbox's `max` on a server,
which leaves instances for runs. A service restart can end a computer early.
There is no snapshot or automatic recovery.

## Branch off in a side thread

A side thread is a branch of the session at one message. Choose **Side
Thread** on the message, the answer or the agent's work you want to go on
from. It opens as a tab beside the session, and nothing is created until you
send your first message.

| | |
| --- | --- |
| Who answers | The session's own agent. From an agent's work, that agent |
| What it knows | The conversation up to that message, sent word for word as the session sent it, so the model provider can serve that part from its cache |
| Which computer | Yours, the same one |
| Which files | A copy of the session's files as they were when you opened it |
| Who reads it | Only you. **Add People** lets someone who reads the session read all of it |
| How it ends | You leave it. Nothing goes back by itself. The same message opens it again |

To use it in the session:

1. **Ask there.** "Use what I found about the kit" makes the session's agent
   read your side thread. It reads one only for the person who opened it, and
   only when that person's own message asks.
2. **Share an answer.** Choose **Share to Session** on it and write what
   everyone should know. Only that text is posted.

### Let its agent use your computer

The agent in your side thread can run commands on your computer with its
shell tool, such as `browser tabs` or `browser snapshot`. You are asked about
each exact command first. An approved command can read everything on that
computer, including a browser that is signed in, and can start processes that
outlive it.

The agents in the session itself cannot reach your computer, and neither can
the people in it. What a command returns goes to your side thread and its
model provider. Never post a token, a cookie, shell history or a screenshot
that shows a credential.

## Another computer

Use one for an account or a task to keep apart from everything else. Choose
**Another Computer** under Open a Tab, then a name, an image and, if the
deployment offers them, a size. It starts empty and ends when you stop it or
after one hour. In a side thread, tick the box there to let the agent run
commands on it. Four per person per tenant count together with the ones you
have by joining.

## Give computers a browser

A computer runs the sandbox's own image until you say otherwise, and that image
is a small Python one: Terminal and Files work, and Browser and Desktop say that
the computer has no browser. Set two things in the
[sandbox block](../reference/spec.md):

```yaml
sandbox:
  kind: docker
  docker:
    computers_image: ghcr.io/urmzd/humagen-computer:v0.335.0   # your release's tag
    computer_classes:
      - {name: browser, cpu_millis: 1000, memory_mib: 1536, disk_mib: 1024, pids: 512}
    default_computer_class: browser
```

- **The image.** Each release publishes one under its own tag
  ([what is in it](https://github.com/urmzd/humagen/tree/main/deploy/computer)).
  The first computer after a change waits while the Docker daemon pulls it. A
  package on `ghcr.io` starts private: make it public once, or the pull fails.
- **The size.** The default 512 MiB holds a terminal. Chromium takes about 330 MiB
  with one small page open, and the whole computer ends when it passes its limit.
- **The sites.** The browser reaches the hosts the
  [egress gate](../reference/spec.md#egress) lets a session reach, and no other.
- **The server.** A computer lives on one server process. With more than one
  replica, only the one that started it can connect to it.

When Browser does not open, the console says what is wrong, and the server logs
`computer connection failed` with the reason.

## What changed

| Earlier implementation | Decision |
| --- | --- |
| [#432](https://github.com/urmzd/humagen/pull/432) workbench, [#931](https://github.com/urmzd/humagen/pull/931) and [#969](https://github.com/urmzd/humagen/pull/969) panel layout | Reuse the pane and routes. The older Terminal shows session commands. Private PTYs live in Computers. Computer activity never enters the composer. Including queued legacy activity requires a choice. |
| [#334](https://github.com/urmzd/humagen/pull/334) Playwright connector | Keep it for workspace automation. The shared browser is unsuitable for personal sign-in and unavailable in side threads. Computer browser commands run in the guest. |
| [#486](https://github.com/urmzd/humagen/pull/486), [#761](https://github.com/urmzd/humagen/pull/761), [#762](https://github.com/urmzd/humagen/pull/762), [#783](https://github.com/urmzd/humagen/pull/783) images and environment configuration | Reuse approved images. Each live lease has its own identity, access checks and lifetime independent of turn sandboxes. |
| [#977](https://github.com/urmzd/humagen/pull/977) computers a person starts by hand | [#1003](https://github.com/urmzd/humagen/pull/1003) turns one on by joining and loads the session into it. Starting one by hand stays as Another Computer. |
| [#617](https://github.com/urmzd/humagen/pull/617) side threads and [#634](https://github.com/urmzd/humagen/pull/634) private answers | Retain private transcript protections. A shared inference context contains only room-visible material. A side thread is now a branch at a message, with the session's own agent. That agent asks before each command on its owner's computer. Another Computer still needs the box ticked. |

## Deployment checks in order

1. Configure a contained SDK driver, approved image and optional
   [machine sizes](../reference/spec.md). The guest needs Python 3 for
   PTYs and the display helper for Desktop and Browser. The helper runs
   Chromium with its inner sandbox disabled. The isolated guest is the
   security boundary. Never point the helper at a host display.
2. Run the image smoke test and the live test below on a gVisor host with
   cgroup enforcement. The smoke test uses a cookie-protected loopback site.
   The live tests require the actual SDK driver and exercise the browser through a scripted model turn. Neither proves a production
   rollout or third-party authentication.
3. Route WebSocket upgrades and agent runs to the API process holding the
   lease. The tenant's 32 places are given in order on every replica. A
   server's share of `max` is its own, and its line is too. Use HTTPS and the exact public origin. The shared registry tracks
   quota and revocation across replicas. Handles cannot migrate. Check two
   users, two sessions, sign-out, revoked membership, stop and expiration
   against the deployed service. Policy checks run every five seconds.
4. Before allowing external sign-in, verify allowed and denied destinations
   with the deployed driver. The Docker driver has it with the
   [egress gate](../reference/spec.md#egress); the Kubernetes driver does not.
   Keep network access closed on unsupported hosts. Test a disposable account,
   manual control, a model-requested browser action and an owner refusal.
   Check that a second computer and the room receive no account state.

```sh
docker build -t humagen-computer:review deploy/computer
HUMAGEN_COMPUTER_IMAGE=humagen-computer:review go test -race ./internal/httpapi ./internal/platform -run '^TestComputerLive(BrowserTurn)?$' -count=1 -v
```

The [environment RFC](../rfcs/0013-reusable-environments.md) still tracks
masked secret delivery, workload identity and private networking. The
[lanes RFC](../rfcs/0016-lanes-and-prompt-caching.md) still tracks a lane for
each person and the rest of prompt caching. Neither is a prerequisite for owner-only computers.
