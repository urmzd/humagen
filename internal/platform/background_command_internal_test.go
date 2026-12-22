package platform

import (
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/sandbox/isolate"

	"github.com/urmzd/humagen/pkg/background"
	"github.com/urmzd/humagen/pkg/spec"
)

// What ends a command, and what only looks as if it should.
func TestWhatEndsABackgroundCommand(t *testing.T) {
	p, run, _ := backgroundPlatform(t)
	now := p.now()
	quiet := spec.DefaultBackgroundQuietMinutes * time.Minute
	running := isolate.Output{State: isolate.ProcessRunning}
	for _, tc := range []struct {
		name   string
		change func(*background.Item)
		o      isolate.Output
		want   background.State
		why    string
	}{
		{name: "it works", o: running},
		{name: "it finished", o: isolate.Output{State: isolate.ProcessExited}, want: background.Done},
		{name: "it failed", o: isolate.Output{State: isolate.ProcessExited, Code: 2}, want: background.Failed, why: "exit code 2"},
		{name: "it was killed", o: isolate.Output{State: isolate.ProcessLost}, want: background.Failed, why: "killed"},
		{name: "a stop was asked", change: func(it *background.Item) { it.Process.Ending = background.Stopped }, o: running, want: background.Stopped},
		{name: "its time is up", change: func(it *background.Item) { it.Until = now.Add(-time.Second) }, o: running, want: background.Expired, why: "out of time"},
		{name: "it is stuck", change: func(it *background.Item) { it.Process.ActiveAt = now.Add(-quiet - time.Minute) }, o: running, want: background.Failed, why: "stuck"},
		{name: "it is quiet by design", change: func(it *background.Item) {
			it.Process.ActiveAt, it.Process.Serves = now.Add(-quiet-time.Minute), true
		}, o: running},
		{name: "detached is stuck all the same", change: func(it *background.Item) {
			it.Process.ActiveAt, it.Process.Lifetime = now.Add(-quiet-time.Minute), background.Detached
		}, o: running, want: background.Failed, why: "stuck"},
		{name: "its person lost access", change: func(it *background.Item) { it.Owner = "mallory" }, o: running, want: background.Failed, why: "no longer start work"},
		{name: "its session is gone", change: func(it *background.Item) { it.Session = "nowhere" }, o: running, want: background.Stopped, why: "deleted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := background.Item{Kind: background.Command, Owner: "ada", Session: run.Thread, Project: "Field", Until: now.Add(time.Hour),
				Process: &background.Process{Lifetime: background.WithSession, ActiveAt: now}}
			if tc.change != nil {
				tc.change(&it)
			}
			st, why, over := p.commandOver("acme", it, tc.o)
			if over != (tc.want != "") || st != tc.want || !strings.Contains(why, tc.why) {
				t.Fatalf("over %v as %q: %q; want %q, %q", over, st, why, tc.want, tc.why)
			}
		})
	}
}

// A workspace may let a command be quiet for longer.
func TestAWorkspaceSetsHowLongACommandMayBeQuiet(t *testing.T) {
	p, run, _ := backgroundPlatform(t)
	p.cfg.WorkspaceLimits = map[string]spec.Limits{"acme": {BackgroundQuietMinutes: 45}}
	for minutes, stuck := range map[int]bool{44: false, 45: true} {
		it := background.Item{Kind: background.Command, Owner: "ada", Session: run.Thread, Project: "Field", Until: p.now().Add(time.Hour),
			Process: &background.Process{Lifetime: background.WithSession, ActiveAt: p.now().Add(-time.Duration(minutes) * time.Minute)}}
		_, why, over := p.commandOver("acme", it, isolate.Output{State: isolate.ProcessRunning})
		if over != stuck || stuck && !strings.Contains(why, "45 minutes") {
			t.Errorf("quiet for %d minutes: over %v, %q", minutes, over, why)
		}
	}
}

// A sandbox that can reach a host its project no longer allows is found.
func TestACommandsLostHosts(t *testing.T) {
	p, _, _ := backgroundPlatform(t)
	it := background.Item{Owner: "ada", Project: "Field", Process: &background.Process{Hosts: []string{"api.example.com"}}}
	if got, err := p.lostHosts("acme", it); err != nil || len(got) != 1 {
		t.Fatalf("lost = %v; the project allows no host", got)
	}
	it.Process.Hosts = nil
	if got, err := p.lostHosts("acme", it); err != nil || len(got) != 0 {
		t.Fatalf("lost = %v for a command with no network", got)
	}
}
