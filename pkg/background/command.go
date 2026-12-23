package background

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// Command is one shell command an agent started that runs on without its
// turn, in a sandbox instance of its own.
const Command Kind = "command"

// Lifetime says what a command does when its session is put away.
type Lifetime string

const (
	// WithSession ends the command with its session.
	WithSession Lifetime = "session"
	// Detached lets it run on. It is cleaned up all the same: when it ends,
	// is stopped, gets stuck or runs out of time.
	Detached Lifetime = "detached"
)

// Bounds on a command.
const (
	DefaultCommandFor = 24 * time.Hour
	MaxCommandFor     = 7 * 24 * time.Hour
	// MaxCommandOutput is how much of the end of its output is kept here.
	MaxCommandOutput = 8 << 10
	// commandIndex, in the directory's tenant, lists the commands of every
	// tenant whose instance still stands: <tenant>/<id>.
	commandIndex = "command/"
)

// Process is what a command's Item keeps of it.
type Process struct {
	// Instance and ID name the command in its sandbox.
	Instance string   `json:"instance"`
	ID       string   `json:"id"`
	Lifetime Lifetime `json:"lifetime"`
	// Serves marks a command meant to run until it is stopped, such as a
	// server: being idle does not make it stuck.
	Serves bool `json:"serves,omitempty"`
	// Hosts are what its sandbox may reach on the network.
	Hosts []string `json:"hosts,omitempty"`
	// Files is what its working files were when it left its turn, as the
	// platform keeps it; nil when there are none to save.
	Files json.RawMessage `json:"files,omitempty"`

	// Offset is how much output was read, Output the end of it.
	Offset int64  `json:"offset,omitempty"`
	Output string `json:"output,omitempty"`
	// Partial holds an incomplete UTF-8 rune across polls and host restarts.
	Partial []byte `json:"partial,omitempty"`
	Cut     bool   `json:"cut,omitempty"`
	// CPU is the last reading of its processor time, and ActiveAt when it
	// last printed or used any.
	CPU      int64     `json:"cpu,omitempty"`
	ActiveAt time.Time `json:"active_at"`
	ExitCode *int      `json:"exit_code,omitempty"`

	// Ending is set once the command is to end, and says as what; Reason
	// is why, for people. The Item stays Active until its instance is
	// destroyed, so nothing is left behind by a process that dies between.
	Ending State  `json:"ending,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// CommandSpec is what starting a command takes.
type CommandSpec struct {
	Owner, Agent, Session, Project, CreatedBy string
	Line                                      string
	For                                       time.Duration
	Process                                   Process
}

// CreateCommand records a command that already runs.
func (s *Store) CreateCommand(tenant string, sp CommandSpec, now time.Time) (Item, error) {
	if tenant == "" || sp.Owner == "" || sp.Agent == "" || sp.Session == "" || sp.Process.Instance == "" || sp.Process.ID == "" {
		return Item{}, fmt.Errorf("%w: a command needs a tenant, a person, an agent, a session and its process", ErrInvalid)
	}
	if sp.Process.Lifetime != WithSession && sp.Process.Lifetime != Detached {
		return Item{}, fmt.Errorf("%w: a command ends with its session or is detached", ErrInvalid)
	}
	span := cmp.Or(sp.For, DefaultCommandFor)
	if span < time.Minute || span > MaxCommandFor {
		return Item{}, fmt.Errorf("%w: a command runs for a minute to %s", ErrInvalid, MaxCommandFor)
	}
	line, err := clean(clip(sp.Line, MaxText), MaxText)
	if err != nil {
		return Item{}, err
	}
	if line == "" {
		return Item{}, fmt.Errorf("%w: a command is required", ErrInvalid)
	}
	if err := s.Room(tenant, sp.Owner); err != nil {
		return Item{}, err
	}
	pr := sp.Process
	pr.ActiveAt = now
	it := Item{
		ID: newID(), Kind: Command, Owner: sp.Owner, Agent: sp.Agent, Session: sp.Session, Project: sp.Project,
		Text: line, Until: now.Add(span), Limit: 1, Runs: 1, Next: now, State: Active,
		CreatedAt: now, CreatedBy: sp.CreatedBy, Process: &pr,
	}
	if err := s.tenants.Mark(tenant); err != nil {
		return Item{}, err
	}
	b, err := json.Marshal(it)
	if err != nil {
		return Item{}, err
	}
	c, cancel := ctx()
	defer cancel()
	if err := s.st.Write(c, namespace, state.Create(tenant, active+it.ID, b),
		state.Put("", commandIndex+tenant+"/"+it.ID, []byte(it.ID))); err != nil {
		return Item{}, err
	}
	return it, nil
}

// Room reports ErrLimit when the tenant or the person holds as much
// background work as they may.
func (s *Store) Room(tenant, owner string) error {
	all, err := s.Active(tenant)
	if err != nil {
		return err
	}
	mine := 0
	for _, it := range all {
		if it.Owner == owner {
			mine++
		}
	}
	if l := s.limitsOf(tenant); len(all) >= l.Active || mine >= l.PerPerson {
		return fmt.Errorf("%w: stop a background task before starting another", ErrLimit)
	}
	return nil
}

// Commands calls fn for every command, of every tenant, whose instance still
// stands.
func (s *Store) Commands(ctx context.Context, fn func(tenant string, it Item)) error {
	after := ""
	for {
		recs, next, err := s.st.List(ctx, namespace, "", state.Query{Prefix: commandIndex, After: after, Limit: state.MaxList})
		if err != nil {
			return err
		}
		for _, r := range recs {
			key := strings.TrimPrefix(r.Key, commandIndex)
			cut := strings.LastIndexByte(key, '/')
			if cut < 0 {
				continue
			}
			it, _, err := s.lookup(key[:cut], active+key[cut+1:])
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			fn(key[:cut], it)
		}
		if next == "" {
			return nil
		}
		after = next
	}
}

// Observe records what was read of a command since prev, the Process it was
// read against. It is ErrBusy when another process read it first.
func (s *Store) Observe(tenant, id string, prev int64, seen func(*Process)) (Item, error) {
	return s.update(tenant, id, func(it *Item) error {
		if it.Process == nil || it.Process.Offset != prev {
			return ErrBusy
		}
		seen(it.Process)
		if over := len(it.Process.Output) - MaxCommandOutput; over > 0 {
			it.Process.Output, it.Process.Cut = strings.ToValidUTF8(it.Process.Output[over:], ""), true
		}
		return nil
	})
}

// End asks for a command to end as st, for reason. The first to ask decides.
func (s *Store) End(tenant, id string, st State, reason string) (Item, error) {
	return s.update(tenant, id, func(it *Item) error {
		if it.Process == nil || st == Active {
			return ErrInvalid
		}
		if it.Process.Ending == "" {
			it.Process.Ending, it.Process.Reason = st, clip(reason, MaxHow)
		}
		return nil
	})
}

// Finish records that a command's instance is destroyed. result is what the
// person is told.
func (s *Store) Finish(tenant, id, result string, now time.Time) (Item, error) {
	return s.update(tenant, id, func(it *Item) error {
		if it.Process == nil || it.Process.Ending == "" {
			return ErrBusy
		}
		it.Result = clip(result, MaxResult)
		it.Process.Files = nil
		it.end(it.Process.Ending, now)
		return nil
	})
}

// SetLifetime changes what a command does when its session is put away.
func (s *Store) SetLifetime(tenant, id string, l Lifetime) (Item, error) {
	return s.update(tenant, id, func(it *Item) error {
		if it.Process == nil || l != WithSession && l != Detached {
			return fmt.Errorf("%w: a command ends with its session or is detached", ErrInvalid)
		}
		it.Process.Lifetime = l
		return nil
	})
}
