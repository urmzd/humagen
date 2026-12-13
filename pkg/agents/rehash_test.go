package agents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/urmzd/humagen-sdk/orchestration/definition"
	"github.com/urmzd/humagen-sdk/orchestration/definition/definitiontest"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// fiberHash is a policy's hash as a release before humagen-sdk #230 stored
// it, computed here apart from the store's own code.
func fiberHash(p definition.Policy) string {
	raw, err := json.Marshal(p.Normalize())
	if err != nil {
		panic(err)
	}
	sum := sha256.Sum256(append([]byte("fiber/policy/v1\x00"), raw...))
	return "sha256:" + hex.EncodeToString(sum[:])
}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func capture() (*slog.Logger, *logBuf) {
	buf := &logBuf{}
	return slog.New(slog.NewTextHandler(buf, nil)), buf
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

var policies = map[string]definition.Policy{
	"docs-bot@1.0.0": {TaggedOnly: true, WorkspaceAreas: []string{"b/", "a/"}},
	"docs-bot@2.0.0": {Answerers: []string{"grace", "ada"}, OpenChildren: 2},
	"reviewer@1.0.0": {},
}

// seed writes docs-bot 1.0.0 and 2.0.0 and reviewer 1.0.0 through s, and
// returns what Put stored, by name@version.
func seed(t *testing.T, s *Store) map[string]definition.Record {
	t.Helper()
	out := map[string]definition.Record{}
	for id, p := range policies {
		name, version, _ := strings.Cut(id, "@")
		rec := definitiontest.Record("acme", name, version, "Answer "+id+".")
		rec.Policy = p
		put, err := s.Put(context.Background(), rec)
		if err != nil {
			t.Fatal(err)
		}
		out[id] = put
	}
	return out
}

// restamp sets the stored policy hash of each version, and each head's
// latest version, that pick chooses, as an older release would have stored
// it.
func restamp(t *testing.T, st state.Store, pick func(key string, rec definition.Record) (string, bool)) {
	t.Helper()
	ctx := context.Background()
	recs, err := st.Load(ctx, VersionsNamespace)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.Tenant == "" {
			continue
		}
		var raw []byte
		if strings.HasPrefix(r.Key, headPrefix) {
			var h head
			if err := json.Unmarshal(r.Value, &h); err != nil {
				t.Fatal(err)
			}
			hash, ok := pick(r.Key, h.Latest)
			if !ok {
				continue
			}
			h.Latest.PolicyHash = hash
			raw, err = json.Marshal(h)
		} else {
			var rec definition.Record
			if err := json.Unmarshal(r.Value, &rec); err != nil {
				t.Fatal(err)
			}
			hash, ok := pick(r.Key, rec)
			if !ok {
				continue
			}
			rec.PolicyHash = hash
			raw, err = json.Marshal(rec)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Write(ctx, VersionsNamespace, state.PutAt(r.Tenant, r.Key, raw, r.Version)); err != nil {
			t.Fatal(err)
		}
	}
}

func legacy(_ string, rec definition.Record) (string, bool) { return fiberHash(rec.Policy), true }

// reopen opens st as a process of this release opens a database an older
// release wrote: without the mark a finished pass leaves.
func reopen(t *testing.T, st state.Store, log *slog.Logger) *Store {
	t.Helper()
	if err := st.Write(context.Background(), VersionsNamespace, state.Delete("", rehashed)); err != nil {
		t.Fatal(err)
	}
	s, err := Open(st, WithLogger(log))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func lookup(t *testing.T, st state.Store, key string) state.Record {
	t.Helper()
	r, err := st.Lookup(context.Background(), VersionsNamespace, "acme", key)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// allCurrent fails unless every stored version and head holds its policy's
// current hash.
func allCurrent(t *testing.T, st state.Store) {
	t.Helper()
	recs, err := st.Load(context.Background(), VersionsNamespace)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if r.Tenant == "" {
			continue
		}
		if got, rec, _ := rehashValue(r.Key, r.Value); got != current && got != skipped {
			t.Errorf("%s holds %s, want %s", r.Key, rec.PolicyHash, rec.Policy.Hash())
		}
	}
}

// The store's copy of Policy.Hash matches the SDK's under the current
// domain, so the legacy hash it computes is the hash an older release
// stored.
func TestPolicyHashMatchesTheSDK(t *testing.T) {
	for id, p := range policies {
		if got, want := policyHash(definition.PolicyDomain, p), p.Hash(); got != want {
			t.Errorf("%s: policyHash = %s, Policy.Hash = %s", id, got, want)
		}
		if got, want := policyHash(legacyPolicyDomain, p), fiberHash(p); got != want {
			t.Errorf("%s: legacy policyHash = %s, want %s", id, got, want)
		}
	}
}

// A version stored with the legacy hash fails its pin check, and passes it
// once the store has been opened again. Nothing but the hash changes.
func TestRehashMakesOldPinsHold(t *testing.T) {
	ctx := context.Background()
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := Open(st, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		put := seed(t, s)
		restamp(t, st, legacy)

		resolver := definition.NewResolver(s, definition.Checks{})
		pin, err := resolver.ResolveAt(ctx, "acme", "docs-bot", "2.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolver.Verify(ctx, "acme", pin); !errors.Is(err, definition.ErrPin) || !strings.Contains(err.Error(), "the policy changed") {
			t.Fatalf("verify before the pass = %v, want the policy changed", err)
		}
		again := definitiontest.Record("acme", "docs-bot", "2.0.0", "Answer docs-bot@2.0.0.")
		again.Policy, again.CreatedAt = policies["docs-bot@2.0.0"], put["docs-bot@2.0.0"].CreatedAt
		if _, err := s.Import(ctx, []definition.Record{again}); !errors.Is(err, definition.ErrExists) {
			t.Fatalf("import of a stored version before the pass = %v, want ErrExists", err)
		}

		log, buf := capture()
		s = reopen(t, st, log)
		if !strings.Contains(buf.String(), "rewritten=5 current=0 unexplained=0") {
			t.Fatalf("log = %q, want 5 rewritten", buf.String())
		}
		resolver = definition.NewResolver(s, definition.Checks{})
		if _, err := resolver.Verify(ctx, "acme", pin); err != nil {
			t.Fatalf("verify after the pass: %v", err)
		}
		if _, err := s.Import(ctx, []definition.Record{again}); err != nil {
			t.Fatalf("import of a stored version after the pass: %v", err)
		}
		for id, want := range put {
			name, version, _ := strings.Cut(id, "@")
			got, err := s.Get(ctx, "acme", name, version)
			if err != nil {
				t.Fatal(err)
			}
			if got.PolicyHash != want.PolicyHash || got.Content != want.Content || got.Digest != want.Digest ||
				!got.CreatedAt.Equal(want.CreatedAt) || got.CreatedBy != want.CreatedBy {
				t.Errorf("%s after the pass = %+v, want %+v", id, got, want)
			}
		}
		allCurrent(t, st)
	})
}

// Heads are rehashed too: Latest and List return the latest version from
// the head.
func TestRehashMovesHeads(t *testing.T) {
	ctx := context.Background()
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := Open(st, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		put := seed(t, s)
		restamp(t, st, func(key string, rec definition.Record) (string, bool) {
			return fiberHash(rec.Policy), strings.HasPrefix(key, headPrefix)
		})
		if got, _ := s.Latest(ctx, "acme", "docs-bot"); got.PolicyHash == put["docs-bot@2.0.0"].PolicyHash {
			t.Fatal("the head was not restamped")
		}

		log, buf := capture()
		s = reopen(t, st, log)
		if !strings.Contains(buf.String(), "rewritten=2 current=3 unexplained=0") {
			t.Fatalf("log = %q, want the two heads rewritten", buf.String())
		}
		for name, want := range map[string]definition.Record{"docs-bot": put["docs-bot@2.0.0"], "reviewer": put["reviewer@1.0.0"]} {
			got, err := s.Latest(ctx, "acme", name)
			if err != nil || got.PolicyHash != want.PolicyHash || got.Version != want.Version {
				t.Errorf("latest %s = %+v, %v; want hash %s", name, got, err, want.PolicyHash)
			}
		}
		list, _, err := s.List(ctx, "acme", definition.Page{})
		if err != nil || len(list) != 2 {
			t.Fatalf("list = %+v, %v", list, err)
		}
		for _, rec := range list {
			if rec.PolicyHash != rec.Policy.Hash() {
				t.Errorf("list holds %s@%s with %s", rec.Name, rec.Version, rec.PolicyHash)
			}
		}
		allCurrent(t, st)
	})
}

// A pass run again writes nothing, and a store opened after a pass
// finished does not make one.
func TestRehashIsIdempotent(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := Open(st, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		seed(t, s)
		restamp(t, st, legacy)

		if n, err := s.rehashAll(); err != nil || n != (rehashCounts{rewritten: 5}) {
			t.Fatalf("first pass = %+v, %v", n, err)
		}
		before, err := st.Load(context.Background(), VersionsNamespace)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := s.rehashAll(); err != nil || n != (rehashCounts{current: 5}) {
			t.Fatalf("second pass = %+v, %v", n, err)
		}
		after, err := st.Load(context.Background(), VersionsNamespace)
		if err != nil {
			t.Fatal(err)
		}
		if len(after) != len(before) {
			t.Fatalf("%d records after the second pass, %d before", len(after), len(before))
		}
		for i := range before {
			if after[i].Key != before[i].Key || after[i].Version != before[i].Version || !bytes.Equal(after[i].Value, before[i].Value) {
				t.Errorf("the second pass wrote %s", before[i].Key)
			}
		}

		reopen(t, st, quiet())
		log, buf := capture()
		if _, err := Open(st, WithLogger(log)); err != nil {
			t.Fatal(err)
		}
		if buf.String() != "" {
			t.Fatalf("a store opened after a finished pass logged %q", buf.String())
		}
	})
}

// A hash that is neither the current nor the legacy one is left as it is
// and reported by name and version.
func TestRehashLeavesUnexplainedHashes(t *testing.T) {
	ctx := context.Background()
	tampered := "sha256:" + strings.Repeat("0", 64)
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		st := open(t)
		s, err := Open(st, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		seed(t, s)
		restamp(t, st, func(key string, rec definition.Record) (string, bool) {
			if key == "docs-bot@1.0.0" {
				return tampered, true
			}
			return fiberHash(rec.Policy), true
		})
		was := lookup(t, st, "docs-bot@1.0.0")

		log, buf := capture()
		s = reopen(t, st, log)
		out := buf.String()
		if !strings.Contains(out, "rewritten=4 current=0 unexplained=1") {
			t.Fatalf("log = %q, want one unexplained", out)
		}
		if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "agent=docs-bot@1.0.0") {
			t.Fatalf("log = %q, want a warning naming docs-bot@1.0.0", out)
		}
		now := lookup(t, st, "docs-bot@1.0.0")
		if now.Version != was.Version || !bytes.Equal(now.Value, was.Value) {
			t.Fatalf("the pass rewrote an unexplained record: %s", now.Value)
		}
		resolver := definition.NewResolver(s, definition.Checks{})
		pin, err := resolver.ResolveAt(ctx, "acme", "docs-bot", "1.0.0")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := resolver.Verify(ctx, "acme", pin); !errors.Is(err, definition.ErrPin) {
			t.Fatalf("verify of an unexplained record = %v, want ErrPin", err)
		}
	})
}

// Two processes that open one database at once each make the pass, and each
// record is rewritten once: the second writer finds it moved, reads it
// again and finds it current.
func TestRehashTwoProcesses(t *testing.T) {
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		one, err := Open(a, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		two, err := Open(b, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		for i := range 5 {
			name := seedMany(t, one, 10)
			restamp(t, a, func(key string, rec definition.Record) (string, bool) {
				return fiberHash(rec.Policy), rec.Name == name
			})
			var (
				wg     sync.WaitGroup
				counts [2]rehashCounts
				errs   [2]error
			)
			for i, s := range []*Store{one, two} {
				wg.Go(func() { counts[i], errs[i] = s.rehashAll() })
			}
			wg.Wait()
			if errs[0] != nil || errs[1] != nil {
				t.Fatal(errs)
			}
			// Each agent is 10 versions and one head; only the newest is stale.
			if got := counts[0].rewritten + counts[1].rewritten; got != 11 {
				t.Fatalf("passes = %+v; rewritten %d times, want 11", counts, got)
			}
			for _, n := range counts {
				if n.unexplained != 0 || n.rewritten+n.current != 11*(i+1) {
					t.Fatalf("passes = %+v", counts)
				}
			}
			allCurrent(t, a)
		}
	})
}

var seeded int

// seedMany writes n versions of a new agent.
func seedMany(t *testing.T, s *Store, n int) string {
	t.Helper()
	seeded++
	name := fmt.Sprintf("agent-%d", seeded)
	for v := 1; v <= n; v++ {
		rec := definitiontest.Record("acme", name, fmt.Sprintf("%d.0.0", v), "Answer.")
		rec.Policy = definition.Policy{WorkspaceAreas: []string{fmt.Sprintf("v%d/", v)}}
		if _, err := s.Put(context.Background(), rec); err != nil {
			t.Fatal(err)
		}
	}
	return name
}

// A pass that runs while another process writes versions loses none of
// them: every head is rewritten at the version it was read.
func TestRehashKeepsConcurrentWrites(t *testing.T) {
	ctx := context.Background()
	statetest.Processes(t, func(t *testing.T, a, b state.Store) {
		one, err := Open(a, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		two, err := Open(b, WithLogger(quiet()))
		if err != nil {
			t.Fatal(err)
		}
		const old, fresh = 5, 20
		name := seedMany(t, one, old)
		restamp(t, a, legacy)
		var wg sync.WaitGroup
		wg.Go(func() {
			for range 3 {
				if _, err := one.rehashAll(); err != nil {
					t.Error(err)
				}
			}
		})
		wg.Go(func() {
			for v := old + 1; v <= old+fresh; v++ {
				rec := definitiontest.Record("acme", name, fmt.Sprintf("%d.0.0", v), "Answer.")
				if _, err := two.Put(ctx, rec); err != nil {
					t.Error(err)
				}
			}
		})
		wg.Wait()
		if _, err := one.rehashAll(); err != nil {
			t.Fatal(err)
		}
		all, err := one.Versions(ctx, "acme", name)
		if err != nil || len(all) != old+fresh {
			t.Fatalf("%d versions, %v; want %d", len(all), err, old+fresh)
		}
		var h head
		if err := json.Unmarshal(lookup(t, a, headKey(name)).Value, &h); err != nil {
			t.Fatal(err)
		}
		if h.Count != old+fresh || h.Latest.Version != fmt.Sprintf("%d.0.0", old+fresh) {
			t.Fatalf("head = count %d, latest %s", h.Count, h.Latest.Version)
		}
		allCurrent(t, a)
	})
}
