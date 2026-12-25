package httpapi

import (
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/alerts"
)

// suggestFor raises a suggestion about an agent in a workspace, as workspace
// maintenance does, for the people in who.
func suggestFor(t *testing.T, f *fixture, tenant, agent string, who ...string) alerts.Alert {
	t.Helper()
	a, raised, err := f.p.Alerts.Raise(tenant, "suggestion/agent.flagged/"+agent, alerts.Alert{
		Kind: alerts.Suggestion, Priority: alerts.Low, Severity: alerts.Warning, State: alerts.OpenState,
		Agent: agent, Title: "Helper: 1 flagged answer", Body: "Wrong 1", Action: "/agents/" + agent + "/evals",
		Who: who, At: time.Now(),
	})
	if err != nil || !raised {
		t.Fatalf("raise a suggestion about %s: %v, %v", agent, raised, err)
	}
	return a
}

// listsAlert reports whether a list of alerts holds one by its id.
func listsAlert(out map[string]any, id string) bool {
	return slices.ContainsFunc(sliceOf(out["alerts"]), func(a any) bool { return obj(a)["id"] == id })
}

// A suggestion is listed only for the people in its who, by subject or by
// role, whether or not they ask for their own alerts alone; nobody else is
// shown it.
func TestOnlyItsRecipientsSeeASuggestion(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	bob := f.person(t, "acme", "00u-bob", "Bob", "humagen-operators")
	vic := f.person(t, "acme", "00u-vic", "Vic", "humagen-viewers")
	mine := suggestFor(t, f, "acme", "helper", "00u-bob")
	admins := suggestFor(t, f, "acme", "scout", "role:admin")
	nobody := suggestFor(t, f, "acme", "hermit")
	for _, path := range []string{"/api/alerts", "/api/alerts?mine=true", "/api/alerts?source=suggestion", "/api/alerts?state=open&priority=low"} {
		for _, c := range []struct {
			name       string
			tok        string
			sees       []string
			doesNotSee []string
		}{
			{"bob, whom one is for", bob, []string{mine.ID}, []string{admins.ID, nobody.ID}},
			{"ana, an admin", ana, []string{admins.ID}, []string{mine.ID, nobody.ID}},
			{"vic, neither", vic, nil, []string{mine.ID, admins.ID, nobody.ID}},
		} {
			out := want(t, f, c.tok, "GET", path, "", http.StatusOK)
			for _, id := range c.sees {
				if !listsAlert(out, id) {
					t.Errorf("%s: %s does not list %s", path, c.name, id)
				}
			}
			for _, id := range c.doesNotSee {
				if listsAlert(out, id) {
					t.Errorf("%s: %s lists %s, which is not for them", path, c.name, id)
				}
			}
		}
	}
}

// Only the people a suggestion is for change or acknowledge it: anyone else
// gets 404, in the words of one that does not exist.
func TestOnlyItsRecipientsChangeASuggestion(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-operators")
	bob := f.person(t, "acme", "00u-bob", "Bob", "humagen-operators")
	adm := f.person(t, "acme", "00u-adm", "Adm", "humagen-admins")
	a := suggestFor(t, f, "acme", "helper", "00u-ana")
	path := "/api/alerts/" + a.ID
	for _, tok := range []string{bob, adm} {
		want(t, f, tok, "PATCH", path, `{"state":"resolved"}`, http.StatusNotFound)
		want(t, f, tok, "PATCH", path, `{"state":"open"}`, http.StatusNotFound)
		want(t, f, tok, "POST", path+"/ack", "", http.StatusNotFound)
	}
	_, missing := status(t, f, bob, "PATCH", "/api/alerts/al-999999", `{"state":"resolved"}`)
	_, hidden := status(t, f, bob, "PATCH", path, `{"state":"resolved"}`)
	if fmt.Sprint(missing) != fmt.Sprint(hidden) {
		t.Fatalf("a suggestion for someone else answers %v, a missing alert %v", hidden, missing)
	}
	if got := mustAlert(t, f, "acme", a.ID); !got.Open() {
		t.Fatalf("someone it is not for changed it: %+v", got)
	}
	week := time.Now().Add(7 * 24 * time.Hour).UTC().Format(time.RFC3339)
	if out := want(t, f, ana, "PATCH", path, fmt.Sprintf(`{"state":"snoozed","snoozed_until":%q}`, week), http.StatusOK); out["state"] != "snoozed" {
		t.Fatalf("snoozing = %v", out)
	}
	if _, dismissed, _ := f.p.Alerts.Dismissal("acme", a.Rule, time.Now()); dismissed {
		t.Fatal("a snooze kept a dismissal")
	}
	if out := want(t, f, ana, "POST", path+"/ack", "", http.StatusOK); out["state"] != "resolved" || out["acked_by_name"] != "Ana" {
		t.Fatalf("acknowledging = %v", out)
	}
	if d, dismissed, _ := f.p.Alerts.Dismissal("acme", a.Rule, time.Now()); !dismissed || d.By != "00u-ana" {
		t.Fatalf("acknowledging a suggestion kept %+v, %v", d, dismissed)
	}
}

// Resolving a suggestion keeps a dismissal for its key, opening it again
// (Undo) forgets it, and resolving again keeps it again.
func TestUndoForgetsTheDismissal(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-operators")
	a := suggestFor(t, f, "acme", "helper", "00u-ana")
	path := "/api/alerts/" + a.ID
	dismissal := func() bool {
		_, ok, err := f.p.Alerts.Dismissal("acme", a.Rule, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if out := want(t, f, ana, "PATCH", path, `{"state":"resolved"}`, http.StatusOK); out["state"] != "resolved" || !dismissal() {
		t.Fatalf("dismissing = %v, dismissal kept %v", out, dismissal())
	}
	if out := want(t, f, ana, "PATCH", path, `{"state":"open"}`, http.StatusOK); out["state"] != "open" || dismissal() {
		t.Fatalf("undo = %v, dismissal kept %v", out, dismissal())
	}
	if !listsAlert(want(t, f, ana, "GET", "/api/alerts?state=open", "", http.StatusOK), a.ID) {
		t.Fatal("undo did not open the suggestion again")
	}
	if want(t, f, ana, "PATCH", path, `{"state":"resolved"}`, http.StatusOK); !dismissal() {
		t.Fatal("dismissing again kept no dismissal")
	}
}

// The badge counts what waits on the caller in sessions, Urgent and Normal:
// a suggestion, Low and with no session, never counts.
func TestTheCountNeverIncludesASuggestion(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	before := want(t, f, ana, "GET", "/api/alerts/count", "", http.StatusOK)["waiting"]
	suggestFor(t, f, "acme", "helper", "00u-ana")
	suggestFor(t, f, "acme", "scout", "role:admin")
	if got := want(t, f, ana, "GET", "/api/alerts/count", "", http.StatusOK)["waiting"]; got != before {
		t.Fatalf("the count went from %v to %v with suggestions", before, got)
	}
}

// Another workspace's suggestion is not found: not listed, not changed, not
// acknowledged, even for a person of the same subject it names.
func TestAnotherTenantsSuggestionIsNotFound(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	elsewhere := f.person(t, "other", "00u-ana", "Ana", "humagen-admins")
	a := suggestFor(t, f, "acme", "helper", "00u-ana")
	if listsAlert(want(t, f, elsewhere, "GET", "/api/alerts", "", http.StatusOK), a.ID) {
		t.Fatal("another workspace lists the suggestion")
	}
	want(t, f, elsewhere, "PATCH", "/api/alerts/"+a.ID, `{"state":"resolved"}`, http.StatusNotFound)
	want(t, f, elsewhere, "POST", "/api/alerts/"+a.ID+"/ack", "", http.StatusNotFound)
	if _, dismissed, _ := f.p.Alerts.Dismissal("other", a.Rule, time.Now()); dismissed {
		t.Fatal("another workspace kept a dismissal")
	}
	if !listsAlert(want(t, f, ana, "GET", "/api/alerts", "", http.StatusOK), a.ID) || !mustAlert(t, f, "acme", a.ID).Open() {
		t.Fatal("the suggestion changed in its own workspace")
	}
}

// The agents list names the agents the builder tools may not change, and
// the workspace's settings carry suggestions, kept when a write leaves them
// out; a kind that does not exist is 400.
func TestTheAgentsListAndSettingsCarrySuggestions(t *testing.T) {
	f := newFixtureWith(t, platform.Config{PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	out := want(t, f, ana, "GET", "/api/agents", "", http.StatusOK)
	var protected []string
	for _, n := range sliceOf(out["protected"]) {
		protected = append(protected, n.(string))
	}
	if !slices.Contains(protected, platform.BuiltinEntry) || !slices.Contains(protected, platform.BuiltinApprover) || len(protected) != 2 {
		t.Fatalf("protected = %v", out["protected"])
	}
	settings := want(t, f, ana, "GET", "/api/settings", "", http.StatusOK)
	if s := obj(settings["suggestions"]); s["enabled"] != true || len(sliceOf(s["off"])) != 0 || s["off"] == nil {
		t.Fatalf("a new workspace's suggestions = %v", settings["suggestions"])
	}
	body := func(suggestions string) string {
		return `{"history":"recent","history_limit":12000,"title_agent":"","memory_agent":"","triage_agent":"","memory_auto_approve":false,"workspace_name":"","model_policies":[],"model_providers":[]` + suggestions + `}`
	}
	saved := want(t, f, ana, "PUT", "/api/settings", body(`,"suggestions":{"enabled":true,"off":["agent.flagged"]}`), http.StatusOK)
	if s := obj(saved["suggestions"]); len(sliceOf(s["off"])) != 1 {
		t.Fatalf("saved suggestions = %v", saved["suggestions"])
	}
	saved = want(t, f, ana, "PUT", "/api/settings", body(""), http.StatusOK)
	if s := obj(saved["suggestions"]); len(sliceOf(s["off"])) != 1 || sliceOf(s["off"])[0] != "agent.flagged" {
		t.Fatalf("a write that left suggestions out changed them to %v", saved["suggestions"])
	}
	want(t, f, ana, "PUT", "/api/settings", body(`,"suggestions":{"enabled":true,"off":["agent.bored"]}`), http.StatusBadRequest)
}

func mustAlert(t *testing.T, f *fixture, tenant, id string) alerts.Alert {
	t.Helper()
	a, err := f.p.Alerts.Alert(tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// A kind of suggestion a person muted stays out of their Alerts list, and
// out of nobody else's; they turn it on again with muted_suggestions, which
// names only kinds there are.
func TestAMutedKindStaysOutOfThatPersonsList(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	adm := f.person(t, "acme", "00u-adm", "Adm", "humagen-admins")
	a := suggestFor(t, f, "acme", "scout", "role:admin")
	out := want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","muted_suggestions":["agent.flagged"]}`, http.StatusOK)
	if got := sliceOf(out["muted_suggestions"]); len(got) != 1 || got[0] != "agent.flagged" {
		t.Fatalf("muted_suggestions = %v", out["muted_suggestions"])
	}
	if listsAlert(want(t, f, ana, "GET", "/api/alerts", "", http.StatusOK), a.ID) {
		t.Fatal("a muted kind is listed for the person who muted it")
	}
	if !listsAlert(want(t, f, adm, "GET", "/api/alerts", "", http.StatusOK), a.ID) {
		t.Fatal("one person's muting hid it from another admin")
	}
	want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","muted_suggestions":["agent.nope"]}`, http.StatusBadRequest)
	out = want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","muted_suggestions":[]}`, http.StatusOK)
	if got := sliceOf(out["muted_suggestions"]); len(got) != 0 {
		t.Fatalf("turned on, muted_suggestions = %v", got)
	}
	if !listsAlert(want(t, f, ana, "GET", "/api/alerts", "", http.StatusOK), a.ID) {
		t.Fatal("turned on again, the kind is still left out")
	}
}

// Turning one kind on again with unmute_suggestions leaves every other kind
// as it is when written: a kind muted since the caller read their
// preferences, by a third dismissal, stays muted.
func TestTurningOneKindOnKeepsAKindMutedSince(t *testing.T) {
	f := newFixture(t)
	ana := f.person(t, "acme", "00u-ana", "Ana", "humagen-admins")
	want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","muted_suggestions":["agent.flagged","agent.unused"]}`, http.StatusOK)
	// The console read [flagged, unused]; then a dismissal mutes another.
	if muted, err := f.p.Prefs.MuteSuggestion("acme", "00u-ana", "agent.no_manager"); err != nil || !muted {
		t.Fatalf("muted = %v, %v", muted, err)
	}
	out := want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","unmute_suggestions":["agent.flagged"]}`, http.StatusOK)
	if got := sliceOf(out["muted_suggestions"]); !slices.Equal(got, []any{"agent.unused", "agent.no_manager"}) {
		t.Fatalf("muted_suggestions = %v", got)
	}
	want(t, f, ana, "PUT", "/api/preferences", `{"theme":"system","accent":"blue","unmute_suggestions":["agent.nope"]}`, http.StatusBadRequest)
}
