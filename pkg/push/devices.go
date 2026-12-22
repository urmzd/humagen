package push

import (
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

const (
	namespace    = "push_devices"
	keyNamespace = "push_key"
	// everywhere holds, by device, whose it is in the whole deployment. A
	// browser is one device whoever signs in on it, so it has one owner.
	everywhere = "~everywhere"
	// keyTenant and keyRecord are the one key pair of the deployment.
	keyTenant = "deployment"
	keyRecord = "key"

	// MaxDevices is how many devices one person keeps. One more makes room
	// by forgetting the one seen longest ago.
	MaxDevices = 20
	// seenEvery is how stale a device's last visit may be before it is
	// written again: a console says it is there each time it opens.
	seenEvery = 24 * time.Hour
)

// Device is one browser or installed app a person turned notifications on in.
type Device struct {
	ID           string       `json:"id"`
	Subject      string       `json:"subject"`
	Subscription Subscription `json:"subscription"`
	// Since is when it was turned on. Nothing older is sent to it.
	Since time.Time `json:"since"`
	Seen  time.Time `json:"seen"`
}

// owner is whose a device is, in the index everywhere holds.
type owner struct {
	Tenant  string `json:"tenant"`
	Subject string `json:"subject"`
}

// Devices keeps each person's devices. It reads and writes the database per
// request (pkg/state), so any number of processes agree.
type Devices struct {
	st      *state.Table[Device]
	owners  *state.Table[owner]
	keys    *state.Table[[]byte]
	tenants *state.Tenants
}

// OpenDevices returns the store on st, which may be shared with other
// processes. A nil st keeps it in this process's memory.
func OpenDevices(st state.Store) (*Devices, error) {
	if st == nil {
		st = state.NewMemory()
	}
	tenants, err := state.OpenTenants(st, namespace)
	if err != nil {
		return nil, err
	}
	return &Devices{
		st:      state.NewTable[Device](st, namespace),
		owners:  state.NewTable[owner](st, namespace+"_owners"),
		keys:    state.NewTable[[]byte](st, keyNamespace),
		tenants: tenants,
	}, nil
}

// Key is the deployment's key pair: made by whichever process asks first,
// kept, and never changed, since every device is tied to it.
func (d *Devices) Key() (Key, error) {
	var out Key
	err := state.Retry(func() error {
		held, err := d.keys.Lookup(keyTenant, keyRecord)
		if err == nil {
			out, err = ParseKey(held.Value)
			return err
		}
		if !errors.Is(err, state.ErrNotFound) {
			return err
		}
		made, err := NewKey()
		if err != nil {
			return err
		}
		raw, err := made.Bytes()
		if err != nil {
			return err
		}
		b := d.keys.Batch()
		b.Create(keyTenant, keyRecord, raw)
		if err := b.Commit(); err != nil {
			return err
		}
		out = made
		return nil
	})
	return out, err
}

// ID names a device without giving its address away.
func ID(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func prefix(subject string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(subject)) + "/"
}

func key(subject, id string) string { return prefix(subject) + id }

// Put keeps a person's device, or says one they have is still there, and
// reports whether it is new to them. A device another person had, here or in
// another workspace, is theirs no more: whoever is signed in on it now is who
// it notifies.
func (d *Devices) Put(tenant, subject string, s Subscription, now time.Time) (Device, bool, error) {
	if tenant == "" || tenant == everywhere || subject == "" || len(subject) > 512 || now.IsZero() {
		return Device{}, false, ErrInvalid
	}
	if err := s.Check(); err != nil {
		return Device{}, false, err
	}
	if err := d.tenants.Mark(tenant); err != nil {
		return Device{}, false, err
	}
	id := ID(s.Endpoint)
	// The owner is settled first. If the write of the device then fails, the
	// device notifies nobody until its console says again that it is there.
	if err := d.own(tenant, subject, id); err != nil {
		return Device{}, false, err
	}
	var out Device
	added := false
	err := state.Retry(func() error {
		held, err := d.of(tenant, subject)
		if err != nil {
			return err
		}
		b := d.st.Batch()
		at := slices.IndexFunc(held, func(it state.Item[Device]) bool { return it.Value.ID == id })
		if at >= 0 {
			out, added = held[at].Value, false
			if out.Subscription == s && now.Sub(out.Seen) < seenEvery {
				return nil
			}
			out.Subscription, out.Seen = s, now.UTC()
			b.PutAt(tenant, key(subject, id), out, held[at].Version)
			return b.Commit()
		}
		out, added = Device{ID: id, Subject: subject, Subscription: s, Since: now.UTC(), Seen: now.UTC()}, true
		slices.SortFunc(held, func(a, b state.Item[Device]) int {
			return cmp.Or(a.Value.Seen.Compare(b.Value.Seen), strings.Compare(a.Value.ID, b.Value.ID))
		})
		for i := 0; i <= len(held)-MaxDevices; i++ {
			b.DeleteAt(tenant, key(subject, held[i].Value.ID), held[i].Version)
		}
		b.Create(tenant, key(subject, id), out)
		return b.Commit()
	})
	return out, added, err
}

// own makes a person the device's one owner, taking it from whoever had it.
func (d *Devices) own(tenant, subject, id string) error {
	return state.Retry(func() error {
		mine := owner{Tenant: tenant, Subject: subject}
		held, err := d.owners.Lookup(everywhere, id)
		b := d.owners.Batch()
		switch {
		case errors.Is(err, state.ErrNotFound):
			b.Create(everywhere, id, mine)
		case err != nil:
			return err
		case held.Value == mine:
			return nil
		default:
			if err := d.st.Delete(held.Value.Tenant, key(held.Value.Subject, id)); err != nil {
				return err
			}
			b.PutAt(everywhere, id, mine, held.Version)
		}
		return b.Commit()
	})
}

// Remove forgets one of a person's devices. Removing one they do not have is
// not an error.
func (d *Devices) Remove(tenant, subject, id string) error {
	if tenant == "" || tenant == everywhere || subject == "" || id == "" || len(id) > 64 || strings.ContainsAny(id, "/\x00") {
		return ErrInvalid
	}
	if err := d.st.Delete(tenant, key(subject, id)); err != nil {
		return err
	}
	return state.Retry(func() error {
		held, err := d.owners.Lookup(everywhere, id)
		if errors.Is(err, state.ErrNotFound) {
			return nil
		}
		if err != nil || held.Value != (owner{Tenant: tenant, Subject: subject}) {
			return err
		}
		b := d.owners.Batch()
		b.DeleteAt(everywhere, id, held.Version)
		return b.Commit()
	})
}

func (d *Devices) of(tenant, subject string) ([]state.Item[Device], error) {
	// Two devices added at once may pass the cap by one, until the next.
	return d.st.All(tenant, prefix(subject), 2*MaxDevices)
}

// Of returns a person's devices, the first turned on first.
func (d *Devices) Of(tenant, subject string) ([]Device, error) {
	if tenant == "" || tenant == everywhere || subject == "" {
		return nil, ErrInvalid
	}
	held, err := d.of(tenant, subject)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(held))
	for _, it := range held {
		out = append(out, it.Value)
	}
	slices.SortFunc(out, func(a, b Device) int { return cmp.Or(a.Since.Compare(b.Since), strings.Compare(a.ID, b.ID)) })
	return out, nil
}

// People returns everyone in a workspace with a device, a page of devices at
// a time.
func (d *Devices) People(tenant string) (map[string]bool, error) {
	out := map[string]bool{}
	after := ""
	for {
		page, next, err := d.st.List(tenant, state.Query{After: after, Limit: state.MaxList})
		if err != nil {
			return nil, err
		}
		for _, it := range page {
			out[it.Value.Subject] = true
		}
		if next == "" {
			return out, nil
		}
		after = next
	}
}

// EachTenant calls fn for every workspace a device was ever turned on in.
func (d *Devices) EachTenant(fn func(tenant string) error) error { return d.tenants.Each(fn) }
