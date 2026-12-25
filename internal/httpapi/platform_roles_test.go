package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
)

// Event handlers can take ordinary work through the same routes as other agents.
func TestAnEventHandlerCanTakeOtherWork(t *testing.T) {
	f := newFixtureWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	admin := f.machine(t, "acme", everything...)
	want(t, f, admin, "POST", "/api/agents", helperSpec, http.StatusCreated)
	jobs := obj(want(t, f, admin, "GET", "/api/agents", "", http.StatusOK)["jobs"])
	for name, job := range map[string]string{
		platform.BuiltinEntry:       platform.JobCoordinator,
		platform.BuiltinApprover:    platform.JobSpecialist,
		platform.BuiltinHousekeeper: platform.JobSpecialist,
		"helper":                    platform.JobCustom,
	} {
		if jobs[name] != job {
			t.Errorf("%s's job = %v, want %s", name, jobs[name], job)
		}
	}
	for _, role := range []string{platform.BuiltinApprover, platform.BuiltinHousekeeper} {
		want(t, f, admin, "POST", "/api/schedules", `{"name":"nightly-`+role+`","expression":"0 2 * * *","agent":"`+role+`","text":"report"}`, http.StatusCreated)
		want(t, f, admin, "POST", "/api/clients", strings.Replace(slackApp("app-"+role, "A01"+strings.ToUpper(role[:3]), "svc-acme"), `"default_agent":"helper"`, `"default_agent":"`+role+`"`, 1), http.StatusCreated)
		rule := `"github":{"automations":[{"name":"triage","repository":"acme-` + role + `/app","event":"issues","action":"opened","agent":"` + role + `","instructions":"Triage it."}]},`
		want(t, f, admin, "POST", "/api/clients", `{"id":"gh-`+role+`","name":"gh","surface":"github","identity":{"owners":["acme-`+role+`"]},"default_agent":"helper","agents":["`+role+`"],`+rule+
			`"credentials":{"token":{"value":"`+botToken+`"},"signing_secret":{"value":"`+signingSecret+`"}}}`, http.StatusCreated)
	}
	// Any other agent is taken as before.
	want(t, f, admin, "POST", "/api/schedules", `{"name":"nightly","expression":"0 2 * * *","agent":"helper","text":"report"}`, http.StatusCreated)
}

// The usage report holds housekeeping: the daily ceiling, today's runs and
// spend, and each job's last 7 days, "naming" first.
func TestTheUsageReportHoldsHousekeeping(t *testing.T) {
	f := newFixture(t)
	admin := f.machine(t, "acme", everything...)
	h := obj(want(t, f, admin, "GET", "/api/usage", "", http.StatusOK)["housekeeping"])
	jobs, _ := h["jobs"].([]any)
	if h["daily_runs"] != float64(2000) || h["daily_spend_micros"] != float64(5_000_000) || h["today_runs"] != float64(0) || h["today_going"] != float64(0) || len(jobs) != 5 || obj(jobs[0])["job"] != platform.HousekeepingNaming {
		t.Fatalf("housekeeping = %v", h)
	}
	settings := want(t, f, admin, "GET", "/api/settings", "", http.StatusOK)
	if hk := obj(settings["housekeeping"]); hk["daily_runs"] != float64(2000) || hk["daily_spend_micros"] != float64(5_000_000) {
		t.Fatalf("settings' housekeeping = %v", settings["housekeeping"])
	}
}

// A session says who coordinates it: the agent that answers it, and where
// that is set.
func TestASessionSaysWhoCoordinatesIt(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	want(t, f, ana, "POST", "/api/agents", helperSpec, http.StatusCreated)
	s := want(t, f, ana, "POST", "/api/sessions", `{"agent":"helper","project":"~","text":"Plan the launch"}`, http.StatusCreated)
	if c := obj(s["coordinator"]); c["agent"] != "helper" || c["from"] != "thread" {
		t.Fatalf("coordinator = %v", s["coordinator"])
	}
}
