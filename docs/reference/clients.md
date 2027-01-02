# Clients

A client is one installation of the platform on a surface: a Slack app in a
team, or a GitHub App installation on some accounts. A workspace has as many as
it needs. One client for everything, several that route to different agents, or
one per agent are all the same record with different values.

## The record

| Field | Meaning |
|-------|---------|
| `id`, `name` | The id names the client in its workspace and is what a run records. Left out, it is made from the name, with a number after it where another client has that id. The console never asks for one. |
| `surface` | `slack` or `github`. It cannot change after the client is created. |
| `identity` | The external identity the client answers for. Slack: `team` (required) and `app_id`. GitHub: `owners` (required), `installation` and `app_id`. |
| `credentials` | `token` and `signing_secret`. Written, never read back. See [Secrets](#secrets). |
| `default_agent` | Answers a request that named no agent. Left empty, the client follows the workspace's default (see [The default a client inherits](#the-default-a-client-inherits)). `"*"` searches the agents the client routes to and asks the best few whether to join (see [the dynamic router](../architecture/projects.md#the-dynamic-router)); `auto` reads as `"*"`. |
| `agents` | The agents the client may route to, besides its default. |
| `bots` | A Slack bot user id, or a GitHub login, to the agent it stands for. A Slack bot is read through every enabled Slack client in the team, so a mention of an agent's own app's bot names the agent in any of them (see [An agent's own Slack app](#an-agents-own-slack-app)). These three, and `github.automations`, show only the agents the reader may read (see [Agents a reader may not read](#agents-a-reader-may-not-read)). |
| `slack` | `sessions`, `commands`, and `machine` and `people` (see [People a Slack app answers for](#people-a-slack-app-answers-for)). |
| `github` | `auto_review` (off when left out; see [Automatic review](github.md#automatic-review)), `automations`, `checks`, `guides`, `mutations`, `read_repositories` (optional extra repositories a run from another surface may read; empty means the repositories the app is installed on, see [Repositories the app is installed on](github.md#repositories-the-app-is-installed-on)), and `login`, the app's own login, which a comment mentions to ask the client's default (see [Who a comment asks](github.md#who-a-comment-asks)). These are the defaults for every repository the client covers; each repository can override automatic review and the default agent, and add instructions, context reads and a cross-surface read switch, in its own settings, kept apart from the record (see [Repository settings](github.md#repository-settings)). |
| `home` | `{project, channel}`: the project under which each Slack channel or GitHub repository nobody linked gets [a project of its own](../architecture/projects.md#channels-and-repositories-with-a-project-of-their-own), and where a place's threads go once that project is archived. `project` is a project's name, or `~` for the workspace, and must exist. `channel` is one of its channels, not archived; left out, `general`. Left out entirely, the workspace's `general`. A direct message is not filed here: it goes in its sender's Personal project (see [Slack coworking](slack.md#coworking-channels-threads-and-mentions)). A home in a project the reader may not read is not shown to them, and their change that names no home keeps it. |
| `enabled` | A disabled client answers nothing and carries nothing. |

The options under `slack` and `github` are the ones [Slack](slack.md) and
[GitHub](github.md) describe.

### Agents a reader may not read

A client names agents in its default, its list, its bots and its
event rules. A reader is shown only the agents they may read: one that lives
in a project they may not read is left out of each, as if it were not there,
as a home there is. The machine that hosts the client's surface, its
`slack.machine`, is shown every agent the client names, since it routes by
them. Naming the machine is trusted as the machine is: a writer who names
themselves the `slack.machine` is that machine from then on, and is shown
every agent the client names, as they read every thread on its surface and
act for its people (see
[People a Slack app answers for](#people-a-slack-app-answers-for)).

Every agent a client saved through the API names is one that exists and that
the writer may read. Any other is refused with one 400, "there is no agent
called ...", whether it does not exist or lives in a project the writer may
not read, so writing a name learns nothing. On an update, a name the record
already holds and the writer is shown is kept as it is.

A writer who saves the client as they read it, as the console does, keeps
what they were not shown:

| What they were not shown | Kept unless they |
|--------------------------|------------------|
| The default | Name another default. The one they were not shown joins the list, so the client still routes to it |
| An agent in the list | Write `"*"`, which reaches it too |
| A bot or an event rule | Map the same bot or write the same rule themselves, or stop serving its repository's account |

An agent the client routed to stays one it routes to, so a bot or an
event rule kept for it still stands.

A default a person may not read is never available where they read, so it
answers nothing for them, and it is passed over for them, as if it were not
set: who answers them on the client's surface is the next default along, a
channel's or a project's, and what their message, or their turn through the
client, did never names it; an agent they may not read is never asked to
join for them.

### Which agents a client reaches

Default deny. A client routes to its default agent, its own or the one it
inherits, and to the agents listed in `agents`. `"agents": ["*"]` means any
agent in the workspace, and has to be written.

The list is applied three times: a bot or an event rule that names an agent
outside it is refused when the client is saved, a name in a message that is
outside it is not read as an agent, and a tag for an agent outside it is
dropped before it reaches the platform. In Humagen's threads it holds for every
message the client's machine posts for a person, on the client's own surface
or in any other thread, such as one started in the console: an agent outside
it and a default outside it are refused there, never swapped, and for a
default of `*` only the agents on the list are asked to join. The person
posting as themselves is held to no client's list.

A client lends its actions (posting a message, reading a pull request) under the
same rule. A run gets the actions of the client that raised it. On another
surface it gets the oldest client in its workspace that may route to its agent,
so a Slack run reads GitHub only through a GitHub client that lists its agent.

### The default a client inherits

A client with no `default_agent` follows the first of these that names one
agent:

| From | Set in |
|------|--------|
| The workspace | Settings, Apps, Workspace default, or the workspace's own agents (`projects:govern`) |
| The entry agent, Humagen | Nothing to set: it answers where no default is named |

A project has no default of its own. One that limits its agents still does so:
the agent answers where the message is filed only if that project allows it,
whatever the client's `home` allows. A default of `*` names no one agent, so it
is passed over here. The rules of a default the
client names hold for one it inherits:

- A client whose `agents` list leaves the inherited agent out has no default.
  It says so in the console and answers nothing that names no agent. The list
  is never widened, and no other agent on it is picked instead.
- A client that lists no agents may route to the default it inherits, and to
  nothing else.
- Automatic reviews on GitHub, a Slack mention, a direct message and an
  installation's actions all read the same default.
- The record keeps no copy. When the workspace's default changes, every client
  that names none follows it at once.

`GET /api/v1/clients` returns `default_resolved` with each client: the `agent`
that answers, and `from`, which is `client`, `project:~` (the workspace) or
`entry`. It is null when nobody answers, and it is never an
agent the reader may not read.

A default says who a request without a name is for. In a conversation on Slack
or GitHub, the entry agent takes each message first where the client may route
to it, and calls the default when it fits. To have the default answer
directly, leave the entry agent off the client: name the default and list only
the agents it may reach. The app's page says when this applies, and Limit does
it in one press.

## People a Slack app answers for

A Slack app built on the API (`apps/slack`) signs in as a machine. To ask for
a run or answer a question as the Slack person who clicked, it sends
`act_as: {"client": "<id>", "user": "<Slack user id>"}`. That is honoured only
when the client is enabled and:

| Field | Meaning |
|-------|---------|
| `slack.machine` | The subject of the credential the app signs in with. No other credential may act for the client's people. |
| `slack.people` | Optional. Slack user ids in the client's team, each mapped to the principal it is in this workspace, by subject. At most 500. Read only for a Slack user nobody linked |

The person a Slack user is comes from a
[linked account](connections.md#accounts-a-person-links) first: the person
who linked that Slack user in the client's team, while an enabled Slack
client serves the team and the person is still in the workspace's directory.
A link that fails a check is nobody, and the map is not read in its place.
Only a Slack user nobody linked is read from `slack.people`. When a link and
the map name different people, the link wins: it is the person's own claim,
proved by Sign in with Slack, and the map is an administrator's claim about
someone else. The server logs each disagreement. On this page, "the people a
client maps" means both.

For the app a server starts itself, the machine and the map come from the
Platform document (`surfaces.slack.people` and `machine`, see
[the spec](spec.md#whom-the-slack-app-acts-for)), and the server tells the app
which client it is.

Anyone nobody linked and the map does not name is refused with 403, and the
app does not ask on their behalf. To ask for a run or to answer, the person's own grant must include `runs:write`. A Slack click
carries no groups, so someone who holds a role only through a group (`grant
operator to group "..."`) holds nothing here and cannot ask or answer from Slack:
grant them by `subject` too, or they use the console. A disabled client maps nobody. The mapped principal's roles, for
`role:<name>` approvers, are what the workspace's authorization policy grants
their subject (`grant ... to subject "..."` or `anyone`), since a Slack click
carries no sign-in. Who may answer is then the run's spec's to say, as for
anyone. A run asked for this way is the person's, so they do not approve its
calls. The same maps name whoever a Slack connector run was raised by, so they
do not approve its calls either: the Slack user is looked up in every Slack
client of the run's team, not only the one that received the message, and
the names are pinned when the run starts.

A run asked for this way also acts for the person: a tool that acts as each
person (`credential_scope: person`, see [the spec](spec.md#tools-that-act-as-you))
reaches its service with that person's own credential, and the app's own runs,
asked as itself, act for nobody and get no such tools. A Slack connector's run
acts for the person who linked its Slack user in the team, else the one
person the team's enabled Slack clients map the user to; a user nobody linked
and two clients map to different people acts for nobody.

The same credential, and no other, records where the app posted an inbox
message: `PUT /api/v1/inbox/{id}/deliveries/{client}` with `{channel, ts}`. The
receipt shows in that message's `deliveries` and its history, to that machine
only, wherever the message is read, a project's inbox included, so after a restart, an edit
or a withdrawal the app updates its post instead of posting again. Recording
the same post again after the message changed moves the receipt's `at` on,
so it says the post shows the message as it stands, and the app catches up
from its receipts each time its event stream opens (see [Slack](slack.md)).
For anyone else the answer is 404.

The trust model: the credential named as `machine` holds the vote of every
person mapped here, and of every person who linked their Slack account in
the client's team, and can raise runs as them, and so use the tools that act
as them with their credentials. The platform cannot check which Slack user
really clicked; it trusts the app. Treat that credential like those people's
own sign-ins. See [security](../architecture/security.md#rules-the-code-holds).

## Routing a request to a client

Every Slack request arrives at `/connectors/slack` or
`/connectors/slack/commands`, and every GitHub delivery at `/connectors/github`,
whichever client it is for. A request has no session, so nothing in it is
believed until a secret has verified it.

1. The request states an identity in bytes nobody has verified yet: Slack's
   `api_app_id` and `team_id`, or GitHub's hook target header, `installation.id`
   and repository owner.
2. It is offered, oldest first, to every enabled client that statement does not
   disagree with. A field the request leaves out disagrees with nothing, which
   is how Slack's URL verification and GitHub's ping reach a client.
3. The first client whose own signing secret verifies the exact bytes takes it.
   The tenant, the client and the agents it may reach come from that client's
   record. A `tenant` in the payload is ignored.

| Outcome | Status |
|---------|--------|
| No client is offered the request: unknown, disabled, or no clients at all | 404 |
| Clients were offered it and none could verify it | 401 |

So a request signed with one client's secret and claiming another's identity is
offered to the other and fails its secret. Guessing an identity gains nothing.

Within a workspace, two clients a request could not tell apart are refused when
the second is saved. Two Slack apps in one team must each state their `app_id`.
Two GitHub clients may not serve the same account unless their `app_id` or
`installation` differ.

Two workspaces may each register the same identity. The request goes to
whichever holds the secret that verifies it, and if both do, to the older.
Refusing the second would tell one workspace what another has.

A run id is the runtime's, derived from the workspace and the event id
together. The same event id through another workspace's client is a run of
that workspace's own, with its own id, and never joins or touches the first.

## Secrets

A record holds no secret. Each of `token` and `signing_secret` is written in one
of two ways:

| Written as | Where the secret lives | What a read shows |
|------------|------------------------|-------------------|
| `{"value": "xoxb-..."}` | In the server's secret store: in memory, or in the database with `-state=postgres` | `{"set": true}` |
| `{"ref": "env:HUMAGEN_SLACK_TOKEN_DOCS"}` | In the server's environment | `{"set": true, "ref": "env:..."}` |

### Which variables a workspace may reference

The environment belongs to the whole process, and a reference uses a secret
without knowing its value. So a reference is default deny: a variable is read
for a workspace only if the operator gave that exact name to that workspace.

```sh
humagenctl serve -secret-refs 'acme=HUMAGEN_SLACK_TOKEN_DOCS,HUMAGEN_SLACK_SECRET_DOCS;globex=HUMAGEN_GH_GLOBEX'
```

| Rule | Detail |
|------|--------|
| Who sets it | The operator, with `-secret-refs` at startup. Nothing in the API can read or change it. |
| A workspace not listed | May reference nothing. It can still write its secrets as values. |
| Names | Must start with `HUMAGEN_`, and not `HUMAGEN_OIDC` or `HUMAGEN_SIGNIN`, which are the server's own sign-in. Anything else fails startup. |
| The default clients | Their variables are given to the server's `-tenant` and to no other workspace. |
| Where it is checked | Where the secret is read, which every create, every update and every restart goes through. |

The check sits at the read, not only at the write, so a record that carries a
reference its workspace was never given does not start, however it got into the
store. It verifies nothing and signs nothing.

A refused reference is one 400 with one message, whether the variable is unset,
set, given to another workspace, or not a reference at all. The response does
not repeat the name. A caller cannot use it to learn what the server's
environment holds or what another workspace was given.

The variable is read when the client is created or changed. A listed variable
that is unset is refused the same way, so check the server's environment first
when a reference you listed is refused.

No response and no log line carries a secret. The stored type has no field for
one, and the type a secret is written through hides its value from formatting.
A secret left out of an update is kept.

The secret store is in memory like every other store unless the server keeps
its state in Postgres (`-state=postgres`). In memory, a value written through
the API is lost on restart and has to be written again. In Postgres it is kept
as written, so the database holds it in the clear and is to be guarded as the
secret is. A reference keeps no value and survives either way, because the
environment does. A secret manager goes behind the same three-method
`clients.Secrets` interface.

For GitHub, the token is either an installation access token or a GitHub App
RSA private key PEM (`RSA PRIVATE KEY` or `PRIVATE KEY`). When a private key PEM
is given alongside `identity.app_id` and `identity.installation`, the GitHub
connector signs a short-lived RS256 App JWT and exchanges it at
`POST /app/installations/{installation}/access_tokens`, caching the installation
token until two minutes before expiry. A fix grant is signed with the client's
own webhook secret, so one client's grant is worth nothing to another.

### The tokens of the Slack app a server starts

The Slack app a server starts runs on the bot token and app-level token its
Platform document names, until an administrator changes where they come from:
on the app's page under Settings, Apps, or with the API. Each comes from one of
three places:

| Source | Kept |
|--------|------|
| Platform | In the server's own configuration. How every such app starts |
| Stored here | In the workspace's secret store, as a value written once |
| Reference | In the server's environment, under an `env:HUMAGEN_*` name [the workspace was given](#which-variables-a-workspace-may-reference). Read each time the app starts, so rotating the variable needs a server restart and no change here |

What the app does with them, its default agent, reach, home and events, is set
on top and stays as it is when they change.

| Call | Does |
|------|------|
| `PUT /api/v1/clients/{id}/app-tokens` `{bot_token, app_token}`, each `{value}` or `{ref}` | Replaces the tokens given. One left out stays. Slack checks each first, and the bot token must answer for the app's own team. A token Slack refuses answers 400 and changes nothing |
| `DELETE /api/v1/clients/{id}/app-tokens` | Returns both to the platform's, and forgets any value stored here |

Both need `clients:write` and are in the audit log, which says which token
changed and never its value. The app restarts with the new tokens within a few
seconds. The tokens are kept where a client's other secrets are and reach the
app in its environment: they are never returned, logged or written to a file.
Tokens given here win over the document's at every start, so rotate them here,
or return the app to the platform's and rotate the document's. The app runs on
the document's while one given here cannot be read: a value a restart without
`-state=postgres` forgot, or a reference the workspace may no longer use.

## Defaults

With nothing configured, no client exists and the webhook routes answer 404.

The `HUMAGEN_SLACK_*` and `HUMAGEN_GITHUB_*` variables that used to
configure the one installation per surface now create one default client per
surface, `default-slack` and `default-github`, in the server's `-tenant`. It
behaves as that installation did: any agent in the workspace (`"*"`), the same
options, its secrets left in the environment. It is marked `managed: env` and
is changed in the environment, not through the API. `HUMAGEN_SLACK_APP`,
`HUMAGEN_GITHUB_APP` and `HUMAGEN_GITHUB_INSTALLATION` state its identity
more exactly and are optional.

A Platform document whose `surfaces.slack` maps `people` has one more:
`slack-app-<team id in lowercase>`, the record of the Slack app the server
starts, marked `managed: app`. The file owns its `identity.team`,
`slack.machine` and `slack.people`, which the API does not change; its
`default_agent`, `agents`, `home`, `enabled` and other options are changed
through the API and kept at every start. It has no signing secret and no connector,
is offered no webhook, and so shares its team with a webhook client without
either stating an `app_id`. An administrator may give it
[tokens of its own](#the-tokens-of-the-slack-app-a-server-starts). It cannot be
deleted through the API. See
[the spec](spec.md#whom-the-slack-app-acts-for).

## Limits

Limits on clients are policies, checked by the same admission as every other
limit. See the status table for what a policy can set.

| Limit | Where it is set | Default |
|-------|-----------------|---------|
| Clients in the workspace | `max_clients` on the tenant's policy | 10 |
| Clients on one surface | `max_clients_per_surface` on the tenant's policy | 5 |
| Runs a client raises in a period | `max_runs` on a policy with scope `{"kind":"client","name":"<id>"}` | None |
| Runs a client has in flight | `max_concurrent` on the same policy | None |
| What a client's runs spend in a period | `spend_limit` (micro-USD) on the same policy | None |
| Tokens a client's runs use in a period | `max_tokens` on the same policy | None |

A policy may set the client caps as high as 100. The count and the insert are
one step, so racing creates cannot pass a cap. Lowering a cap below what exists
removes nothing and refuses the next create.

A client's policy can only tighten what the workspace allows, like a project's
or an agent's. A run called by an agent counts against the client that raised
the run at the root of its tree. A refusal is recorded in the usage ledger with
the client, the policy version and the limit, and raises a budget alert.

Slack and GitHub are still answered 200 for a request whose run a limit
refused: the request was genuine and retrying it would not help.

Spend and tokens are enforced like any scope's: see
[usage and spend](../architecture/overview.md#usage-and-spend). Not built: a storage limit
per client. Published files are not counted by client.

## Usage on a turn

The console shows what a run used on its Activity page, the context gauge and
Analytics, and not on the turn in the conversation. The Slack app shows none on
a turn either. The rule is that a surface shows usage on a turn only if every
surface the shared adapter feeds can: `@humagen/web` renders `Turn.usage` as a
chip, and nothing in `@humagen/components` draws it on a turn. So the adapter
leaves `Turn.usage` unset and the two agree. The run's `usage` is on the API
for any client that wants it.

A Slack answer links to its conversation in the console instead (the ↗ at
its end). The Run Details button older Slack answers carry still answers a
click: the agent, model, tokens, cost and elapsed time go to that person alone,
read from the run as them. See
[steps, command output and run details](slack.md#steps-command-output-and-run-details).

What Humagen should have for this:

- The web's use of the `RunDetailsView` summary in `@humagen/components`,
  which takes integer micros and a currency (`formatMicros` in
  `@humagen/core`) so no surface formats money itself. Slack uses it to
  answer the Run Details button on older answers. `Turn.usage.costUsd` is still a float of dollars.
- A context gauge (`ContextWindow` exists in `@humagen/core` session state,
  with no component that renders it from a run).
- A limit meter with a lower-bound state, for spend that left calls out.

## API

| Route | Permission |
|-------|------------|
| `GET /api/v1/clients` | `clients:read` |
| `POST /api/v1/clients` | `clients:write` |
| `GET /api/v1/clients/{id}` | `clients:read` |
| `PUT /api/v1/clients/{id}` | `clients:write` |
| `DELETE /api/v1/clients/{id}` | `clients:write` |

Every role can read. Only an admin can write, because a client hands the
workspace's agents a credential. The tenant comes from the caller. Another
workspace's client is a 404 on every route. A list holds one workspace's
clients and never more than 100, with the caps beside it.

```sh
# The server was started with
#   -secret-refs '<tenant>=HUMAGEN_SLACK_TOKEN_DOCS,HUMAGEN_SLACK_SECRET_DOCS'
curl -X POST "$HUMAGEN/api/v1/clients" -H "Authorization: Bearer $TOKEN" -d '{
  "name": "Docs bot",
  "surface": "slack",
  "identity": {"team": "T01ABCDEF", "app_id": "A0DOCS"},
  "default_agent": "docs-bot",
  "slack": {"sessions": true},
  "credentials": {
    "token": {"ref": "env:HUMAGEN_SLACK_TOKEN_DOCS"},
    "signing_secret": {"ref": "env:HUMAGEN_SLACK_SECRET_DOCS"}
  }
}'
```

A second Slack app in the same team, answering as another agent, is the same
call with another `app_id`, agent and secrets. Limit what it may raise:

```sh
curl -X PUT "$HUMAGEN/api/v1/policies" -H "Authorization: Bearer $TOKEN" -d '{
  "scope": {"kind": "client", "name": "docs-bot"},
  "period": "day", "max_runs": 200, "max_concurrent": 2
}'
```

`PUT` replaces the record. Changing a client rebuilds its connector. Its native
message handle and accumulated answer survive the rebuild in delivery state.
Slack's local session stop tracking is rebuilt by subsequent events.
Deleting a client removes its secrets and its policy. Runs it raised keep their
record of it.

A body that carries `tenant`, `managed` or `version` is rejected.

## Per client, not per process

Each client has its own connector, so everything a connector remembers is the
client's alone: which Slack sessions hold which runs, where commands were
offered, the message a run is editing, a GitHub guide's lock. A Slack app's stop
button stops only runs that app raised, in its own workspace.

An event goes out through the client that raised its run. A run with a route to
another surface goes out through the one client in its workspace that serves
the address and may route to its agent. With none, or with more than one, the
event is undeliverable.

## On every replica

Every client here is a webhook client (Slack's Events API over HTTP, GitHub's
webhooks), so every replica seats every enabled client and a load balancer may
send any request to any of them. Delivery is one replica per workspace at a
time, through egress's consumer group. A client created, changed, turned off or
deleted through one replica is seated the same way on the others within 2
seconds (`clients.Generations`, a change count every replica reads), and a
webhook or an event no seat on a replica matches makes that replica look at
once, at most every 250ms. Managed Slack and GitHub connectors keep the native
message handle, rendered answer and sequence cursor in `Backends.DeliveryState`.
`OpenPostgres` opens and migrates the Humagen SDK's shared delivery store, so a new
replica edits the existing message with the full answer. A default in-memory
platform shares this state across client rebuilds within that process.

Delivery keys include the tenant, surface, client ID, run and destination.
Two installations cannot edit each other's messages even if their run and
destination names match. Embedding programs that construct their own connectors
through `Connection` must pass `Backends.DeliveryState` and a stable
`DeliveryScope` to their connector configuration.

The surface API and database are not one transaction. A crash after creating
an external message but before committing its handle can still duplicate that
message. Existing messages resume safely once their state is committed. Retain
delivery state for as long as the deployment may replay its events.

The Socket Mode Slack app a Platform document runs (`surfaces.slack`) holds
one connection per deployment: it runs on the replica that holds its lease
(`pkg/leader`, `WithKey`), and another replica takes it over within a few
seconds when that one stops. A replica already running apps waits longer for
the next, so several apps spread across replicas.

## In the console

Settings, Apps lists a workspace's clients under Slack and GitHub, a row an
installation, so one app added to three Slack workspaces is three rows with
settings of their own. Above them is the workspace's default agent, which every
app that names none follows.

Set Up adds an app. Where the platform can sign in to the surface, that comes
first, with Tokens beside it: a name, the account and the two credentials,
stored here or by reference. Nothing else is asked. The app starts out
following the workspace, and its page opens to configure it.

An app the platform configures itself (its environment, workspace file or code)
is listed as Platform and only read here.

Each app has a page at `/settings/apps/<surface>/<name>`. There an
administrator turns it on or off, tests its access, renames it, chooses its
default agent and the agents it may reach, chooses where its conversations are
filed, and replaces its credentials where they can be changed. Rows open the
rest: channels or repositories, people, link rules, events and actions, and
activity. Setting an app's limits is an API call.

| Part of an address | Is |
|---|---|
| `<surface>` | `slack` or `github` |
| `<name>` | Short, from what never changes about the app: the account of a GitHub installation, or the id without the workspace at its end (`slack-app` for `slack-app-t0123456`). Two apps that would share a name are each named by their full id |

A client's full id always opens its page, so a link the server writes keeps
working when another app is added. Renaming an app changes no address. The
earlier addresses under `/operations/integrations` open the page that replaced
them.

## What is not built

- Encrypting secret values at rest. With `-state=postgres` records and values
  are kept in the database, values as written.
- Setting a client's limits in the console.
- Defaults that every installation of one app shares. An installation follows
  its own settings, then the workspace's.
- Jira and email clients. The two surfaces are Slack and GitHub.

## Installation controls and bridge direction

`GET /api/v1/clients/{id}/capabilities` lists supported verified event families and
native actions actually registered by the current adapter. A GitHub App's list
also has the actions Humagen's own tools take through it:
`github_open_draft_pull_request`, `github_push_pr_branch` and
`github_rerun_ci`. A versioned `PUT`
saves explicit event/action lists and `deliver_outcomes`. Empty lists disable
those capabilities. Existing installations without a saved policy keep their
configured behavior. An installation added through the console starts with every
list empty, so it takes nothing in until an administrator turns events on; its
page and its row in the list say so. These controls only narrow the
installation's agent, project and action-policy grants. The Slack app a server
starts can be changed here too. A client the environment or a program keeps
(`managed: env`, `file` or `static`) is read-only.
GitHub's read-only actions, `github_read_context`, `github_read_file` and
`github_workflow_status` (CI results for a commit), are in the
`read_context` action-policy category, so a review agent granted them reads
CI status wherever it may read context.

A Slack channel binding optionally sets `direction`: `two_way` (the legacy
default), `inbound`, or `outcomes`. Inbound mirrors mapped human messages
passively, without waking agents or posting automated Slack output. Outcomes
ignores incoming human messages and sends permitted final outcomes and decisions.
Two-way permits both. Bound bridges do not stream Activity or retained source
metadata. The native host asks the current server delivery guard before writing
a run outside Humagen; private threads or private source/library context are
withheld. Explicit action-policy Ask still requires the native approval path;
automatic delivery cannot grant it. Direction edits preserve binding identity and
require the channel's current version and existing project/client permissions.

People link their own GitHub and Slack accounts in the console
([accounts a person links](connections.md#accounts-a-person-links)). A link is
the workspace's, keyed by the surface's own user id, and holds no credential.
`GET /api/v1/clients/{id}/accounts` (`clients:read`) lists who linked an account
on a client's surface, and a Slack client lists its own team's.
`DELETE /api/v1/clients/{id}/accounts/{account}` (`clients:write`, audited)
removes one, by the surface's user id. A link decides whom a client acts for
before the client's people map does (above, and
[GitHub](github.md#whom-a-comment-acts-for)). Removing a link is how an
administrator stops someone who left from acting through a surface.

GitHub installations may set `github.people`, a bounded exact GitHub-login to
workspace-subject map, read only for a GitHub user nobody linked. Only that
verified installation's map applies. Bot, unlinked and unmapped, and
disabled-installation actors act for nobody. A mapping does not
grant membership or permissions; current project and policy checks still apply.
Like a Slack client's `slack.people`, each subject a GitHub client maps is
recorded in the workspace's people (source `github`) when the client is saved,
so the Directory lists them before they sign in. The console's connection form
takes either map as `login=subject` lines.

## An agent's own Slack app

An agent may have a Slack app of its own (RFC 0012): a Slack client whose
default is the agent, whose `agents` list names it alone, and whose one bot
stands for it. The console makes one from the agent's Look tab:

1. `GET /api/v1/agents/{name}/slack-app` builds its manifest from the agent's
   look (display name, greeting, starters, color) on the shared app's
   scopes and events, with the link that creates it in Slack.
2. A Slack admin installs it, and the agent's picture is uploaded as its icon.
3. `POST /api/v1/agents/{name}/slack-app` with its bot token and signing secret
   asks Slack who the bot is (`auth.test`, then `bots.info`), and makes the
   client: its identity from Slack, its home, `slack.machine` and
   `slack.people` copied from the team's other Slack client. It takes
   `clients:write` and the ownership changing the agent takes.

Its bot names the agent through any of the team's Slack clients. A message
that mentions it there is that app's to answer: the client it reached posts
it only, with the agent's name as a plain word, so one message never gets two
answers. This holds where the platform reads the message, that is for a
person the reaching client maps; the Slack app answering someone it maps to
nobody picks its own agent and does not see another client's bots.

An `apps/slack` process serves one client (`HUMAGEN_CLIENT`): run one more
for each agent's own app, or use the webhook connector, which serves every
client.
