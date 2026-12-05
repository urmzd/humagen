# Humagen and Saige

Humagen runs the platform. Saige provides the Go packages Humagen uses to run agents.

```text
Humagen
  Saige
    agent          Model providers, agent loop, tools and definitions
    orchestration  Events, channels, sessions, connectors and durable turns
    durable        Ledger, queue, worker and replay
    sandbox        Workspaces, isolation and access control
    rag            Retrieval, embedding and indexing
    eval           Suites, scoring and result stores
```

Humagen owns configuration, identity, tenancy, authorization, deployment, and the console and Slack surfaces.
Humagen starts runs through Saige's orchestration runtime and supplies the workspace policy and storage backends.
Humagen's `internal/runschema` maps the durable ledger and queue to its orchestration tables.

The [Humagen spec](../reference/spec.md) selects backends for the platform.
Go callers can compose Saige directly through its [orchestration packages](https://github.com/urmzd/saige/tree/main/orchestration).
