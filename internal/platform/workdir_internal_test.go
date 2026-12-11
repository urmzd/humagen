package platform

import (
	"errors"
	"testing"

	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestWorkdirLookupReportsStorageErrors(t *testing.T) {
	st := &brokenTally{Faulty: statetest.NewFaulty(state.NewMemory())}
	threadsStore, err := threads.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	runIndex, err := runs.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	p := &Platform{Threads: threadsStore, Runs: runIndex}
	st.fail.Store(true)
	if _, err := p.runWorkdir("tenant", "run-1"); !errors.Is(err, statetest.ErrInjected) {
		t.Errorf("run lookup = %v, want the storage error", err)
	}
	if _, err := p.sessionWorkdir("tenant", "th-0000000000000001"); !errors.Is(err, statetest.ErrInjected) {
		t.Errorf("session lookup = %v, want the storage error", err)
	}
}
