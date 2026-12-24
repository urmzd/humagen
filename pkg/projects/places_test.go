package projects_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
)

func releases(open projects.Openness, people ...string) projects.Place {
	return projects.Place{Provider: projects.PlaceSlack, ID: "T1/C1", Name: "#releases", Slug: "slack-releases", Title: "Slack channel", Open: open, People: people}
}

func openPlaces(t *testing.T) *projects.Store {
	t.Helper()
	s, err := projects.Open(state.NewMemory())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func ensured(t *testing.T, s *projects.Store, in projects.Place) projects.Project {
	t.Helper()
	p, err := s.EnsurePlace("acme", in, "slack-app:T1", t0)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAPlaceHasOneProjectHoweverManyAskAtOnce(t *testing.T) {
	st := state.NewMemory()
	names := make([]string, 8)
	var wg sync.WaitGroup
	for i := range names {
		s, err := projects.Open(st)
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			p, err := s.EnsurePlace("acme", releases(projects.OpenPublic, "ana"), "slack-app:T1", t0)
			if err != nil {
				t.Error(err)
			}
			names[i] = p.Name
		})
	}
	wg.Wait()
	if len(slices.Compact(slices.Sorted(slices.Values(names)))) != 1 || names[0] != "slack-releases" {
		t.Fatalf("one channel was given %v", names)
	}
	s, err := projects.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	p, ok := s.MadeFor("acme", projects.PlaceSlack, "T1/C1")
	if !ok || p.Title != "#releases" || !slices.Equal(p.Members, []projects.Entry{{Who: projects.Everyone, Role: projects.Member}}) {
		t.Fatalf("a public channel's project = %+v", p)
	}
	if again := ensured(t, s, releases(projects.OpenPublic, "ben")); again.Version != p.Version {
		t.Fatal("a report that changes nothing wrote a version")
	}
}

func TestAPlacesProjectTakesAFreeNameAndNeverOneInUse(t *testing.T) {
	s := openPlaces(t)
	if _, err := s.Create("acme", projects.Project{Name: "slack-releases"}, admin, t0); err != nil {
		t.Fatal(err)
	}
	first := ensured(t, s, releases(projects.OpenPublic))
	if first.Name != "slack-releases-2" {
		t.Fatalf("it was named %q", first.Name)
	}
	if err := s.Delete("acme", first.Name, admin, t0, func(projects.Project) []string { return nil }); err != nil {
		t.Fatal(err)
	}
	if next := ensured(t, s, releases(projects.OpenPublic)); next.Name != "slack-releases-3" {
		t.Fatalf("a deleted project's name was taken again: %q", next.Name)
	}
	if _, err := s.Create("acme", projects.Project{Name: "Forged", MadeFor: &projects.MadeFor{Provider: projects.PlaceSlack, ID: "T1/C9"}}, admin, t0); !errors.Is(err, projects.ErrInvalid) {
		t.Fatalf("a caller said what place a project is made for: %v", err)
	}
}

func TestAPrivatePlacesProjectIsItsPeoples(t *testing.T) {
	s := openPlaces(t)
	in := releases(projects.OpenPrivate, "ana", "ben")
	in.Whole = true
	p := ensured(t, s, in)
	member := func(who ...string) (out []projects.Entry) {
		for _, w := range who {
			out = append(out, projects.Entry{Who: w, Role: projects.Member})
		}
		return out
	}
	if !p.MadeFor.Private || !slices.Equal(p.Members, member("ana", "ben")) {
		t.Fatalf("a private channel's project = %+v", p.Members)
	}
	// Someone an administrator added stays, and so does a role they gave.
	p, err := s.Update("acme", p.Name, p.Version, admin, t0, func(p *projects.Project) error {
		p.Members = []projects.Entry{{Who: "ana", Role: projects.Owner}, {Who: "ben", Role: projects.Member}, {Who: "eve", Role: projects.Viewer}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	in.People = []string{"cat"}
	p = ensured(t, s, in)
	if want := []projects.Entry{{Who: "ana", Role: projects.Owner}, {Who: "eve", Role: projects.Viewer}, {Who: "cat", Role: projects.Member}}; !slices.Equal(p.Members, want) {
		t.Fatalf("members after ana and ben left = %v, want %v", p.Members, want)
	}
	// Who asked is in the channel, whoever else is: nobody goes for not being named.
	in.People, in.Whole, in.Open = []string{"dan"}, false, projects.OpenUnknown
	if p = ensured(t, s, in); len(p.Members) != 4 {
		t.Fatalf("a partial report removed someone: %v", p.Members)
	}
	// Changed by hand, it is not opened to everyone with the channel.
	if p = ensured(t, s, releases(projects.OpenPublic)); !p.MadeFor.Private || len(p.Members) != 4 {
		t.Fatalf("members someone chose were opened: %v", p.Members)
	}
}

func TestAPlacesProjectOpensAndClosesWithIt(t *testing.T) {
	s := openPlaces(t)
	everyone := []projects.Entry{{Who: projects.Everyone, Role: projects.Member}}
	if p := ensured(t, s, releases(projects.OpenUnknown, "ana")); !p.MadeFor.Private {
		t.Fatal("a channel nothing is known of was opened to everyone")
	}
	if p := ensured(t, s, releases(projects.OpenPublic, "ana")); p.MadeFor.Private || !slices.Equal(p.Members, everyone) {
		t.Fatalf("a channel now known to be public = %v", p.Members)
	}
	if p := ensured(t, s, releases(projects.OpenUnknown, "ben")); p.MadeFor.Private || !slices.Equal(p.Members, everyone) {
		t.Fatalf("a report that says nothing closed it: %v", p.Members)
	}
	if p := ensured(t, s, releases(projects.OpenPrivate, "ben")); !p.MadeFor.Private || !slices.Equal(p.Members, []projects.Entry{{Who: "ben", Role: projects.Member}}) {
		t.Fatalf("a channel made private = %v", p.Members)
	}
}

func TestAPlacesProjectFollowsItsNameUntilSomeoneTitlesIt(t *testing.T) {
	s := openPlaces(t)
	unnamed := releases(projects.OpenPublic)
	unnamed.Name, unnamed.Slug = "", "slack-channel"
	if p := ensured(t, s, unnamed); p.Title != "Slack channel" {
		t.Fatalf("title = %q", p.Title)
	}
	p := ensured(t, s, releases(projects.OpenPublic))
	if p.Title != "#releases" || p.Name != "slack-channel" {
		t.Fatalf("once named = %q (%q)", p.Title, p.Name)
	}
	if _, err := s.Update("acme", p.Name, p.Version, admin, t0, func(p *projects.Project) error { p.Title = "Shipping"; return nil }); err != nil {
		t.Fatal(err)
	}
	renamed := releases(projects.OpenPublic)
	renamed.Name = "#ship"
	if p := ensured(t, s, renamed); p.Title != "Shipping" || p.MadeFor.Name != "#ship" {
		t.Fatalf("a title someone chose = %q for %q", p.Title, p.MadeFor.Name)
	}
}

// Under a project of its members alone, a public channel's project is open to
// no one but them, and whoever asks there joins it. Someone taken out by hand
// stays out.
func TestAPlacesProjectIsNoMoreOpenThanTheOneAboveIt(t *testing.T) {
	s := openPlaces(t)
	if _, err := s.Create("acme", projects.Project{Name: "field", Members: []projects.Entry{{Who: "ana", Role: projects.Owner}}}, admin, t0); err != nil {
		t.Fatal(err)
	}
	for _, open := range []projects.Openness{projects.OpenPublic, projects.OpenAsParent} {
		in := releases(open, "cy")
		in.ID, in.Slug, in.Parent, in.Asker = "T1/C-"+string(open), "slack-"+string(open), "field", "ben"
		p := ensured(t, s, in)
		if p.MadeFor.Private || !slices.Equal(p.Members, []projects.Entry{{Who: "ben", Role: projects.Member}}) {
			t.Fatalf("%s: a project under a members' one = %+v", open, p)
		}
		p, err := s.Update("acme", p.Name, p.Version, admin, t0, func(p *projects.Project) error { p.Members = []projects.Entry{}; return nil })
		if err != nil {
			t.Fatal(err)
		}
		if again := ensured(t, s, in); len(again.Members) != 0 {
			t.Fatalf("%s: someone taken out by hand is back: %+v", open, again.Members)
		}
	}
}

// A project holds only so many people. Of a private channel with more, those
// who ask there join, while there is room.
func TestAPrivatePlaceWithTooManyPeopleTakesWhoAsks(t *testing.T) {
	s, err := projects.Open(state.NewMemory(), projects.WithCaps(projects.Caps{Projects: 5, Personal: 5, Homes: 5, Members: 2, ChannelMembers: 2}))
	if err != nil {
		t.Fatal(err)
	}
	in := releases(projects.OpenPrivate, "ana", "ben", "cy")
	for _, who := range []string{"cy", "ben", "ana"} {
		in.Asker = who
		ensured(t, s, in)
	}
	p, _ := s.MadeFor("acme", projects.PlaceSlack, "T1/C1")
	if want := []projects.Entry{{Who: "cy", Role: projects.Member}, {Who: "ben", Role: projects.Member}}; !slices.Equal(p.Members, want) {
		t.Fatalf("its members = %+v", p.Members)
	}
}

func TestAnArchivedPlacesProjectIsLeftAlone(t *testing.T) {
	s := openPlaces(t)
	p := ensured(t, s, releases(projects.OpenPublic))
	p, err := s.Update("acme", p.Name, p.Version, admin, t0, func(p *projects.Project) error { p.Archived = true; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if got := ensured(t, s, releases(projects.OpenPrivate, "ana")); !got.Archived || got.Version != p.Version {
		t.Fatalf("an archived project = %+v", got)
	}
}

func TestPlaceSlugs(t *testing.T) {
	for want, parts := range map[string][]string{
		"slack-releases":      {"slack", "#releases"},
		"github-acme-app-ios": {"github", "Acme/app.iOS"},
		"slack":               {"slack", "日本語"},
	} {
		if got := projects.PlaceSlug(parts...); got != want || !projects.ValidName(got) {
			t.Errorf("PlaceSlug(%v) = %q, want %q", parts, got, want)
		}
	}
}
