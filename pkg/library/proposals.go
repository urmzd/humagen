package library

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/urmzd/humagen/pkg/state"
)

// Proposals (RFC 0020): a project's owner offers one of the project's
// published skills to the workspace, and a reviewer approves or declines
// it. A proposal is a record, not a revision: it holds the source revision,
// the proposer, the time, its state, the evidence and the findings the
// proposer saw. Approving one records the workspace draft the platform
// wrote; declining one records why. A declined proposal never takes a
// revision of the workspace skill.
//
// A project holds at most MaxProjectProposals open, a workspace at most
// MaxOpenProposals, and a skill one. A decided proposal is kept for
// ProposalKeep, and a workspace keeps at most MaxProposals in all: the
// oldest decided one makes room for a new one.

// Proposals and their workspace drafts share a state namespace so approval
// can write both with a single compare-and-set.
const proposalPrefix = "#proposal:"
const proposalIndexKey = "#proposal-index"

func proposalKey(id string) string { return proposalPrefix + id }

// Bounds on proposals.
const (
	MaxOpenProposals    = 50
	MaxProjectProposals = 3
	MaxProposals        = 100
	ProposalKeep        = 90 * 24 * time.Hour
	// MaxDeclineReason bounds a decline's reason, in characters.
	MaxDeclineReason = 300
	// MaxAllowed bounds the words a reviewer allows for one proposal.
	MaxAllowed = 32
	// MaxEvidenceRuns bounds the runs a proposal's evidence names: the run
	// a skill came from and the last runs that used it.
	MaxEvidenceRuns = MaxUseRuns + 1
)

// ErrLimit reports a proposal past a cap.
var ErrLimit = errors.New("library: limit reached")

// A proposal's states.
const (
	ProposalOpen     = "open"
	ProposalApproved = "approved"
	ProposalDeclined = "declined"
)

// Evidence is what a reviewer weighs a proposal by, as it stood when it was
// proposed.
type Evidence struct {
	// Tested is whether a test of the source revision passed.
	Tested bool `json:"tested"`
	// Uses are the source skill's uses in the window.
	Uses Usage `json:"uses"`
	// Up and Down are the ratings of the last runs that used it.
	Up   int `json:"up"`
	Down int `json:"down"`
	// Runs are the run the skill came from, first when it has one, and the
	// last runs that used it, at most MaxEvidenceRuns. A reader is shown
	// only the ones they may read.
	Runs []string `json:"runs"`
}

// Proposal is a project skill offered to the workspace.
type Proposal struct {
	ID string `json:"id"`
	// Source is the published project revision proposed.
	Source Provenance `json:"source"`
	// By is the owner of the source project who proposed it.
	By    string    `json:"by"`
	At    time.Time `json:"at"`
	State string    `json:"state"`
	// Reason is why it was declined.
	Reason    string    `json:"reason,omitempty"`
	DecidedBy string    `json:"decided_by,omitempty"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
	// Allowed are the project terms the reviewer allowed, folded.
	Allowed []string `json:"allowed,omitempty"`
	// Draft is the workspace revision approving it wrote.
	Draft    *SkillRef `json:"draft,omitempty"`
	Evidence Evidence  `json:"evidence"`
	// Findings are the content check's findings when it was proposed: only
	// terms, since personal data blocks a proposal.
	Findings []Finding `json:"findings"`
}

// Skill is the id of the source skill.
func (p Proposal) Skill() string { return ID(p.Source.Scope, p.Source.Name) }

func (p Proposal) valid() bool {
	switch {
	case p.ID == "" || len(p.ID) > 64 || p.By == "" || p.At.IsZero() || !p.Source.Scope.Valid() || p.Source.Scope.Kind != "project" || p.Source.Version < 1 || p.Source.Name == "":
		return false
	case p.State != ProposalOpen && p.State != ProposalApproved && p.State != ProposalDeclined:
		return false
	case utf8.RuneCountInString(p.Reason) > MaxDeclineReason || len(p.Allowed) > MaxAllowed || len(p.Findings) > MaxFindings || len(p.Evidence.Runs) > MaxEvidenceRuns:
		return false
	case !p.Evidence.Uses.valid():
		return false
	}
	return true
}

func (u Usage) valid() bool { return len(u.Projects) <= MaxUseProjects && len(u.Recent) <= MaxUseRuns }

func cloneProposal(p Proposal) Proposal {
	p.Allowed = slices.Clone(p.Allowed)
	p.Findings = slices.Clone(p.Findings)
	p.Evidence.Runs = slices.Clone(p.Evidence.Runs)
	p.Evidence.Uses.Projects = slices.Clone(p.Evidence.Uses.Projects)
	p.Evidence.Uses.Recent = slices.Clone(p.Evidence.Uses.Recent)
	if p.Draft != nil {
		d := *p.Draft
		p.Draft = &d
	}
	return p
}

// indexEntry is one proposal as the index counts it.
type indexEntry struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	Skill     string    `json:"skill"`
	State     string    `json:"state"`
	At        time.Time `json:"at"`
	DecidedAt time.Time `json:"decided_at,omitzero"`
}

// Migrate proposal records created before approval shared the draft transaction.
func (s *Store) migrateProposals() error {
	old := kv{st: s.kv.st, namespace: "library.proposals"}
	return old.convertOnce(func(records []state.Record) error {
		var list []state.Op
		for _, r := range records {
			switch {
			case r.Key == "#index":
				list = append(list, state.Create(r.Tenant, proposalIndexKey, r.Value))
			case strings.HasPrefix(r.Key, "p:"):
				list = append(list, state.Create(r.Tenant, proposalKey(strings.TrimPrefix(r.Key, "p:")), r.Value))
			}
		}
		return s.kv.createAll(list)
	})
}

// Propose keeps a new open proposal, with a new id, and answers it. It is
// refused with ErrLimit past a cap, and with ErrConflict while the same
// skill has one open.
func (s *Store) Propose(tenant string, p Proposal) (Proposal, error) {
	p.ID = "sp-" + strings.ToLower(rand.Text())
	p.State, p.Reason, p.DecidedBy, p.DecidedAt, p.Allowed, p.Draft = ProposalOpen, "", "", time.Time{}, nil, nil
	if p.Findings == nil {
		p.Findings = []Finding{}
	}
	if p.Evidence.Runs == nil {
		p.Evidence.Runs = []string{}
	}
	if tenant == "" || !p.valid() {
		return Proposal{}, ErrInvalid
	}
	store := s.kv
	err := state.Retry(func() error {
		var index []indexEntry
		ver, err := store.lookupMaybe(tenant, proposalIndexKey, &index)
		if err != nil {
			return err
		}
		open, inProject := 0, 0
		for _, e := range index {
			if e.State != ProposalOpen {
				continue
			}
			open++
			if e.Project == p.Source.Scope.Project {
				inProject++
			}
			if e.Skill == p.Skill() {
				return fmt.Errorf("%w: %s is proposed already; it is approved or declined before it is proposed again", ErrConflict, p.Source.Name)
			}
		}
		switch {
		case inProject >= MaxProjectProposals:
			return fmt.Errorf("%w: a project has at most %d proposals open", ErrLimit, MaxProjectProposals)
		case open >= MaxOpenProposals:
			return fmt.Errorf("%w: a workspace has at most %d proposals open", ErrLimit, MaxOpenProposals)
		}
		o := &ops{}
		index = s.prune(tenant, index, p.At, o)
		index = append(index, indexEntry{ID: p.ID, Project: p.Source.Scope.Project, Skill: p.Skill(), State: ProposalOpen, At: p.At})
		o.put(tenant, proposalIndexKey, index, ver)
		o.put(tenant, proposalKey(p.ID), p, 0)
		return o.commit(store)
	})
	if err != nil {
		return Proposal{}, err
	}
	return cloneProposal(p), nil
}

// prune drops from the index, and deletes, the decided proposals kept past
// ProposalKeep at now, and the oldest decided ones while the index has no
// room for one more.
func (s *Store) prune(tenant string, index []indexEntry, now time.Time, o *ops) []indexEntry {
	out := index[:0:0]
	for _, e := range index {
		if e.State != ProposalOpen && now.Sub(e.DecidedAt) > ProposalKeep {
			o.del(tenant, proposalKey(e.ID))
			continue
		}
		out = append(out, e)
	}
	for len(out) >= MaxProposals {
		oldest := -1
		for i, e := range out {
			if e.State != ProposalOpen && (oldest < 0 || e.DecidedAt.Before(out[oldest].DecidedAt)) {
				oldest = i
			}
		}
		if oldest < 0 {
			break
		}
		o.del(tenant, proposalKey(out[oldest].ID))
		out = slices.Delete(out, oldest, oldest+1)
	}
	return out
}

// Proposal reads one proposal. Another tenant's is not found.
func (s *Store) Proposal(tenant, id string) (Proposal, error) {
	if id == "" || len(id) > 64 {
		return Proposal{}, ErrNotFound
	}
	var p Proposal
	if _, err := s.kv.lookup(tenant, proposalKey(id), &p); errors.Is(err, state.ErrNotFound) {
		return Proposal{}, ErrNotFound
	} else if err != nil {
		return Proposal{}, err
	}
	if !p.valid() || p.ID != id {
		return Proposal{}, fmt.Errorf("library: proposal %q/%q: %w", tenant, id, ErrInvalid)
	}
	return cloneProposal(p), nil
}

// Proposals lists a workspace's proposals, in one bounded read: the open
// ones first, the oldest first, then the decided ones, the newest first.
// One kept past ProposalKeep is left out; the next proposal deletes it.
func (s *Store) Proposals(tenant string, now time.Time) ([]Proposal, error) {
	items, err := s.raw.All(tenant, proposalPrefix, MaxProposals)
	if err != nil {
		return nil, err
	}
	out := []Proposal{}
	for _, it := range items {
		var p Proposal
		if json.Unmarshal(it.Value, &p) != nil || !p.valid() {
			continue
		}
		if p.State != ProposalOpen && now.Sub(p.DecidedAt) > ProposalKeep {
			continue
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Proposal) int {
		ao, bo := a.State == ProposalOpen, b.State == ProposalOpen
		switch {
		case ao && !bo:
			return -1
		case bo && !ao:
			return 1
		case ao:
			return a.At.Compare(b.At)
		}
		return b.DecidedAt.Compare(a.DecidedAt)
	})
	return out, nil
}

// decide changes an open proposal by compare-and-set, with its index entry.
// One decided already is ErrConflict.
func (s *Store) decide(tenant, id string, fn func(p *Proposal)) (Proposal, error) {
	var out Proposal
	err := state.Retry(func() error {
		o := &ops{}
		decided, err := s.decisionOps(o, tenant, id, fn)
		if err != nil {
			return err
		}
		if err := o.commit(s.kv); err != nil {
			return err
		}
		out = decided
		return nil
	})
	return out, err
}

func (s *Store) decisionOps(o *ops, tenant, id string, fn func(p *Proposal)) (Proposal, error) {
	var p Proposal
	pv, err := s.kv.lookup(tenant, proposalKey(id), &p)
	if errors.Is(err, state.ErrNotFound) {
		return Proposal{}, ErrNotFound
	} else if err != nil {
		return Proposal{}, err
	}
	if p.State != ProposalOpen {
		return Proposal{}, fmt.Errorf("%w: the proposal is %s already", ErrConflict, p.State)
	}
	var index []indexEntry
	iv, err := s.kv.lookupMaybe(tenant, proposalIndexKey, &index)
	if err != nil {
		return Proposal{}, err
	}
	fn(&p)
	if !p.valid() {
		return Proposal{}, ErrInvalid
	}
	for i := range index {
		if index[i].ID == id {
			index[i].State, index[i].DecidedAt = p.State, p.DecidedAt
		}
	}
	o.put(tenant, proposalKey(id), p, pv)
	o.put(tenant, proposalIndexKey, index, iv)
	return cloneProposal(p), nil
}

// Approve records that a reviewer approved an open proposal, the words they
// allowed and the workspace draft it wrote.
func (s *Store) Approve(tenant, id, by string, allowed []string, draft SkillRef, at time.Time) (Proposal, error) {
	if by == "" || at.IsZero() || draft.ID == "" || draft.Version < 1 || len(allowed) > MaxAllowed {
		return Proposal{}, ErrInvalid
	}
	return s.decide(tenant, id, func(p *Proposal) {
		p.State, p.DecidedBy, p.DecidedAt, p.Allowed, p.Draft = ProposalApproved, by, at, slices.Clone(allowed), &draft
	})
}

// Decline records that a reviewer declined an open proposal, and why: a
// reason of 1 to MaxDeclineReason characters.
func (s *Store) Decline(tenant, id, by, reason string, at time.Time) (Proposal, error) {
	reason = strings.TrimSpace(reason)
	if by == "" || at.IsZero() || reason == "" || utf8.RuneCountInString(reason) > MaxDeclineReason || !utf8.ValidString(reason) {
		return Proposal{}, ErrInvalid
	}
	return s.decide(tenant, id, func(p *Proposal) {
		p.State, p.DecidedBy, p.DecidedAt, p.Reason = ProposalDeclined, by, at, reason
	})
}

// ApproveDraft creates the workspace revision and decides its proposal in
// the same write. A concurrent decline or failed write leaves no new draft.
func (s *Store) ApproveDraft(tenant, by string, src Revision, proposal string, allowed []string, expected int, at time.Time) (Proposal, error) {
	if len(allowed) > MaxAllowed || src.PublishedAt.IsZero() {
		return Proposal{}, ErrInvalid
	}
	from := Provenance{Scope: src.Scope, Name: src.Name, Version: src.Version, Proposal: proposal}
	d := src.Definition
	d.Tools = src.ToolLimit()
	var out Proposal
	_, err := s.draft(tenant, by, Scope{Kind: "workspace"}, d, expected, &from, at, "", "", nil, func(o *ops, r Revision) error {
		var err error
		out, err = s.decisionOps(o, tenant, proposal, func(p *Proposal) {
			p.State, p.DecidedBy, p.DecidedAt = ProposalApproved, by, at
			p.Allowed, p.Draft = slices.Clone(allowed), &SkillRef{ID: r.ID, Version: r.Version}
		})
		if err == nil && (out.Source.Scope != src.Scope || out.Source.Name != src.Name || out.Source.Version != src.Version) {
			return ErrInvalid
		}
		return err
	})
	if err != nil {
		return Proposal{}, err
	}
	return out, nil
}
