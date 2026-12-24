package httpapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
)

// A project's schedules list offers its Weekly Update, and the workspace's
// list the caller's Weekly Brief: each a whole schedule of the entry agent
// that POST /api/schedules takes as it is, and each left out once made, or
// for anyone who may not make it. A Weekly Update posts in its project and
// holds every post for the project's owners (agent_posts: review), which
// run now carries and an edit that leaves it out keeps.
func TestPresetsAreSchedulesMadeWithOnePress(t *testing.T) {
	f := newFixtureWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	t.Cleanup(f.p.WaitMaintenance)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-operators")
	vic := f.person(t, "acme", "00u-vic", "Vic", "humagen-viewers")
	want(t, f, ana, "GET", "/api/agents", "", http.StatusOK)
	want(t, f, ana, "POST", "/api/projects", `{"name":"Field"}`, http.StatusCreated)

	contract := loadSpec(t).component(t, "SchedulePreset")
	preset := func(tok, query, kind string) map[string]any {
		t.Helper()
		list := want(t, f, tok, "GET", "/api/schedules"+query, "", http.StatusOK)
		presets, ok := list["presets"].([]any)
		switch {
		case !ok:
			t.Fatalf("GET /api/schedules%s has no presets: %v", query, list)
		case kind == "" && len(presets) != 0:
			t.Fatalf("GET /api/schedules%s offers %v", query, presets)
		case kind == "":
			return nil
		case len(presets) != 1 || obj(presets[0])["kind"] != kind:
			t.Fatalf("GET /api/schedules%s offers %v, want %s", query, presets, kind)
		}
		if err := contract.Validate(presets[0]); err != nil {
			t.Fatalf("the %s preset is not the contract's: %v", kind, err)
		}
		return obj(obj(presets[0])["schedule"])
	}
	when := regexp.MustCompile(`^([1-9]|[1-5][0-9]) 8 \* \* 1$`)

	update := preset(ana, "?project=Field", "weekly_update")
	text, _ := update["text"].(string)
	if !regexp.MustCompile(`^field-weekly-update-[0-9a-f]{8}$`).MatchString(update["name"].(string)) || !when.MatchString(update["expression"].(string)) ||
		update["expression"] == "30 8 * * 1" || update["agent"] != platform.BuiltinEntry || update["project"] != "Field" || update["deliver"] != "project" ||
		update["agent_posts"] != "review" || update["description"] != "Weekly update" || !strings.Contains(text, "project_changes") || !strings.Contains(text, "NONE") {
		t.Fatalf("the Weekly Update = %v", update)
	}
	// Neither the workspace itself, whose runs project_changes cannot read,
	// nor a viewer, who may make no schedule, is offered one.
	preset(ana, "?project=~", "")
	preset(vic, "?project=Field", "")
	preset(vic, "", "")

	body, _ := json.Marshal(update)
	made := want(t, f, ana, "POST", "/api/schedules", string(body), http.StatusCreated)
	if made["agent_posts"] != "review" || made["deliver"] != "project" || made["project"] != "Field" {
		t.Fatalf("the Weekly Update as made = %v", made)
	}
	preset(ana, "?project=Field", "")

	brief := preset(ana, "", "weekly_brief")
	text, _ = brief["text"].(string)
	if !regexp.MustCompile(`^weekly-brief-[0-9a-f]{8}$`).MatchString(brief["name"].(string)) || !when.MatchString(brief["expression"].(string)) ||
		brief["agent"] != platform.BuiltinEntry || brief["project"] != nil || brief["deliver"] != "inbox" || brief["agent_posts"] != nil ||
		brief["description"] != "Weekly brief" || !strings.Contains(text, "runs_summary") || !strings.Contains(text, "NONE") {
		t.Fatalf("the Weekly Brief = %v", brief)
	}
	body, _ = json.Marshal(brief)
	want(t, f, ana, "POST", "/api/schedules", string(body), http.StatusCreated)
	preset(ana, "", "")

	// Run now carries the hold, as the clock does.
	name := made["name"].(string)
	run := want(t, f, ana, "POST", "/api/schedules/"+name+"/run", "", http.StatusAccepted)
	held, err := f.p.Runs.Get("acme", run["id"].(string))
	if err != nil || wire.Meta(held.Tag())[platform.MetaAgentPosts] != "review" {
		t.Fatalf("run now of a Weekly Update does not hold its post: %v", err)
	}

	// Only review, and only for a schedule that posts in its project.
	want(t, f, ana, "POST", "/api/schedules", `{"name":"posts-publish","expression":"0 9 * * 1","agent":"humagen","text":"t","project":"Field","deliver":"project","agent_posts":"publish"}`, http.StatusBadRequest)
	want(t, f, ana, "POST", "/api/schedules", `{"name":"posts-nowhere","expression":"0 9 * * 1","agent":"humagen","text":"t","project":"Field","agent_posts":"review"}`, http.StatusBadRequest)
	// An edit that leaves it out keeps it while the schedule posts there,
	// and one that stops posting there lets it go.
	kept := want(t, f, ana, "PUT", "/api/schedules/"+name, `{"expression":"0 9 * * 1","agent":"humagen","text":"t","project":"Field","deliver":"project"}`, http.StatusOK)
	if kept["agent_posts"] != "review" {
		t.Fatalf("an edit that left agent_posts out dropped it: %v", kept)
	}
	dropped := want(t, f, ana, "PUT", "/api/schedules/"+name, `{"expression":"0 9 * * 1","agent":"humagen","text":"t","project":"Field"}`, http.StatusOK)
	if dropped["agent_posts"] != nil {
		t.Fatalf("a schedule that posts nowhere holds its posts: %v", dropped)
	}
}
