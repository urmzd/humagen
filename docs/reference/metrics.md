# Metrics

A Humagen process counts what it does and how long each thing takes. This
page names every metric, says how to read them, and gives the queries that
answer "why is the console slow".

## Three places to read

| Where | What it shows | Needs |
|-------|---------------|-------|
| The `Server-Timing` response header | The server's time for one request, in milliseconds (`app;dur=12.3`) | Nothing. Open the browser's network panel |
| The server log | One `slow request` line for each request of one second or longer, with its route, status, milliseconds and bytes | Nothing |
| `GET /metrics` | Every metric below, in the Prometheus text format | `server.metrics_addr` and a scraper |

The header separates the server from the network. A request that takes
600 ms in the browser with `app;dur=20` is slow on the way, not in Humagen.

## Turn the listener on

Set `server.metrics_addr` in the spec, or pass `-metrics-addr`:

```sh
humagen serve -metrics-addr=127.0.0.1:9090
curl -s http://127.0.0.1:9090/metrics
```

The listener serves `/metrics` and nothing else. It asks for no sign-in, so
give it an address only the scraper reaches: loopback, or a pod port that a
network policy opens to the collector alone. The API listener never serves
metrics. A worker (`-role=worker`) serves them too: its statements and its
connection pool.

On Kubernetes with the chart, pass the flag through `extraArgs`:

```yaml
extraArgs: ["-metrics-addr=0.0.0.0:9090"]
```

On GKE, managed collection scrapes the port once a `PodMonitoring` names it:

```yaml
apiVersion: monitoring.googleapis.com/v1
kind: PodMonitoring
metadata: {name: humagen}
spec:
  selector: {matchLabels: {app.kubernetes.io/name: humagen}}
  endpoints: [{port: 9090, interval: 30s}]
```

## Requests

A request is named by the pattern that routed it, such as
`GET /api/runs/{id}`. The path is never a label, so an id never is. A request
no pattern matched is `unmatched`.

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `humagen_http_requests_total` | counter | `route`, `code` | Requests answered |
| `humagen_http_request_duration_seconds` | histogram | `route` | Arrival to the end of the handler. For an event stream, arrival to its response headers |
| `humagen_http_response_bytes_total` | counter | `route` | Body bytes written, before a proxy compresses them |
| `humagen_http_slow_requests_total` | counter | `route` | Requests of one second or longer. Event streams are left out |
| `humagen_http_requests_in_flight` | gauge | | Requests being handled now |
| `humagen_http_event_streams_open` | gauge | | Event streams open now |

## The database

With `-state=postgres`, the stores, the run queue and the bus share one
connection pool, so these count every statement the process sends.

| Metric | Type | Labels | Meaning |
|--------|------|--------|---------|
| `humagen_db_statements_total` | counter | `op`, `table`, `namespace` | Statements sent. `op` is the verb. `namespace` is the store, for the state table only |
| `humagen_db_statement_duration_seconds` | histogram | `op`, `table` | Sending a statement to reading its last row. A batch is one observation with `op="batch"` |
| `humagen_db_statement_errors_total` | counter | `op`, `table` | Statements that failed. Finding no row is not a failure |
| `humagen_db_pool_connections` | gauge | `state` | `acquired`, `idle` and `max` |
| `humagen_db_pool_acquires_total` | counter | | Connections handed out |
| `humagen_db_pool_waits_total` | counter | | Times a caller waited because every connection was in use |
| `humagen_db_pool_acquire_seconds_total` | counter | | Time callers spent getting a connection |

A label whose value comes from data (a namespace, a table read from a
statement) takes at most 256 values. Later ones are counted under `other`.

The process also reports the Go runtime (`go_*`) and itself (`process_*`):
goroutines, heap, garbage collection pauses, CPU seconds and open files.

## Queries

The slowest routes, by 95th percentile over five minutes:

```promql
topk(10, histogram_quantile(0.95,
  sum by (route, le) (rate(humagen_http_request_duration_seconds_bucket[5m]))))
```

Statements per request, for the whole server. A read should cost tens, not
thousands:

```promql
sum(rate(humagen_db_statements_total[5m])) / sum(rate(humagen_http_requests_total[5m]))
```

Which store the statements go to:

```promql
topk(10, sum by (namespace, op) (rate(humagen_db_statements_total{namespace!=""}[5m])))
```

What an idle server sends. With nobody signed in, this is the cost of the
background loops:

```promql
sum by (op, table) (rate(humagen_db_statements_total[5m]))
```

Callers waiting for a connection. Above zero for long, the pool is too small
or statements are too many:

```promql
rate(humagen_db_pool_waits_total[5m])
```

## Time one read against a seeded database

To time a read path with a realistic volume, seed a throwaway database and
start a server on it:

```sh
HUMAGEN_PERF_SEED_URL='postgres://...' go test ./internal/httpapi -run 'TestSeedPerfDatabase$' -count=1 -timeout 30m
HUMAGEN_POSTGRES_URL='postgres://...' humagen serve -auth=dev -state=postgres -metrics-addr=127.0.0.1:9090
```

Ask for one path, then read `humagen_db_statements_total` and the path's
`Server-Timing` header. `internal/httpapi/perf_read_test.go` pins the
statement counts of the reads that have a budget.
