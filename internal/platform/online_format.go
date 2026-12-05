package platform

import (
	"strconv"

	"github.com/urmzd/saige/orchestration/event"

	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/runs"
)

// checkSubmittedReview assesses a run the host saved as asked for a review
// (wire.ShapeReview): it passes when the run made exactly one valid
// submit_review call, one the host accepted, and fails for none, for a
// second accepted call, or when only refused calls were made. A refused
// call (an approve the policy does not allow, arguments out of bounds) is
// one the model corrects, so it does not count. It reads the run's tool
// results and nothing else: the answer is prose and never a review. Any
// other run, a reply among them, is not checked, whatever its answer or its
// agent's instructions say.
func checkSubmittedReview(shape string, events []event.Envelope) (evals.Verdict, bool) {
	if shape != wire.ShapeReview {
		return evals.Verdict{}, false
	}
	accepted, refused := 0, 0
	for _, e := range events {
		done, ok := e.Data.(event.ToolDone)
		if !ok || done.Name != ToolSubmitReview || len(done.Parent) > 0 {
			continue
		}
		if done.Error != "" {
			refused++
			continue
		}
		accepted++
	}
	v := evals.Verdict{Check: "format", Passed: false}
	switch {
	case accepted == 1:
		v.Passed = true
	case accepted > 1:
		v.Reason = "The review was submitted " + strconv.Itoa(accepted) + " times; a run submits one"
	case refused > 0:
		v.Reason = "A review was asked for, and every submit_review call was refused"
	default:
		v.Reason = "A review was asked for, and the run did not submit one with submit_review"
	}
	return v, true
}

// onlineFormat checks a run asked for a review: its final shape is the one
// saved on its tag when it started, or a review once it called
// start_review, which its record holds. A retry is assessed as the run was
// asked, whatever its agent's instructions say now.
func (p *Platform) onlineFormat(run runs.Run) (evals.Verdict, bool) {
	shape := runShape(run)
	if shape != wire.ShapeReview {
		return evals.Verdict{}, false
	}
	events, err := p.Journal.Events(run.Tenant, []string{run.ID})
	if err != nil {
		return evals.Verdict{}, false
	}
	return checkSubmittedReview(shape, events)
}
