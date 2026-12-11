package runs

import (
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxTries is how many times the durable engine runs a turn before it fails
// for good: its retry budget. The platform gives every run this budget, and
// the console says "try 2 of 5" from it (RUN_TRIES in
// packages/adapter/src/run.ts, checked by TestRunTriesMatchTheConsole).
const MaxTries = 5

// Bounds on a report of a failed run.
const (
	MaxReportSummary = 300
	MaxReportNote    = 2000
	MaxReportDetails = 8000
)

// ErrNotFailed reports a report of a run that did not fail.
var ErrNotFailed = errors.New("runs: only a failed run is reported")

// ErrInvalidReport reports a report outside its bounds.
var ErrInvalidReport = errors.New("runs: invalid report")

// Report is a person's report that a failed run is a bug. A project lists
// it among its action items, as a bug, for the people who triage it. It is
// kept on the run's record, so it is read with the same rules as the run,
// and a run is reported once: the first report stands.
type Report struct {
	// By is the subject of the person who reported it.
	Done bool      `json:"done,omitempty"`
	By   string    `json:"by"`
	At   time.Time `json:"at"`
	// Summary is the failure as the person read it: one plain line.
	Summary string `json:"summary"`
	// Note is what the person added, if anything.
	Note string `json:"note,omitempty"`
	// Details are the session link, the run id, the error and each try,
	// as the report form showed them.
	Details string `json:"details,omitempty"`
}

func (r Report) valid() bool {
	return r.By != "" && !r.At.IsZero() &&
		strings.TrimSpace(r.Summary) != "" && len(r.Summary) <= MaxReportSummary &&
		len(r.Note) <= MaxReportNote && len(r.Details) <= MaxReportDetails &&
		utf8.ValidString(r.Summary+r.Note+r.Details) && !strings.ContainsRune(r.Summary+r.Note+r.Details, 0)
}

// RecordReport keeps a report of a failed run on its record. A run already
// reported keeps its first report, which is returned with false. A run with
// no record is ErrNotFound, one that did not fail ErrNotFailed.
func (x *Index) RecordReport(tenant, runID string, report Report) (Report, bool, error) {
	if !report.valid() {
		return Report{}, false, ErrInvalidReport
	}
	var kept Report
	added := false
	err := x.do(tenant, func(t *txn) error {
		r, err := t.run(runID)
		if err != nil {
			return err
		}
		if r == nil {
			return ErrNotFound
		}
		if r.Status != Failed {
			return ErrNotFailed
		}
		if r.Report != nil {
			kept, added = *r.Report, false
			return nil
		}
		saved := report
		r.Report = &saved
		kept, added = saved, true
		t.touch(r)
		return nil
	})
	if err != nil {
		return Report{}, false, err
	}
	return kept, added, nil
}

// CloseReport keeps the original report and closes its project action item.
func (x *Index) CloseReport(tenant, runID string) error {
	return x.do(tenant, func(t *txn) error {
		r, err := t.run(runID)
		if err != nil {
			return err
		}
		if r == nil || r.Report == nil {
			return ErrNotFound
		}
		if !r.Report.Done {
			report := *r.Report
			report.Done = true
			r.Report = &report
			t.touch(r)
		}
		return nil
	})
}
