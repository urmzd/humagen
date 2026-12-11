package platform

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/runs"
)

// ProjectActionItems pages through the project's source threads, most recently
// active first. The assignment ledger holds each dispatched item's state.
type ProjectActionItems struct {
	Items []ProjectActionItem `json:"items"`
	Next  string              `json:"next"`
}

// The kinds of action item: a next action a run recorded, and a failed run a
// person reported as a bug.
const (
	ActionNext = "next_action"
	ActionBug  = "bug"
)

type ProjectActionItem struct {
	ID string `json:"id"`
	// Kind is ActionNext or ActionBug.
	Kind      string               `json:"kind"`
	SourceRun string               `json:"source_run"`
	Thread    string               `json:"thread"`
	Title     string               `json:"title"`
	Text      string               `json:"text"`
	Agent     string               `json:"agent,omitempty"`
	State     operations.WorkState `json:"state,omitempty"`
	RunStatus runs.Status          `json:"run_status,omitempty"`
	CanStart  bool                 `json:"can_start"`
	// Proposed says the agent proposed it among further follow-ups
	// (next_actions), beside the one next action it recorded.
	Proposed bool `json:"proposed,omitempty"`
	// A bug's report: who reported it and when, what they added, and the
	// details the report form showed (runs.Report).
	ReportedBy string    `json:"reported_by,omitempty"`
	ReportedAt time.Time `json:"reported_at,omitzero"`
	Note       string    `json:"note,omitempty"`
	Details    string    `json:"details,omitempty"`
}

// bugOf is the action item a failed run's report is: one per run, so a
// second report of the same run is the same item.
func bugOf(run runs.Run) (ProjectActionItem, bool) {
	if run.Status != runs.Failed || run.Report == nil || IsEvaluation(run) || run.Origin == runs.OriginSystem {
		return ProjectActionItem{}, false
	}
	sum := sha256.Sum256([]byte(run.Project + "\x00" + run.ID))
	var state operations.WorkState
	if run.Report.Done {
		state = operations.Result
	}
	return ProjectActionItem{
		State: state, ID: "project-bug-" + hex.EncodeToString(sum[:16]), Kind: ActionBug,
		Text: run.Report.Summary, Thread: run.Thread, SourceRun: run.ID,
		ReportedAt: run.Report.At, Note: run.Report.Note, Details: run.Report.Details,
	}, true
}

// actionsOf are the action items a run recorded: its next action first, then
// the further follow-ups it proposed (at most runs.MaxNextActions), each once.
func actionsOf(run runs.Run) []ProjectActionItem {
	if bug, ok := bugOf(run); ok {
		return []ProjectActionItem{bug}
	}
	if run.Status != runs.Completed || run.Outcome == nil || IsEvaluation(run) ||
		run.Origin == runs.OriginSystem || wire.Meta(run.Tag())[metaAssignment] != "" {
		return nil
	}
	var out []ProjectActionItem
	seen := map[string]bool{}
	add := func(text string, proposed bool) {
		text = strings.TrimSpace(text)
		if text == "" {
			return
		}
		// Repeating the same next action in a thread keeps its assignment.
		sum := sha256.Sum256([]byte(run.Project + "\x00" + run.Thread + "\x00" + strings.Join(strings.Fields(text), " ")))
		id := "project-action-" + hex.EncodeToString(sum[:16])
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, ProjectActionItem{ID: id, Kind: ActionNext, Text: text, Thread: run.Thread, SourceRun: run.ID, Proposed: proposed})
	}
	add(run.Outcome.NextAction, false)
	for i, text := range run.Outcome.NextActions {
		if i == runs.MaxNextActions {
			break
		}
		add(text, true)
	}
	return out
}

func (p *Platform) ProjectActions(who auth.Principal, project, before string) (ProjectActionItems, error) {
	project = projects.NameOf(project)
	seer := p.Seer(who).Snapshot()
	if !who.Can(auth.ProjectsRead) || !who.Can(auth.RunsRead) || !p.HasProject(who.Tenant, project) || !seer.Project(project) {
		return ProjectActionItems{}, projects.ErrNotFound
	}
	recs, next, err := p.threadPage(who.Tenant, runs.ThreadQuery{Projects: []string{project}, Before: before, Limit: 24}, seer, nil)
	if err != nil {
		return ProjectActionItems{}, err
	}
	ids := make([]string, len(recs))
	for i, th := range recs {
		ids[i] = th.ID
	}
	turns, err := p.Runs.Conversations(who.Tenant, ids)
	if err != nil {
		return ProjectActionItems{}, err
	}
	out := ProjectActionItems{Items: []ProjectActionItem{}, Next: next}
	for _, th := range recs {
		canPost := who.Can(auth.RunsWrite) && p.MayPost(who, Place{Project: project, Thread: th.ID}) == nil
		list := turns[th.ID]
		seen := map[string]bool{}
		for i := len(list) - 1; i >= 0; i-- {
			run := list[i]
			if !seer.Run(run) {
				continue
			}
			shown := p.ShownRun(who.Tenant, run)
			for _, item := range actionsOf(shown) {
				if seen[item.ID] {
					continue
				}
				seen[item.ID] = true
				item.Title = th.Title
				if item.Title == "" {
					item.Title = shown.Text
				}
				if shown.Report != nil {
					item.ReportedBy = p.NameOf(who.Tenant, shown.Report.By)
				}
				item.CanStart = canPost && item.State != operations.Result
				if assigned, ok, err := p.Operations.Assignment(who.Tenant, item.ID); err != nil {
					return ProjectActionItems{}, err
				} else if ok {
					item = p.projectActionStatus(who, item, assigned)
				}
				out.Items = append(out.Items, item)
			}
		}
	}
	return out, nil
}

func (p *Platform) projectActionStatus(who auth.Principal, item ProjectActionItem, a operations.Assignment) ProjectActionItem {
	if item.State != operations.Result {
		item.State = a.State
	}
	item.CanStart = item.CanStart && (a.Owner == who.Subject || who.Can(auth.ProjectsGovern)) &&
		(a.State == operations.Accepted || a.State == operations.Requested || a.State == operations.Blocked)
	if p.SeesAssignment(who, a) {
		item.Agent = a.Agent
		if run, err := p.Runs.Get(who.Tenant, a.RunID); err == nil && p.Seer(who).Run(run) {
			item.RunStatus = run.Status
		}
	} else {
		item.CanStart = false
	}
	return item
}

// StartProjectAction converts a recorded next action to a manual assignment
// in the same thread. The deterministic ID prevents duplicate assignments.
// itemID names which of the run's items; empty is its next action.
func (p *Platform) StartProjectAction(ctx context.Context, who auth.Principal, project, source, itemID, agent string) (ProjectActionItem, error) {
	project = projects.NameOf(project)
	sourceRun, err := p.Runs.Get(who.Tenant, source)
	if err != nil || !who.Can(auth.ProjectsRead) || !who.Can(auth.RunsRead) ||
		!p.Seer(who).Run(sourceRun) || !who.Can(auth.RunsWrite) {
		return ProjectActionItem{}, operations.ErrNotFound
	}
	if sourceRun.Thread == "" {
		return ProjectActionItem{}, operations.ErrNotFound
	}
	th, err := p.Threads.Get(who.Tenant, sourceRun.Thread)
	if err != nil || th.Project != project || th.Archive != nil {
		return ProjectActionItem{}, operations.ErrNotFound
	}
	shown := shownRun(sourceRun, th, nil)
	var item ProjectActionItem
	ok := false
	for _, each := range actionsOf(shown) {
		if itemID == "" && each.Kind == ActionNext && !each.Proposed || each.ID == itemID {
			item, ok = each, true
			break
		}
	}
	if !ok || item.State == operations.Result {
		return ProjectActionItem{}, operations.ErrNotFound
	}
	if err := p.MayPost(who, Place{Project: project, Thread: th.ID}); err != nil {
		return ProjectActionItem{}, err
	}
	item.Title = th.Title
	if item.Title == "" {
		item.Title = shown.Text
	}
	item.CanStart = true
	agent = wire.NormalizeName(agent)
	a, exists, err := p.Operations.Assignment(who.Tenant, item.ID)
	if err != nil {
		return ProjectActionItem{}, err
	}
	if !exists {
		a, err = p.SetAssignment(ctx, who, operations.Assignment{
			ID: item.ID, Agent: agent, Project: project, Thread: item.Thread, Owner: who.Subject,
			Goal: actionGoal(item), DoneWhen: actionDoneWhen(item),
			State: operations.Requested, Trigger: operations.ManualTrigger,
		}, 0)
		if errors.Is(err, operations.ErrConflict) {
			a, err = p.Assignment(who, item.ID)
		}
		if err != nil {
			return ProjectActionItem{}, err
		}
	}
	if a.Agent != agent || a.Project != project || a.Thread != item.Thread ||
		strings.Join(strings.Fields(a.Goal), " ") != strings.Join(strings.Fields(actionGoal(item)), " ") {
		return ProjectActionItem{}, operations.ErrConflict
	}
	if !p.SeesAssignment(who, a) {
		return ProjectActionItem{}, operations.ErrNotFound
	}
	if a.State != operations.Result {
		if _, err := p.RunAssignment(ctx, who, a.ID); err != nil {
			return ProjectActionItem{}, err
		}
		a, err = p.Assignment(who, a.ID)
		if err != nil {
			return ProjectActionItem{}, err
		}
	}
	return p.projectActionStatus(who, item, a), nil
}

// actionGoal is what an agent sent an action item is asked to do: a next
// action's own words, or a bug's report with what its reporter added.
func actionGoal(item ProjectActionItem) string {
	if item.Kind != ActionBug {
		return item.Text
	}
	goal := "Find why this run failed and what would fix it: " + item.Text
	if item.Note != "" {
		goal += "\n\nThe reporter added: " + item.Note
	}
	if item.Details != "" {
		goal += "\n\n" + item.Details
	}
	return goal
}

func actionDoneWhen(item ProjectActionItem) string {
	if item.Kind == ActionBug {
		return "Report the cause of the failure and the change that would fix it."
	}
	return "Complete the requested next action and report the result."
}

// RunReport is what a person says when they report a failed run.
type RunReport struct {
	Summary string `json:"summary"`
	Note    string `json:"note,omitempty"`
	Details string `json:"details,omitempty"`
}

// ReportRun files a failed run as a bug in its project's action items, where
// the people who may read its conversation see it. A run is reported once:
// a second report returns the first, with false. Nothing leaves the
// workspace: the report is kept on the run's own record.
func (p *Platform) ReportRun(who auth.Principal, runID string, r RunReport) (ProjectActionItem, bool, error) {
	run, err := p.Runs.Get(who.Tenant, runID)
	if err != nil || !p.Seer(who).Run(run) {
		return ProjectActionItem{}, false, runs.ErrNotFound
	}
	if run.Status != runs.Failed {
		return ProjectActionItem{}, false, fmt.Errorf("%w: %w", ErrAction, runs.ErrNotFailed)
	}
	if IsEvaluation(run) || run.Origin == runs.OriginSystem || run.Thread == "" {
		return ProjectActionItem{}, false, fmt.Errorf("%w: only a turn in a conversation is reported", ErrAction)
	}
	kept, added, err := p.Runs.RecordReport(who.Tenant, run.ID, runs.Report{
		By: who.Subject, At: p.now(), Summary: strings.TrimSpace(r.Summary),
		Note: strings.TrimSpace(r.Note), Details: strings.TrimSpace(r.Details),
	})
	if errors.Is(err, runs.ErrInvalidReport) {
		return ProjectActionItem{}, false, fmt.Errorf("%w: a report is a summary of at most %d bytes, a note of at most %d and details of at most %d", ErrAction, runs.MaxReportSummary, runs.MaxReportNote, runs.MaxReportDetails)
	}
	if err != nil {
		return ProjectActionItem{}, false, err
	}
	run.Report = &kept
	shown := p.ShownRun(who.Tenant, run)
	item, _ := bugOf(shown)
	item.Title = shown.Text
	if th, err := p.Threads.Get(who.Tenant, run.Thread); err == nil && th.Title != "" {
		item.Title = th.Title
	}
	item.ReportedBy = p.NameOf(who.Tenant, kept.By)
	return item, added, nil
}

// CloseProjectBug marks a reported bug done for everyone who can read its
// source. The same conversation permission used to assign it allows closure.
func (p *Platform) CloseProjectBug(who auth.Principal, project, source string) error {
	project = projects.NameOf(project)
	run, err := p.Runs.Get(who.Tenant, source)
	if err != nil || run.Report == nil || !who.Can(auth.RunsRead) || !who.Can(auth.ProjectsRead) ||
		!who.Can(auth.RunsWrite) || !p.Seer(who).Run(run) {
		return operations.ErrNotFound
	}
	th, err := p.Threads.Get(who.Tenant, run.Thread)
	if err != nil || th.Project != project || th.Archive != nil {
		return operations.ErrNotFound
	}
	if err := p.MayPost(who, Place{Project: project, Thread: th.ID}); err != nil {
		return err
	}
	return p.Runs.CloseReport(who.Tenant, source)
}
