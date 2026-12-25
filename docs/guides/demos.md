# Ask for a demo

Ask for a demo in any session, in Slack or on a pull request, and the code
agent films one:

> Show me a demo of adding an order.

`humagen-coder` starts the app in its sandbox, presses and types in a real
browser, and publishes a GIF. The GIF plays in the session, with a short
caption under the page for each step.

## Before you ask

The session's sandbox needs a browser. The default image has none, and the
agent says so.

1. An administrator adds `ghcr.io/urmzd/humagen-computer`, at your release's
   tag, in **Settings**, then **Environments**. The server must allow its
   registry ([`image_registries`](../reference/spec.md)).
2. Choose it as the **Environment** when you start the session.

A session from Slack or GitHub chooses no environment. For demos there, set the
[sandbox's own `image`](../reference/spec.md) to it, which every session then
starts from.

A run's sandbox has 512 MiB of memory. That is enough for a small app, and
not for a heavy one: Chromium takes about 330 MiB with one small page open.

To film a site on the internet, the
[egress gate](../reference/spec.md#egress) must let the session reach it. An app
the agent runs in its sandbox needs no network.

## What it films from

The agent writes `demo.toml` and leaves it in the session's files. It is an
[anyshot](https://github.com/urmzd/anyshot) config, so you can keep it beside
your code and film it again:

```toml
[server]
command = "npm run dev"
url = "http://127.0.0.1:3000"

[redact]
selectors = [".email"]

[[scenes]]
type = "web"
name = "add-an-order"
uri = "/orders"

[[scenes.interactions]]
type = "click"
selector = "#new"
caption = "Start a new order"

[[scenes.interactions]]
type = "type"
text = "Green widgets, 25"
```

`browser record demo.toml demo` writes `demo/add-an-order.gif`. It runs in the
sandbox, and in **Terminal** on [your own computer](computers.md), where it films
with your sign-ins in a window of its own. The file stays on that computer.

It differs from `anyshot run` in four ways:

- Every step is filmed, not only `snapshot`.
- `type` and `key` press real keys. anyshot 0.25 sends the page a key event and
  leaves a field as it was.
- `caption` is ours. anyshot ignores it.
- It films web scenes at an `http` or `https` address, and writes only GIFs, of
  at most 2 MiB.

## Before you share one

The agent cannot watch the film, and says so. Look at it first:

- `redact.selectors` hides what it names, and nothing else. A name that is not
  listed shows.
- A step with `hidden = true`, such as signing in, runs and is not filmed.

A published GIF is an artifact of the session. Whoever reads the session can
open it.
