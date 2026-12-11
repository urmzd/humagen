package runs

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/state/statetest"
)

// The console says "try 2 of 5" from its own copy of the budget the
// platform gives each run.
func TestRunTriesMatchTheConsole(t *testing.T) {
	src, err := os.ReadFile("../../packages/adapter/src/run.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const RUN_TRIES = (\d+);`).FindSubmatch(src)
	if m == nil {
		t.Fatal("packages/adapter/src/run.ts declares no RUN_TRIES")
	}
	if n, _ := strconv.Atoi(string(m[1])); n != MaxTries {
		t.Fatalf("RUN_TRIES = %d, MaxTries = %d", n, MaxTries)
	}
}

func TestAReportIsKeptOnceOnAFailedRunWithinBounds(t *testing.T) {
	statetest.Each(t, func(t *testing.T, open func(*testing.T) state.Store) {
		x, err := Open(open(t))
		if err != nil {
			t.Fatal(err)
		}
		reportOnce(t, x)
	})
}

func reportOnce(t *testing.T, x *Index) {
	at := time.Unix(1_700_000_000, 0)
	const failed, done = "r-failed", "r-done"
	record(t, x, "acme", failed, "lead", "api", 0, nil)
	x.End("acme", failed, Failed, "", "boom", at)
	record(t, x, "acme", done, "lead", "api", 0, nil)
	x.End("acme", done, Completed, "ok", "", at)

	report := Report{By: "ada", At: at, Summary: "It stopped on an error: boom.", Note: "Every time."}
	kept, added, err := x.RecordReport("acme", failed, report)
	if err != nil || !added || kept.Note != "Every time." {
		t.Fatalf("first report = %+v, %v, %v", kept, added, err)
	}
	second, added, err := x.RecordReport("acme", failed, Report{By: "ben", At: at, Summary: "Again."})
	if err != nil || added || second.By != "ada" {
		t.Fatalf("second report = %+v, %v, %v", second, added, err)
	}
	if r, _ := x.Get("acme", failed); r.Report == nil || r.Report.By != "ada" {
		t.Fatalf("record = %+v", r.Report)
	}
	if _, _, err := x.RecordReport("acme", done, report); !errors.Is(err, ErrNotFailed) {
		t.Fatalf("a completed run = %v, want ErrNotFailed", err)
	}
	if _, _, err := x.RecordReport("acme", "missing", report); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing run = %v, want ErrNotFound", err)
	}
	for _, bad := range []Report{
		{By: "ada", At: at},
		{By: "ada", At: at, Summary: strings.Repeat("x", MaxReportSummary+1)},
		{By: "ada", At: at, Summary: "x", Note: strings.Repeat("x", MaxReportNote+1)},
		{By: "ada", At: at, Summary: "x", Details: strings.Repeat("x", MaxReportDetails+1)},
		{At: at, Summary: "x"},
	} {
		if _, _, err := x.RecordReport("acme", failed, bad); !errors.Is(err, ErrInvalidReport) {
			t.Fatalf("report %+v = %v, want ErrInvalidReport", bad, err)
		}
	}
}
