package platform

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/artifacts"
	"github.com/urmzd/humagen/pkg/inbox"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
	"github.com/urmzd/humagen/pkg/threads"
)

// CurrentPlace resolves the authoritative current audience of a conversation.
// Run and artifact attribution remains immutable in the execution stores.
func (p *Platform) CurrentPlace(tenant string, at Place) Place {
	if at.Thread != "" {
		if th, err := p.Threads.Get(tenant, at.Thread); err == nil {
			at.Project = th.Project
		}
	}
	return at
}

// RunPlace returns the run's current conversation audience, without changing
// its immutable execution and accounting attribution.
func (p *Platform) RunPlace(tenant string, run runs.Run) Place {
	return p.CurrentPlace(tenant, placeOfRun(run))
}

// ShownRun projects current conversation placement for operational reads. The
// execution record, accounting ancestry and replay input remain untouched.
func (p *Platform) ShownRun(tenant string, run runs.Run) runs.Run {
	th, err := p.Threads.Get(tenant, run.Thread)
	return shownRun(run, th, err)
}

var retryTargetID = regexp.MustCompile(`^r[0-9a-f]{32}$`)

// retryTarget reads historical retry tags, whose subject length is measured in bytes.
// A shared answer can append its agent after the failed run ID.
func retryTarget(rest, agent string) string {
	size, tail, ok := strings.Cut(rest, "-")
	n, err := strconv.Atoi(size)
	if !ok || err != nil || n < 0 || n >= len(tail) || tail[n] != '-' {
		return ""
	}
	target := tail[n+1:]
	if agent != "" {
		target = strings.TrimSuffix(target, "-"+agent)
	}
	if !retryTargetID.MatchString(target) {
		return ""
	}
	return target
}

// shownRun is ShownRun given the read of the run's thread record.
func shownRun(run runs.Run, th threads.Thread, err error) runs.Run {
	if err == nil && (th.Project != run.Project || th.Channel != cmp.Or(run.Channel, projects.General)) {
		if run.Outcome != nil {
			outcome := *run.Outcome
			outcome.Decisions = slices.Clone(outcome.Decisions)
			run.Outcome = &outcome
		}
		// Retained evidence can carry an original private source title or
		// passage even after its journal event expired. A placement move does
		// not grant those original capabilities to the new audience.
		run.Citations = nil
		if run.Report != nil {
			report := *run.Report
			run.Report = &report
		}
		if run.Review != nil {
			review := *run.Review
			review.Findings = slices.Clone(review.Findings)
			run.Review = &review
		}
		hidden := append([]string{run.Project}, run.Within...)
		hidden = append(hidden, runs.SourcesOf(wire.Meta(run.Tag()))...)
		for _, old := range hidden {
			if old == "" {
				continue
			}
			run.Text = strings.ReplaceAll(run.Text, old, "[Private context]")
			run.Answer = strings.ReplaceAll(run.Answer, old, "[Private context]")
			run.Error = strings.ReplaceAll(run.Error, old, "[Private context]")
			run.Reason = strings.ReplaceAll(run.Reason, old, "[Private context]")
			run.Cause = strings.ReplaceAll(run.Cause, old, "[Private context]")
			if r := run.Report; r != nil {
				r.Summary = strings.ReplaceAll(r.Summary, old, "[Private context]")
				r.Note = strings.ReplaceAll(r.Note, old, "[Private context]")
				r.Details = strings.ReplaceAll(r.Details, old, "[Private context]")
			}
			if r := run.Review; r != nil {
				r.Summary = strings.ReplaceAll(r.Summary, old, "[Private context]")
				for i := range r.Findings {
					f := &r.Findings[i]
					f.Title, f.Body, f.Suggestion = strings.ReplaceAll(f.Title, old, "[Private context]"), strings.ReplaceAll(f.Body, old, "[Private context]"), strings.ReplaceAll(f.Suggestion, old, "[Private context]")
				}
			}
			if run.Outcome != nil {
				run.Outcome.Summary = strings.ReplaceAll(run.Outcome.Summary, old, "[Private context]")
				run.Outcome.NextAction = strings.ReplaceAll(run.Outcome.NextAction, old, "[Private context]")
				for i, decision := range run.Outcome.Decisions {
					run.Outcome.Decisions[i] = strings.ReplaceAll(decision, old, "[Private context]")
				}
			}
		}
		run.Project, run.Channel = th.Project, th.Channel
		run.Within = nil
		run.Input = nil
	}
	if rest, ok := strings.CutPrefix(run.TagID, "api-retry-"); ok && run.Origin == runs.OriginAPI && rest != run.ID {
		run.RetryOf = retryTarget(rest, run.Agent)
		run.TagID = "api-retry-" + run.ID
	}
	return run
}

func (p *Platform) ShownRuns(tenant string, list []runs.Run) []runs.Run {
	out := make([]runs.Run, len(list))
	for i, run := range list {
		out[i] = p.ShownRun(tenant, run)
	}
	return out
}

// ShownArtifact projects a file's operational placement while its original
// storage accounting attribution remains immutable.
func (p *Platform) ShownArtifact(tenant string, a artifacts.Artifact) artifacts.Artifact {
	original := a.Project
	a.Project = p.CurrentPlace(tenant, Place{Project: a.Project, Thread: a.Thread}).Project
	if original != "" && original != a.Project {
		a.Title = strings.ReplaceAll(a.Title, original, "published")
		a.Description = strings.ReplaceAll(a.Description, original, "[Previous project]")
		a.Preview = strings.ReplaceAll(a.Preview, original, "[Previous project]")
		a.SearchText = strings.ReplaceAll(a.SearchText, original, "[Previous project]")
	}
	return a
}

func (p *Platform) inboxProject(tenant string) func(inbox.Source) string {
	return func(source inbox.Source) string {
		at := Place{Project: source.Project, Thread: source.Thread}
		if at.Thread == "" && source.Run != "" {
			if run, err := p.Runs.Get(tenant, source.Run); err == nil {
				at = p.RunPlace(tenant, run)
			}
		}
		return p.CurrentPlace(tenant, at).Project
	}
}
