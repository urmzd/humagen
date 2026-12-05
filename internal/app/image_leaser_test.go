package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/urmzd/saige/orchestration/isolation"
	poolleaser "github.com/urmzd/saige/orchestration/isolation/isolate"
	"github.com/urmzd/saige/sandbox/isolate"
	"github.com/urmzd/saige/sandbox/isolate/local"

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

// An image leased and released leaves nothing behind: no idle instance and
// no spec that would start one, however many images are leased. Only an
// image the leaser is told to keep warm has idle instances, and telling it
// to keep fewer destroys the rest's.
func TestOnlyAnImageToldToBeKeptWarmStaysStarted(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 1, Max: 64})
	ctx := context.Background()
	for i := range 60 {
		inst, err := l.Lease(ctx, isolation.Request{Tenant: "acme", Run: "r", Image: fmt.Sprintf("ghcr.io/acme/i%d@sha256:%064d", i, i)})
		if err != nil {
			t.Fatal(err)
		}
		if s := l.Stats(); s.Leased != 1 || s.Live != 1 {
			t.Fatalf("with one lease out: %+v", s)
		}
		if err := inst.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
	waitForImagePool(t, l, isolate.PoolStats{})

	warm := []isolation.Request{{Image: "ghcr.io/acme/a@sha256:1"}, {Image: "ghcr.io/acme/b@sha256:2"}, {Image: "ghcr.io/acme/c@sha256:3"}}
	l.KeepWarm(warm)
	waitForImagePool(t, l, isolate.PoolStats{Live: 3, Warm: 3, Specs: 3})
	// A lease of one is a warm instance, and another is started in its place.
	inst, err := l.Lease(ctx, isolation.Request{Tenant: "acme", Run: "r", Image: warm[0].Image})
	if err != nil {
		t.Fatal(err)
	}
	waitForImagePool(t, l, isolate.PoolStats{Live: 4, Warm: 3, Leased: 1, Specs: 3})
	// Told to keep one: the other two are let go, and so is the lease's
	// image, whose lease lives until it is released.
	l.KeepWarm(warm[2:])
	waitForImagePool(t, l, isolate.PoolStats{Live: 2, Warm: 1, Leased: 1, Specs: 1})
	if st, err := inst.Exec(ctx, isolation.Command{Argv: []string{"true"}}, isolation.Stdio{}); err != nil || st.Code != 0 {
		t.Errorf("a lease of an image no longer kept warm: %v, exit %d", err, st.Code)
	}
	if err := inst.Close(ctx); err != nil {
		t.Fatal(err)
	}
	l.KeepWarm(nil)
	waitForImagePool(t, l, isolate.PoolStats{})
}

// The deployment's own image is the deployment pool's, as it was: leased
// from it, and kept warm by it.
func TestTheDeploymentsImageStaysInItsPool(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 1, Max: 8})
	inst, err := l.Lease(context.Background(), isolation.Request{Tenant: "acme", Run: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if err := inst.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := isolate.PoolStats{Live: 1, Warm: 1, Specs: 1}
	waitForImagePool(t, l, want)
	if base := l.Leaser.Stats(); base != want {
		t.Errorf("deployment image pool: got %+v, want %+v", base, want)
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

// Instances of workspaces' images out at once are bounded: a lease past the
// bound waits for one to be released.
func TestLeasesOfWorkspaceImagesAreBounded(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 1, Max: 2})
	ctx := context.Background()
	var out []isolation.Instance
	for i := range 2 {
		inst, err := l.Lease(ctx, isolation.Request{Run: "r", Image: fmt.Sprintf("ghcr.io/acme/i@sha256:%d", i)})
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

// The bound a workspace is told holds on the real pool: a workspace that
// adds, checks and removes its limit of images over and over, none marked
// warm, leaves no instance started, and one that marks images warm holds
// instances of at most images.MaxWarm, which unmarking gives back.
func TestAWorkspaceHoldsWarmInstancesOnlyOfItsWarmImages(t *testing.T) {
	l := testImageLeaser(t, isolate.PoolConfig{Warm: 1, Max: 64})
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
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- p.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-stopped; err != nil {
			t.Errorf("platform stopped with %v", err)
		}
	})
	admin := auth.Principal{Subject: "ana", Tenant: "acme", Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	ready := func(id string) images.Image {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if img, err := p.Images.Get("acme", id); err == nil && !img.BeingChecked() {
				if img.Status != images.Ready {
					t.Fatalf("image %s: %s %s", img.Name, img.Status, img.Problem)
				}
				return img
			}
		}
		t.Fatalf("image %s is still checking", id)
		return images.Image{}
	}
	var ids []string
	for round := range 3 {
		ids = ids[:0]
		for i := range images.Limit {
			img, err := p.AddImage(ctx, admin, platform.ImageInput{Name: fmt.Sprintf("r%d-%d", round, i), Ref: fmt.Sprintf("ghcr.io/acme/r%d-%d:1", round, i)})
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, img.ID)
		}
		for _, id := range ids {
			ready(id)
		}
		waitForImagePool(t, l, isolate.PoolStats{})
		if round == 2 {
			break
		}
		for _, id := range ids {
			if err := p.RemoveImage(ctx, admin, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	on, off := true, false
	for i, id := range ids {
		_, err := p.ChangeImage(ctx, admin, id, platform.ImageChange{Warm: &on})
		if (err == nil) != (i < images.MaxWarm) {
			t.Fatalf("marking image %d of %d warm: %v; a workspace keeps at most %d", i+1, len(ids), err, images.MaxWarm)
		}
	}
	waitForImagePool(t, l, isolate.PoolStats{Live: images.MaxWarm, Warm: images.MaxWarm, Specs: images.MaxWarm})
	if _, err := p.ChangeImage(ctx, admin, ids[0], platform.ImageChange{Warm: &off}); err != nil {
		t.Fatal(err)
	}
	if err := p.RemoveImage(ctx, admin, ids[1]); err != nil {
		t.Fatal(err)
	}
	waitForImagePool(t, l, isolate.PoolStats{Live: 1, Warm: 1, Specs: 1})
}
