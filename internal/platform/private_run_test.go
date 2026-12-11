package platform_test

import (
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/feedback"
	"github.com/urmzd/humagen/pkg/library"
	"github.com/urmzd/humagen/pkg/runs"
)

// A run told a person's own skill is private as a run that read private
// context is: rated up, its ask is not filed for routing.
func TestARunToldAPersonalSkillIsNotFiledForRouting(t *testing.T) {
	c := &cast{says: map[string][][]sdktypes.Delta{"lead": {say("Done.")}}}
	p := loading(t, c, nil, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 4}})
	publishSkill(t, p, admin.Subject, library.Scope{Kind: "personal", Subject: admin.Subject}, "my-notes", "MY OWN NOTES", nil)
	first, err := p.Converse(t.Context(), tenant, platform.Turn{ID: "private-ask", Agent: "lead", Text: "$my-notes draft the quarterly plan", NamesSkills: true, Actor: platform.ActorOf(admin)})
	if err != nil {
		t.Fatal(err)
	}
	run := await(t, p, first.ID, runs.Completed)
	if got := pinnedNames(t, run); len(got) != 1 || got[0] != "my-notes" {
		t.Fatalf("the run was pinned with %v", got)
	}
	if _, err := p.Feedback.Save(tenant, feedback.Record{Run: run.ID, Subject: admin.Subject, Rating: "up"}); err != nil {
		t.Fatal(err)
	}
	p.RefreshGoodAsk(tenant, run.ID)
	asks, err := p.GoodAsks.All(tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(asks["lead"]) != 0 {
		t.Fatalf("a run told a personal skill was filed for routing: %v", asks["lead"])
	}
}
