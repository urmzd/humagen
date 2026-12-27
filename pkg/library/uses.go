package library

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// The skill use record (RFC 0020). A skill keeps one bounded record of the
// runs that used it, whatever its revision: a run is counted when it is
// admitted with the skill pinned, or loads it with load_skill. The platform
// decides which runs are private and so never counted: tests, evals, the
// platform's own runs, runs in a private conversation and runs that carry a
// person's own context or credential.
//
// The record holds what a reviewer weighs a skill by, and no more:
//
//   - runs in UseWeeks weekly buckets,
//   - the MaxUseProjects projects that used it, and since when more did,
//   - up to MaxUsePeople people, each kept as a hash, and since when more did,
//   - the last use,
//   - the last MaxUseRuns runs, which also make each run count once.
//
// A project or a person not seen in the window makes room for a new one; a
// full list with no such room says "more" instead of growing.

// usesNamespace keeps one record a skill, by the skill's id. The tenant is
// the shard key.
const usesNamespace = "library.skill_uses"

// Bounds of a skill's use record.
const (
	// UseWeeks is how many weekly buckets of runs a record keeps: the 13
	// weeks, about 90 days, a reviewer reads uses over.
	UseWeeks = 13
	// MaxUseProjects is how many projects a record names.
	MaxUseProjects = 20
	// MaxUsePeople is how many people a record keeps, hashed.
	MaxUsePeople = 200
	// MaxUseRuns is how many of the last runs a record keeps.
	MaxUseRuns = 50
)

const week = 7 * 24 * time.Hour

// weekOf is the number of the week that holds at, counted from the Unix
// epoch.
func weekOf(at time.Time) int64 { return at.Unix() / int64(week/time.Second) }

// UseWindowStart is when the window of uses read at now starts: the start of
// the oldest of the UseWeeks weeks that end with now's.
func UseWindowStart(now time.Time) time.Time {
	return time.Unix((weekOf(now)-UseWeeks+1)*int64(week/time.Second), 0).UTC()
}

// Use is one run that used a skill, as the platform saw it when it admitted
// the run.
type Use struct {
	// Run is the run's id. A run is counted once.
	Run string
	// Project is the project the run is filed in, "" for the workspace.
	Project string
	// Person is whom the run acts for, "" for nobody. It is kept hashed.
	Person string
	At     time.Time
	// Private is a run whose use is not counted: a test, an eval, one of the
	// platform's own runs, a run in a private conversation, or one that
	// carries a person's own context or credential.
	Private bool
}

type weekUses struct {
	Week int64 `json:"week"`
	Runs int   `json:"runs"`
}

type projectUses struct {
	Project string    `json:"project"`
	Runs    int       `json:"runs"`
	Last    time.Time `json:"last"`
}

type personUse struct {
	Hash string    `json:"hash"`
	Last time.Time `json:"last"`
}

type runUse struct {
	Run     string    `json:"run"`
	Project string    `json:"project,omitempty"`
	At      time.Time `json:"at"`
}

// useRecord is a skill's record as the store keeps it.
type useRecord struct {
	Weeks    []weekUses    `json:"weeks"`
	Projects []projectUses `json:"projects"`
	// MoreProjects is the last time a run in a project the record had no
	// room to name used the skill.
	MoreProjects time.Time   `json:"more_projects,omitzero"`
	People       []personUse `json:"people"`
	// MorePeople is the last time a person the record had no room to keep
	// used the skill.
	MorePeople time.Time `json:"more_people,omitzero"`
	Last       time.Time `json:"last"`
	Runs       []runUse  `json:"runs"`
}

func (r useRecord) valid() bool {
	return len(r.Weeks) <= UseWeeks && len(r.Projects) <= MaxUseProjects && len(r.People) <= MaxUsePeople && len(r.Runs) <= MaxUseRuns
}

// ProjectUse is one project's uses of a skill since the record first named
// it, and its last.
type ProjectUse struct {
	Project string    `json:"project"`
	Runs    int       `json:"runs"`
	Last    time.Time `json:"last"`
}

// RunUse is one of the last runs that used a skill.
type RunUse struct {
	Run     string    `json:"run"`
	Project string    `json:"project,omitempty"`
	At      time.Time `json:"at"`
}

// Usage is what a skill's record says of its uses in the window that ends
// now (UseWindowStart).
type Usage struct {
	// Runs is how many runs used it in the window.
	Runs int `json:"runs"`
	// People is how many people those runs acted for, of the ones the
	// record keeps; MorePeople says more did.
	People     int  `json:"people"`
	MorePeople bool `json:"more_people"`
	// Projects are the projects that used it in the window, the most uses
	// first; MoreProjects says more did.
	Projects     []ProjectUse `json:"projects"`
	MoreProjects bool         `json:"more_projects"`
	// Last is the last use, in the window or before it.
	Last time.Time `json:"last,omitzero"`
	// Recent are the last runs that used it, newest first, at most
	// MaxUseRuns, in the window or before it.
	Recent []RunUse `json:"recent"`
}

// personHash is how a record keeps a person: never their subject, which may
// hold an address.
func personHash(tenant, person string) string {
	sum := sha256.Sum256([]byte(usesNamespace + "\x00" + tenant + "\x00" + person))
	return hex.EncodeToString(sum[:16])
}

func validUseSkill(skill string) bool {
	return skill != "" && len(skill) <= 160 && !strings.HasPrefix(skill, "#")
}

// Used adds a run to a skill's use record. A private run, or a run the
// record already holds, changes nothing. The record never grows past its
// bounds.
func (s *Store) Used(tenant, skill string, u Use) error {
	if u.Private {
		return nil
	}
	if tenant == "" || !validUseSkill(skill) || u.Run == "" || len(u.Run) > 256 || u.At.IsZero() || len(u.Project) > 512 {
		return ErrInvalid
	}
	u.At = u.At.UTC()
	hash := ""
	if u.Person != "" {
		hash = personHash(tenant, u.Person)
	}
	uses := kv{st: s.kv.st, namespace: usesNamespace}
	return state.Retry(func() error {
		var r useRecord
		ver, err := uses.lookupMaybe(tenant, skill, &r)
		if err != nil {
			return err
		}
		if !r.valid() {
			// A record past its bounds is started again, never trusted.
			r = useRecord{}
		}
		if slices.ContainsFunc(r.Runs, func(x runUse) bool { return x.Run == u.Run }) {
			return nil
		}
		r.add(hash, u)
		o := &ops{}
		o.put(tenant, skill, r, ver)
		return o.commit(uses)
	})
}

// add counts u in the record, hashed as person, within its bounds.
func (r *useRecord) add(person string, u Use) {
	w := weekOf(u.At)
	if i := slices.IndexFunc(r.Weeks, func(x weekUses) bool { return x.Week == w }); i >= 0 {
		r.Weeks[i].Runs++
	} else {
		r.Weeks = append(r.Weeks, weekUses{Week: w, Runs: 1})
	}
	slices.SortFunc(r.Weeks, func(a, b weekUses) int { return cmp.Compare(a.Week, b.Week) })
	newest := r.Weeks[len(r.Weeks)-1].Week
	r.Weeks = slices.DeleteFunc(r.Weeks, func(x weekUses) bool { return x.Week <= newest-UseWeeks })
	start := UseWindowStart(u.At)

	if i := slices.IndexFunc(r.Projects, func(x projectUses) bool { return x.Project == u.Project }); i >= 0 {
		r.Projects[i].Runs++
		r.Projects[i].Last = later(r.Projects[i].Last, u.At)
	} else if room(&r.Projects, func(x projectUses) bool { return x.Last.Before(start) }, MaxUseProjects) {
		r.Projects = append(r.Projects, projectUses{Project: u.Project, Runs: 1, Last: u.At})
	} else {
		r.MoreProjects = later(r.MoreProjects, u.At)
	}
	slices.SortStableFunc(r.Projects, func(a, b projectUses) int {
		return cmp.Or(cmp.Compare(b.Runs, a.Runs), strings.Compare(a.Project, b.Project))
	})

	if person != "" {
		if i := slices.IndexFunc(r.People, func(x personUse) bool { return x.Hash == person }); i >= 0 {
			r.People[i].Last = later(r.People[i].Last, u.At)
		} else if room(&r.People, func(x personUse) bool { return x.Last.Before(start) }, MaxUsePeople) {
			r.People = append(r.People, personUse{Hash: person, Last: u.At})
		} else {
			r.MorePeople = later(r.MorePeople, u.At)
		}
	}

	r.Last = later(r.Last, u.At)
	r.Runs = append(r.Runs, runUse{Run: u.Run, Project: u.Project, At: u.At})
	slices.SortStableFunc(r.Runs, func(a, b runUse) int { return a.At.Compare(b.At) })
	if len(r.Runs) > MaxUseRuns {
		r.Runs = slices.Clone(r.Runs[len(r.Runs)-MaxUseRuns:])
	}
}

// room makes room for one more in a list bounded at most: true when it has
// some, dropping the first entry stale says is out of the window when the
// list is full.
func room[T any](list *[]T, stale func(T) bool, most int) bool {
	if len(*list) < most {
		return true
	}
	if i := slices.IndexFunc(*list, stale); i >= 0 {
		*list = slices.Delete(*list, i, i+1)
		return true
	}
	return false
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// Usage reads a skill's uses in the window that ends at now. A skill nobody
// used has a zero Usage.
func (s *Store) Usage(tenant, skill string, now time.Time) (Usage, error) {
	out := Usage{Projects: []ProjectUse{}, Recent: []RunUse{}}
	if !validUseSkill(skill) {
		return out, nil
	}
	var r useRecord
	if _, err := (kv{st: s.kv.st, namespace: usesNamespace}).lookupMaybe(tenant, skill, &r); err != nil {
		return Usage{}, err
	}
	if !r.valid() {
		return out, nil
	}
	start := UseWindowStart(now)
	first := weekOf(start)
	for _, w := range r.Weeks {
		if w.Week >= first {
			out.Runs += w.Runs
		}
	}
	for _, p := range r.Projects {
		if !p.Last.Before(start) {
			out.Projects = append(out.Projects, ProjectUse(p))
		}
	}
	for _, p := range r.People {
		if !p.Last.Before(start) {
			out.People++
		}
	}
	out.MoreProjects = !r.MoreProjects.IsZero() && !r.MoreProjects.Before(start)
	out.MorePeople = !r.MorePeople.IsZero() && !r.MorePeople.Before(start)
	out.Last = r.Last
	for i := len(r.Runs) - 1; i >= 0; i-- {
		out.Recent = append(out.Recent, RunUse(r.Runs[i]))
	}
	return out, nil
}
