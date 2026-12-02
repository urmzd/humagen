package metrics

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Tracer counts and times every statement a pgx connection sends. Set it as
// a pool's ConnConfig.Tracer before the pool is made.
type Tracer struct {
	set        *Set
	namespaced map[string]bool
	shapes     sync.Map
	cached     atomic.Int64
}

// Tracer returns the tracer for a pool. namespaced names the tables whose
// statements take a store's namespace as their first argument (the state
// table): those are also counted by that namespace.
func (s *Set) Tracer(namespaced ...string) *Tracer {
	if s == nil {
		return nil
	}
	t := &Tracer{set: s, namespaced: map[string]bool{}}
	for _, name := range namespaced {
		t.namespaced[name] = true
	}
	return t
}

// shape is what a statement is counted under.
type shape struct{ op, table string }

// span is one statement or batch in flight.
type span struct {
	shape
	start time.Time
}

type spanKey struct{}

// verbs are the statements counted by name. Any other is "other".
var verbs = map[string]bool{
	"select": true, "insert": true, "update": true, "delete": true, "with": true,
	"begin": true, "commit": true, "rollback": true, "listen": true, "notify": true,
	"create": true, "alter": true,
}

// tableOf finds the first table a statement names.
var tableOf = regexp.MustCompile(`(?i)\b(?:from|into|update|join|table(?:\s+if\s+not\s+exists)?)\s+"?([a-z_][a-z0-9_]*)"?`)

// shapeOf reads a statement's verb and table. The statements a server sends
// are a small fixed set, so each text is read once and kept, up to a bound.
func (t *Tracer) shapeOf(sql string) shape {
	if v, ok := t.shapes.Load(sql); ok {
		return v.(shape)
	}
	sh := shape{op: other}
	if first, _, _ := strings.Cut(strings.TrimLeft(sql, " \t\r\n("), " "); verbs[strings.ToLower(strings.TrimSpace(first))] {
		sh.op = strings.ToLower(strings.TrimSpace(first))
	}
	if m := tableOf.FindStringSubmatch(sql); m != nil {
		sh.table = strings.ToLower(m[1])
	}
	if t.cached.Add(1) > maxLabelValues {
		// More texts than a fixed set has: built statements. They are not
		// kept, and their tables are not labels.
		t.cached.Add(-1)
		sh.table = other
		return sh
	}
	t.shapes.Store(sql, sh)
	return sh
}

// count counts one statement.
func (t *Tracer) count(sql string, args []any) shape {
	sh := t.shapeOf(sql)
	namespace := ""
	if t.namespaced[sh.table] && len(args) > 0 {
		if s, ok := args[0].(string); ok {
			namespace = t.set.namespaces.label(s)
		}
	}
	t.set.stmts.WithLabelValues(sh.op, sh.table, namespace).Inc()
	return sh
}

// failed reports whether err is a statement's failure. Finding no row, and a
// caller that stopped waiting, are not.
func failed(err error) bool {
	return err != nil && !errors.Is(err, pgx.ErrNoRows) && !errors.Is(err, context.Canceled)
}

// TraceQueryStart counts a statement as it is sent.
func (t *Tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, spanKey{}, span{shape: t.count(data.SQL, data.Args), start: time.Now()})
}

// TraceQueryEnd times a statement once its rows are read.
func (t *Tracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	sp, ok := ctx.Value(spanKey{}).(span)
	if !ok {
		return
	}
	t.set.stmtTime.WithLabelValues(sp.op, sp.table).Observe(time.Since(sp.start).Seconds())
	if failed(data.Err) {
		t.set.stmtFails.WithLabelValues(sp.op, sp.table).Inc()
	}
}

// TraceBatchStart starts the clock on a batch, which is one round trip.
func (t *Tracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return context.WithValue(ctx, spanKey{}, span{shape: shape{op: "batch"}, start: time.Now()})
}

// TraceBatchQuery counts each statement of a batch.
func (t *Tracer) TraceBatchQuery(_ context.Context, _ *pgx.Conn, data pgx.TraceBatchQueryData) {
	sh := t.count(data.SQL, data.Args)
	if failed(data.Err) {
		t.set.stmtFails.WithLabelValues(sh.op, sh.table).Inc()
	}
}

// TraceBatchEnd times the batch as a whole.
func (t *Tracer) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchEndData) {
	sp, ok := ctx.Value(spanKey{}).(span)
	if !ok {
		return
	}
	t.set.stmtTime.WithLabelValues(sp.op, sp.table).Observe(time.Since(sp.start).Seconds())
	if failed(data.Err) {
		t.set.stmtFails.WithLabelValues(sp.op, sp.table).Inc()
	}
}

// Pool reports a connection pool's size and how long callers wait for a
// connection, read when the metrics are.
func (s *Set) Pool(pool *pgxpool.Pool) {
	if s == nil || pool == nil {
		return
	}
	s.reg.MustRegister(&poolCollector{pool: pool})
}

var (
	poolConns = prometheus.NewDesc("humagen_db_pool_connections",
		"Connections in the pool, by state: acquired (in use), idle, and max (the most it may hold).", []string{"state"}, nil)
	poolAcquires = prometheus.NewDesc("humagen_db_pool_acquires_total",
		"Connections handed out by the pool.", nil, nil)
	poolWaits = prometheus.NewDesc("humagen_db_pool_waits_total",
		"Times a caller waited because every connection was in use.", nil, nil)
	poolWaitTime = prometheus.NewDesc("humagen_db_pool_acquire_seconds_total",
		"Time callers spent getting a connection from the pool.", nil, nil)
)

type poolCollector struct{ pool *pgxpool.Pool }

func (c *poolCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- poolConns
	ch <- poolAcquires
	ch <- poolWaits
	ch <- poolWaitTime
}

func (c *poolCollector) Collect(ch chan<- prometheus.Metric) {
	st := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(poolConns, prometheus.GaugeValue, float64(st.AcquiredConns()), "acquired")
	ch <- prometheus.MustNewConstMetric(poolConns, prometheus.GaugeValue, float64(st.IdleConns()), "idle")
	ch <- prometheus.MustNewConstMetric(poolConns, prometheus.GaugeValue, float64(st.MaxConns()), "max")
	ch <- prometheus.MustNewConstMetric(poolAcquires, prometheus.CounterValue, float64(st.AcquireCount()))
	ch <- prometheus.MustNewConstMetric(poolWaits, prometheus.CounterValue, float64(st.EmptyAcquireCount()))
	ch <- prometheus.MustNewConstMetric(poolWaitTime, prometheus.CounterValue, st.AcquireDuration().Seconds())
}
