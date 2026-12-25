package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	poolleaser "github.com/urmzd/humagen-sdk/orchestration/isolation/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen-sdk/sandbox/isolate/local"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/images"
	"github.com/urmzd/humagen/pkg/join"
)

// countingDriver counts the instances it started that are not yet closed,
// whichever pool asked for them and whether or not that pool still exists.
type countingDriver struct {
	isolate.Driver
	started  atomic.Int64
	lastSpec atomic.Pointer[isolate.Spec]
}

func (d *countingDriver) Start(ctx context.Context, spec isolate.Spec) (isolate.Instance, error) {
	inst, err := d.Driver.Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	d.lastSpec.Store(&spec)
	d.started.Add(1)
	return &countedInstance{Instance: inst, d: d}, nil
}

type countedInstance struct {
	isolate.Instance
	d    *countingDriver
	once sync.Once
}

func (i *countedInstance) Close(ctx context.Context) error {
	err := i.Instance.Close(ctx)
	i.once.Do(func() { i.d.started.Add(-1) })
	return err
}

// drivers are the drivers of the leasers under test, to count what each
// really has started.
var drivers sync.Map

func testImageLeaser(t *testing.T, pool isolate.PoolConfig) *imageLeaser {
	t.Helper()
	d := &countingDriver{Driver: local.Driver{Dir: t.TempDir(), Log: io.Discard}}
	l, err := newImageLeaser(d, poolleaser.Config{Image: "local", Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	drivers.Store(l, d)
	t.Cleanup(func() {
		drivers.Delete(l)
		_ = l.Close(context.Background())
	})
	return l
}

// waitForImagePool waits for asynchronous starts and closes to reach want.
// Live counts instances the driver started and has not closed, including
// instances belonging to pools the leaser has already removed.
func waitForImagePool(t *testing.T, l *imageLeaser, want isolate.PoolStats) {
	t.Helper()
	d, _ := drivers.Load(l)
	var s isolate.PoolStats
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		s = l.Stats()
		s.Live = int(d.(*countingDriver).started.Load())
		if s == want {
			return
		}
	}
	t.Fatalf("image pool: got %+v, want %+v", s, want)
}

func TestDockerLeasesScaleToZero(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 3, Max: 8})
	for _, image := range []string{"", "ghcr.io/acme/custom:1"} {
		ctx := t.Context()
		inst, err := l.Lease(ctx, isolation.Request{Tenant: "acme", Run: "r", Image: image})
		if err != nil {
			t.Fatal(err)
		}
		waitForImagePool(t, l, isolate.PoolStats{Live: 1, Leased: 1})
		if err := inst.Close(ctx); err != nil {
			t.Fatal(err)
		}
		waitForImagePool(t, l, isolate.PoolStats{})
	}
}

func TestWorkspaceImageDoesNotSelectTheConnectorImage(t *testing.T) {
	const deploymentImage = "ghcr.io/acme/sandbox:1"
	const workspaceImage = "ghcr.io/acme/workspace:1"
	for _, tc := range []struct{ name, connectorsImage, want string }{
		{"deployment default", "", deploymentImage},
		{"explicit connector image", "ghcr.io/acme/connectors:1", "ghcr.io/acme/connectors:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &countingDriver{Driver: local.Driver{Dir: t.TempDir(), Log: io.Discard}}
			l, err := newImageLeaser(d, poolleaser.Config{Image: deploymentImage, ConnectorsImage: tc.connectorsImage})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close(context.Background()) }()
			inst, err := l.Lease(t.Context(), isolation.Request{Image: workspaceImage, Connectors: true})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = inst.Close(context.Background()) }()
			got := d.lastSpec.Load()
			if got.Image != workspaceImage || got.Connectors == nil || got.Connectors.Image != tc.want {
				t.Fatalf("instance spec = %+v, want workload image %q and connector image %q", got, workspaceImage, tc.want)
			}
		})
	}
}

// The default and workspace images share the same limit.
func TestDockerLeasesShareOneLimit(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 1, Max: 2})
	ctx := context.Background()
	var out []isolation.Instance
	for _, image := range []string{"", "ghcr.io/acme/i:1"} {
		inst, err := l.Lease(ctx, isolation.Request{Run: "r", Image: image})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, inst)
	}
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := l.Lease(short, isolation.Request{Run: "r", Image: "ghcr.io/acme/i@sha256:3"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a third lease with two out: %v, want it to wait", err)
	}
	if err := out[0].Close(ctx); err != nil {
		t.Fatal(err)
	}
	inst, err := l.Lease(ctx, isolation.Request{Run: "r", Image: "ghcr.io/acme/i@sha256:3"})
	if err != nil {
		t.Fatalf("a lease once one was released: %v", err)
	}
	_ = inst.Close(ctx)
	_ = out[1].Close(ctx)
}

// digestPuller pins each reference to a digest of its own.
type digestPuller struct{}

func (digestPuller) Pull(_ context.Context, ref, _ string) (string, error) {
	if strings.Contains(ref, "@") {
		return ref, nil
	}
	sum := sha256.Sum256([]byte(ref))
	return strings.Split(ref, ":")[0] + "@sha256:" + hex.EncodeToString(sum[:]), nil
}

// Old clients may still send the warm field. It never starts idle workers.
func TestLegacyImageWarmSettingDoesNotStartWorkers(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Max: 8})
	p, err := platform.New(platform.Config{
		Workspace:        t.TempDir(),
		Router:           func(string) join.Asker { return join.Words },
		Sandbox:          isolation.Sandbox{Leaser: l, Name: "test"},
		SandboxContained: true,
		SandboxImages:    &platform.ImageConfig{Registries: []string{"ghcr.io"}, Puller: digestPuller{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	who := auth.Principal{Tenant: "acme", Subject: "admin"}
	img, err := p.AddImage(t.Context(), who, platform.ImageInput{Name: "Legacy", Ref: "ghcr.io/acme/legacy:1", Warm: true})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		img, err = p.Images.Get(who.Tenant, img.ID)
		if err != nil {
			t.Fatal(err)
		}
		if img.Status == images.Ready {
			break
		}
	}
	if img.Status != images.Ready {
		t.Fatalf("image check = %+v, want ready", img)
	}
	warm := true
	shown, err := p.ChangeImage(t.Context(), who, img.ID, platform.ImageChange{Warm: &warm})
	if err != nil || shown.Warm {
		t.Fatalf("legacy warm update = %+v, %v", shown, err)
	}
	waitForImagePool(t, l, isolate.PoolStats{})
}

// The local driver only records what the SDK was told to enforce. The
// deployment's Docker driver enforces those limits.
func TestComputerClassUsesApprovedLimitsForOneLease(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Max: 2})
	c := platform.ComputerClass{Name: "dev", CPUMillis: 2000, MemoryMiB: 2048, DiskMiB: 1024, PIDs: 512}
	l.classes = []platform.ComputerClass{c}
	tampered := c
	tampered.CPUMillis++
	ctx := t.Context()
	req := isolation.Request{Image: "custom"}
	if _, err := l.LeaseComputer(ctx, req, tampered, func(bool) {}); !errors.Is(err, isolate.ErrInvalidSpec) {
		t.Fatalf("unapproved class: %v", err)
	}
	inst, err := l.LeaseComputer(ctx, req, c, func(bool) {})
	if err != nil {
		t.Fatal(err)
	}
	driver, _ := drivers.Load(l)
	got := driver.(*countingDriver).lastSpec.Load()
	if got.Image != req.Image || got.Resources.CPUMillis != 2000 || got.Resources.MemoryBytes != 2048<<20 || got.Resources.DiskBytes != 1024<<20 || got.Resources.PIDs != 512 || got.Connectors != nil {
		t.Errorf("computer spec: %+v", got)
	}
	run, err := l.Lease(ctx, isolation.Request{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = run.Close(context.Background()) }()
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	if _, err := l.Lease(short, isolation.Request{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("class bypassed shared limit: %v", err)
	}
	if err := inst.Close(ctx); err != nil {
		t.Fatal(err)
	}
	ordinary, err := l.Lease(ctx, isolation.Request{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ordinary.Close(context.Background()) }()
	got = driver.(*countingDriver).lastSpec.Load()
	if got.Image != "local" || got.Resources.WithDefaults() != (isolate.Resources{}).WithDefaults() {
		t.Errorf("class leaked into next lease: %+v", got)
	}
}

// People's own computers have an image and a size of their own. Runs keep the
// deployment's, and what a person chose still wins.
func TestComputersHaveTheirOwnDefaults(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Max: 4})
	browser := platform.ComputerClass{Name: "browser", CPUMillis: 2000, MemoryMiB: 1536, DiskMiB: 1024, PIDs: 512}
	small := platform.ComputerClass{Name: "small", CPUMillis: 500, MemoryMiB: 256, DiskMiB: 64, PIDs: 64}
	l.classes, l.computersImage, l.computerClass = []platform.ComputerClass{small, browser}, "desktop", browser
	lease := func(req isolation.Request, class *platform.ComputerClass) *isolate.Spec {
		t.Helper()
		var inst isolation.Instance
		var err error
		if class == nil {
			inst, err = l.Lease(t.Context(), req)
		} else {
			inst, err = l.LeaseComputer(t.Context(), req, *class, func(bool) {})
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = inst.Close(context.Background()) }()
		driver, _ := drivers.Load(l)
		return driver.(*countingDriver).lastSpec.Load()
	}
	if got := lease(isolation.Request{}, &platform.ComputerClass{}); got.Image != "desktop" || got.Resources.MemoryBytes != 1536<<20 || got.Resources.PIDs != 512 {
		t.Errorf("a computer nobody configured: %+v", got)
	}
	if got := lease(isolation.Request{Image: "chosen"}, &small); got.Image != "chosen" || got.Resources.MemoryBytes != 256<<20 {
		t.Errorf("a person's choice: %+v", got)
	}
	if got := lease(isolation.Request{}, nil); got.Image != "local" || got.Resources.WithDefaults() != (isolate.Resources{}).WithDefaults() {
		t.Errorf("a run took a computer's defaults: %+v", got)
	}
}

// A computer holds its instance while idle. However many people start one,
// runs still find instances, and those past the computers' share wait their
// turn in the order they asked.
func TestIdleComputersLeaveInstancesForRuns(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Max: 5})
	c := platform.ComputerClass{Name: "dev", CPUMillis: 2000, MemoryMiB: 2048, DiskMiB: 1024, PIDs: 512}
	l.classes = []platform.ComputerClass{c}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	never := func(bool) { t.Error("waited with room to spare") }
	first, err := l.LeaseComputer(ctx, isolation.Request{}, platform.ComputerClass{}, never)
	if err != nil {
		t.Fatal(err)
	}
	driver, _ := drivers.Load(l)
	if got := driver.(*countingDriver).lastSpec.Load(); got.Resources.WithDefaults() != (isolate.Resources{}).WithDefaults() {
		t.Errorf("default size: %+v", got)
	}
	second, err := l.LeaseComputer(ctx, isolation.Request{}, c, never)
	if err != nil {
		t.Fatal(err)
	}
	type leased struct {
		n    int
		inst isolation.Instance
		err  error
	}
	got := make(chan leased, 2)
	for n := range 2 {
		began := make(chan struct{})
		go func() {
			inst, err := l.LeaseComputer(ctx, isolation.Request{}, c, func(waiting bool) {
				if waiting {
					close(began)
				}
			})
			got <- leased{n, inst, err}
		}()
		<-began
		// The wait is told just before the channel is joined.
		time.Sleep(50 * time.Millisecond)
	}
	// One that gives up while it waits takes nobody's place.
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := l.LeaseComputer(short, isolation.Request{}, c, func(bool) {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a wait past its limit: %v", err)
	}
	for range 3 {
		run, err := l.Lease(ctx, isolation.Request{})
		if err != nil {
			t.Fatalf("idle and waiting computers left a run no instance: %v", err)
		}
		if err := run.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	// Closing twice must free one place, not two.
	for range 2 {
		if err := first.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	next := <-got
	if next.err != nil || next.n != 0 {
		t.Fatalf("the first to wait is served first: %+v", next)
	}
	select {
	case extra := <-got:
		t.Fatalf("a second close freed another place: %+v", extra)
	case <-time.After(100 * time.Millisecond):
	}
	_ = second.Close(ctx)
	last := <-got
	if last.err != nil {
		t.Fatal(last.err)
	}
	_ = next.inst.Close(ctx)
	_ = last.inst.Close(ctx)
	waitForImagePool(t, l, isolate.PoolStats{})
}

// With room for one instance there is none to spare for a computer, and a
// wait for it would never end.
func TestASandboxOfOneOffersNoComputers(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Max: 1})
	if _, err := l.LeaseComputer(t.Context(), isolation.Request{}, platform.ComputerClass{}, func(bool) {}); !errors.Is(err, platform.ErrNoComputers) {
		t.Fatal(err)
	}
}

func TestAdoptionCountsAgainstBothLimits(t *testing.T) {
	ctx := t.Context()
	d := local.Driver{Dir: t.TempDir(), Log: io.Discard}
	cfg := poolleaser.Config{Image: "local", Pool: isolate.PoolConfig{Max: 2}}
	l, err := newImageLeaser(d, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close(ctx) }()
	req := isolation.Request{Tenant: "t", Run: "r"}
	first, err := l.Lease(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	second, err := l.Lease(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = second.Close(ctx) }()
	old, err := d.Start(ctx, isolate.Spec{Image: "local"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close(ctx) }()
	for range 2 {
		if _, err := l.AdoptFor(ctx, old.ID(), req); err != nil {
			t.Fatal(err)
		}
	}
	if got := l.Stats(); got.Live != 3 || got.Leased != 3 {
		t.Fatal(got)
	}
	if err := first.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if l.room.count() != 2 || l.computers.count() != 1 {
		t.Fatal("adopted command did not retain both slots")
	}
	if err := l.HandOver(second); !errors.Is(err, platform.ErrNoCommandRoom) {
		t.Fatalf("handover = %v", err)
	}
	if err := l.Drop(ctx, old.ID()); err != nil {
		t.Fatal(err)
	}
	if l.room.count() != 1 || l.computers.count() != 0 {
		t.Fatal("adoption leaked slots")
	}
}

type failedRemoval struct {
	isolation.Instance
	attempts atomic.Int32
}

func (i *failedRemoval) Close(context.Context) error {
	if i.attempts.Add(1) == 1 {
		return context.DeadlineExceeded
	}
	return nil
}

func TestSandboxRetriesForegroundCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stop := make(chan struct{})
		defer close(stop)
		inst := new(failedRemoval)
		var released atomic.Int32
		lease := &imageInstance{Instance: inst, stopRetry: stop, done: func() { released.Add(1) }}
		if err := lease.Close(t.Context()); !errors.Is(err, context.DeadlineExceeded) || released.Load() != 0 {
			t.Fatal("released a failed cleanup", err)
		}
		time.Sleep(11 * time.Second)
		synctest.Wait()
		if released.Load() != 1 || inst.attempts.Load() != 2 {
			t.Fatalf("attempts %d, releases %d", inst.attempts.Load(), released.Load())
		}
	})
}
