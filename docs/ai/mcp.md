# The Humagen MCP

`POST /api/mcp` is an MCP server for running a workspace from an AI tool. Each
management operation of the API is a tool: agents, evals, sessions and runs,
messages, alerts, connections, model providers, schedules and settings. A call
runs as you, through the same route the console calls, so your client is
offered only what your permissions allow.

## Add it to your client

In Claude Code, add your workspace's address and a token:

```sh
claude mcp add --transport http humagen https://humagen.example.com/api/mcp \
  --header "Authorization: Bearer $HUMAGEN_TOKEN"
```

A local server with development sign-in needs no token:

```sh
claude mcp add --transport http humagen http://127.0.0.1:8080/api/mcp
```

Any other client that speaks MCP over streamable HTTP works the same way: give
it the URL and the `Authorization` header. The token is an access token from
your identity provider, as for the API ([Authenticate](../api/index.md#authenticate)).

The server is stateless and answers with JSON, so each request stands alone.
To check it without a client, list the tools:

```sh
curl -s -X POST http://127.0.0.1:8080/api/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -d '{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}'
```

## Tools

An administrator is offered these 73 tools. Another person is offered the ones
their permissions allow.

| Area | Tools |
|------|-------|
| Projects | `list_projects`, `get_project`, `create_project`, `update_project` |
| Skills | `list_library_skills`, `draft_library_skill`, `propose_library_skill` |
| Project databases | `list_databases`, `read_database`, `define_database`, `find_records`, `get_record`, `upsert_record`, `link_records`, `assess_impact`, `watch_record` |
| Agents | `list_agents`, `list_agent_revisions`, `create_agent`, `revise_agent`, `reset_agent`, `get_agent_control`, `put_agent_control`, `get_agent_roster`, `get_agent_health`, `list_agent_changes` |
| Built-in agents | `list_store_packages`, `install_store_package`, `remove_store_package` |
| Evals | `list_eval_suites`, `create_eval_suite`, `update_eval_suite`, `delete_eval_suite`, `run_eval_suite`, `list_eval_runs` |
| Conversations | `send_messages`, `send_messages_under`, `list_messages`, `get_message`, `get_message_context`, `rate_message`, `stop_message`, `trace_message`, `list_threads`, `get_run`, `get_analytics` |
| Agent work | `agent` calls another agent for part of the work. `get_context` reads the place a conversation came from, such as a Slack thread or a pull request |
| Alerts | `list_alerts`, `acknowledge_alert`, `change_alert_state`, `list_alert_rules`, `create_alert_rule`, `update_alert_rule`, `delete_alert_rule` |
| Connections | `list_connection_presets`, `get_connection`, `check_connection`, `authorize_connection`, `disconnect_connection` |
| Model providers | `list_model_providers`, `set_model_provider`, `delete_model_provider`, `check_model_provider` |
| Schedules | `list_schedules`, `create_schedule`, `update_schedule`, `delete_schedule`, `pause_schedule`, `resume_schedule`, `run_schedule` |
| Settings | `get_settings`, `update_settings` |

The project database tools, `agent` and `get_context` run directly in Humagen.
Each other tool is one API operation. Its name is
the operation's `operationId` in snake case, its input is the operation's
parameters and body, and it needs the operation's permission. The
[API reference](../api/reference/) documents each one.

## Project databases

A record has one stable address, such as `Engineering/issues/export`.
Use `~` for the workspace. Read the schema and search for the record before
creating it. Each update replaces the row. Include its current version,
all values and its owner. Zero creates a row. Keep the same ID on retry.
A database owner can add fields and change views. Existing field types stay fixed.
Dates use YYYY-MM-DD. Follow the `next` cursor even when a filtered page is empty.

A project owner can ask Humagen in a private session to set up this workflow.
Each line below shows a tool name and its arguments. The example assumes
the projects exist and the owner subjects have access.

```text
define_database {"path":"Engineering/issues","version":0,"fields":[{"name":"status","type":"text"}],"views":[{"name":"fixed","filter":[{"field":"status","text":"fixed"}]}],"workflows":[{"view":"fixed","action":"Check whether the release reached customers."}]}
upsert_record {"path":"Engineering/issues/export","version":0,"owner":"ada","values":[{"field":"status","text":"open"}]}
define_database {"path":"Sales/accounts","version":0,"fields":[{"name":"name","type":"text"}]}
upsert_record {"path":"Sales/accounts/orchard","version":0,"owner":"bob","values":[{"field":"name","text":"Orchard"}]}
link_records {"path":"Engineering/issues/export","relation":"affects","target":"Sales/accounts/orchard"}
watch_record {"path":"Engineering/issues/export","mode":"coordinate","pull":"org/product#42"}
```

A verified merge starts a private coordinator task. The GitHub client must
accept pull request events, allow the sender and route to the coordinator.
The repository must have one active project link to Engineering.
The event proves a merge. Deployment requires separate evidence.

The coordinator uses `assess_impact` to follow visible links in both directions.
It can select account, engineering and marketing owners from the result.
Traversal stops after four links or 50 records or links. Check `truncated`.
Only the active task may call `notify_stakeholders`. It sends a fixed
Humagen inbox update. A recipient needs access to both the original project
and a record they own. A replay uses the same event and recipient IDs.
For a verified merge, the Slack app also sends the update by direct message
to each mapped recipient. The coordinator’s separate completion report stays
in the subscriber’s Humagen inbox.

Omit `pull` for any change, or replace it with `"view":"fixed"` for entry
into that view. Entering a workflow view also alerts the record owner.
Use `"mode":"self"` for a personal alert without a model run. Repeat the
subscription with `"remove":true` to cancel it. Workspace tool policy still
applies. The coordinator requests approval for changes in a private session.
The MCP uses the calling person's permissions.

## Hints

Your client sees whether a tool reads, removes or repeats safely. The hints
come from the contract, not from the HTTP method:

| Hint | Set by | Means |
|------|--------|-------|
| `readOnlyHint` | `x-readonly: true` | The call changes nothing |
| `destructiveHint` | `x-destructive: true` | The call removes something |
| `idempotentHint` | `x-idempotent: true` | The change is safe to repeat |

A tool with no hint is a change that is neither destructive nor safe to repeat.
One call returns at most 64 KiB.

## Read before you change

A revise names the revision it edits (`expected_rev`). Read the agent first,
then revise it, so two people do not overwrite each other's change.
