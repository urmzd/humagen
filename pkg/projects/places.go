package projects

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Where a place a project is made for lives.
const (
	PlaceSlack  = "slack"
	PlaceGitHub = "github"
)

// MadeFor is the outside place a project was made for: a Slack channel or a
// GitHub repository whose conversations had no project yet (EnsurePlace).
// What starts there is filed here until someone links the place to another
// project, or archives this one. It goes with the project when the project
// moves.
type MadeFor struct {
	// Provider is PlaceSlack or PlaceGitHub.
	Provider string `json:"provider"`
	// ID is the place, as its provider names it: a Slack team and channel
	// ("T0TEAM/C0TEAM") or a repository ("acme/app", in lower case). A Slack
	// team alone, or "" on GitHub, is the project the others are kept under.
	ID string `json:"id,omitempty"`
	// Name is what people call it there, as last reported: "#releases", or
	// "acme/app". The project's title follows it until a person changes one.
	Name string `json:"name,omitempty"`
	// Private is a place not everyone in the workspace can open, or not
	// known to be one. Its project is read by its members alone.
	Private bool `json:"private,omitempty"`
	// People are the members the place itself gave the project: who is in
	// it there. Members added by hand are not among them.
	People []string `json:"people,omitempty"`
}

func (m MadeFor) clone() MadeFor {
	m.People = slices.Clone(m.People)
	return m
}

func (m MadeFor) is(o MadeFor) bool { return m.Provider == o.Provider && m.ID == o.ID }

func samePlace(a, b *MadeFor) bool {
	return a == nil && b == nil || a != nil && b != nil && a.is(*b) && a.Name == b.Name && a.Private == b.Private && slices.Equal(a.People, b.People)
}

func (m MadeFor) validate() error {
	if m.Provider != PlaceSlack && m.Provider != PlaceGitHub || len(m.ID) > 256 || !oneLine(m.ID) || len(m.Name) > 256 || !oneLine(m.Name) {
		return fmt.Errorf("%w: a project is made for a Slack channel or a GitHub repository", ErrInvalid)
	}
	return nil
}

// Openness is who can open a place, as far as its connector could tell.
type Openness string

const (
	// OpenUnknown is a place nothing was reported of. It is held to be
	// private, and never changes what an earlier report said.
	OpenUnknown Openness = ""
	// OpenAsParent is a place whose own members nothing can be asked of, and
	// whose work was always filed where others read it. A new project for it
	// is as open as the one it is made under, and an earlier report stands.
	OpenAsParent Openness = "as_parent"
	OpenPublic   Openness = "public"
	OpenPrivate  Openness = "private"
)

// Place is an outside place as its connector verified it, for EnsurePlace.
type Place struct {
	Provider, ID, Name string
	// Slug is what the project's name is made from.
	Slug string
	// Title is the project's until it has a Name.
	Title string
	// Parent is the project a new one is made under.
	Parent string
	Open   Openness
	// Asker is who wrote there, by subject, so who is in it for certain.
	Asker string
	// People are who else is in it, and Whole whether that is everyone in
	// it a subject is known for.
	People []string
	Whole  bool
}

// MadeFor returns the project made for a place, archived or not.
func (s *Store) MadeFor(tenantName, provider, id string) (Project, bool) {
	snap, err := s.read(tenantName)
	if err != nil {
		return Project{}, false
	}
	p, ok := snap.t.madeFor(MadeFor{Provider: provider, ID: id})
	return p.clone(), ok
}

func (t *tenant) madeFor(m MadeFor) (Project, bool) {
	for _, p := range t.projects {
		if p.MadeFor != nil && p.MadeFor.is(m) {
			return p, true
		}
	}
	return Project{}, false
}

// EnsurePlace returns the project made for a place, making it on the first
// call, and brings what the place decides up to date: its name, whether it is
// private, and who is in it. Nobody owns a project made this way; owners
// above it do. Two processes that make one place's project at once make one,
// as with a person's own (EnsurePersonal). A project that is archived, or that
// the platform file manages, is returned as it is.
func (s *Store) EnsurePlace(tenantName string, in Place, by string, at time.Time) (Project, error) {
	want := MadeFor{Provider: in.Provider, ID: in.ID, Name: in.Name}
	if err := want.validate(); err != nil {
		return Project{}, err
	}
	in.People = slices.Clone(in.People)
	if in.Asker != "" {
		in.People = append(in.People, in.Asker)
	}
	slices.Sort(in.People)
	in.People = slices.Compact(in.People)
	var out Project
	for {
		snap, err := s.read(tenantName)
		if err != nil {
			return Project{}, err
		}
		have, ok := snap.t.madeFor(want)
		if !ok {
			return s.makePlace(tenantName, in, want, by, at)
		}
		if have.Archived || have.Managed != "" {
			return have.clone(), nil
		}
		most := s.capsOf(tenantName).Members
		out, err = s.update(tenantName, have.Name, have.Version, Writer{By: by}, at, Updated, func(p *Project) error {
			parent, _ := snap.tree.Get(p.Parent)
			settlePlace(p, in, parent, most)
			return nil
		})
		if !errors.Is(err, ErrVersion) && !errors.Is(err, ErrNotFound) {
			return out, err
		}
	}
}

// makePlace makes a place's project under the first free name its slug
// gives. A deleted project's name is passed over: its old conversations are
// not this place's.
func (s *Store) makePlace(tenantName string, in Place, want MadeFor, by string, at time.Time) (Project, error) {
	want.Private = in.Open != OpenPublic && in.Open != OpenAsParent
	most := s.capsOf(tenantName).Members
	snap, err := s.read(tenantName)
	if err != nil {
		return Project{}, err
	}
	parent, _ := snap.tree.Get(in.Parent)
	p := Project{Title: placeTitle(in.Name, in.Title), Kind: Team, Parent: in.Parent, Experts: []Expert{}, MadeFor: &want}
	p.Members = []Entry{}
	if !want.Private {
		p.Members = limitOpenness(DefaultMembers(Team, ""), parent)
	}
	joinPlace(&p, in, most)
	s.mu.Lock()
	defer s.mu.Unlock()
	const names = 50
	for n := 1; ; n++ {
		p.Name = in.Slug
		if n > 1 {
			p.Name = in.Slug + "-" + strconv.Itoa(n)
		}
		out, err := retry(func() (Project, error) { return s.create(tenantName, p, Writer{By: by}, at, "", true) })
		if n < names && (errors.Is(err, ErrExists) || errors.Is(err, ErrForbidden)) {
			continue
		}
		return out, err
	}
}

// settlePlace applies what a place reports to its project. What a person
// changed by hand stays: a title they set, members they added, and a place's
// member they made a viewer or an owner.
func settlePlace(p *Project, in Place, parent Project, most int) {
	m := p.MadeFor
	if in.Name != "" && in.Name != m.Name {
		if p.Title == placeTitle(m.Name, in.Title) {
			p.Title = placeTitle(in.Name, in.Title)
		}
		m.Name = in.Name
	}
	switch {
	case in.Open == OpenPrivate && !m.Private:
		// It closed there, so it closes here, whoever opened it.
		m.Private = true
		p.Members = slices.DeleteFunc(p.Members, func(e Entry) bool { return e.Who == Everyone })
	case in.Open == OpenPublic && m.Private:
		// Opened only while it holds just whom the place gave it.
		if len(p.Members) == len(m.People) && !slices.ContainsFunc(p.Members, func(e Entry) bool { return !m.gave(e) }) {
			m.Private, m.People = false, nil
			p.Members = limitOpenness(DefaultMembers(Team, ""), parent)
		}
	}
	if m.Private && in.Whole {
		gone := func(who string) bool { return !slices.Contains(in.People, who) }
		p.Members = slices.DeleteFunc(p.Members, func(e Entry) bool { return m.gave(e) && gone(e.Who) })
		m.People = slices.DeleteFunc(m.People, gone)
	}
	joinPlace(p, in, most)
}

// gave reports a member the place gave the project and nobody has changed.
func (m MadeFor) gave(e Entry) bool { return e.Role == Member && slices.Contains(m.People, e.Who) }

// joinPlace makes who is in a place a member of its project when everyone is
// not one already: all who are in a private place, or as many as ask when the
// project has no room for them all, and who asks in any other, which is made
// under a project of its members alone. Someone the place gave it before, whom
// a person then took out, stays out.
func joinPlace(p *Project, in Place, most int) {
	if everyoneOf(p.Members).AtLeast(Member) {
		return
	}
	var add []string
	for _, who := range in.People {
		if !p.MadeFor.Private && who != in.Asker {
			continue
		}
		if validWho(who) == nil && !slices.Contains(p.MadeFor.People, who) && !slices.ContainsFunc(p.Members, func(e Entry) bool { return e.Who == who }) {
			add = append(add, who)
		}
	}
	if len(p.Members)+len(add) > most {
		add = slices.DeleteFunc(add, func(who string) bool { return who != in.Asker || len(p.Members) >= most })
	}
	for _, who := range add {
		p.Members = append(p.Members, Entry{Who: who, Role: Member})
	}
	p.MadeFor.People = append(p.MadeFor.People, add...)
}

func placeTitle(name, title string) string {
	if name == "" {
		name = title
	}
	runes := []rune(strings.TrimSpace(name))
	return string(runes[:min(len(runes), MaxTitle)])
}

// PlaceSlug is a project name made from what a place is called there.
func PlaceSlug(parts ...string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.Join(parts, "-")) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	slug := b.String()
	return strings.TrimRight(slug[:min(len(slug), 55)], "-")
}
