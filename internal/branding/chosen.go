package branding

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/urmzd/humagen/pkg/spec"
	"github.com/urmzd/humagen/pkg/state"
)

// MaxLogo is the most bytes a logo may be, from a file or uploaded.
const MaxLogo = maxLogo

// Errors.
var (
	// ErrInvalid is a choice the console cannot be drawn with.
	ErrInvalid = errors.New("branding: invalid")
	// ErrNoSlot is a logo of a kind the console does not draw.
	ErrNoSlot = errors.New("branding: no logo of that kind")
)

// The logos a workspace's owners may upload, by the last part of the
// address each is changed at.
const (
	SlotLogo        = "logo"
	SlotLogoDark    = "logo-dark"
	SlotCompany     = "company-logo"
	SlotCompanyDark = "company-logo-dark"
)

// lightOf names the logo each dark variant stands in for.
var lightOf = map[string]string{SlotLogoDark: SlotLogo, SlotCompanyDark: SlotCompany}

// Chosen is what a workspace's owners set in the console, over the files.
type Chosen struct {
	// Name is the product's name, "" to keep the files'.
	Name string `json:"name"`
	// Accent is the workspace's accent in each theme, each "" to keep the
	// files'.
	Accent spec.Pair `json:"accent"`
	// Logos are the uploaded logos, by slot.
	Logos map[string]Upload `json:"logos,omitempty"`
	// Version changes with every write, and is in the address of what a
	// browser would otherwise keep drawing.
	Version int `json:"version"`
}

// Upload is a logo a workspace uploaded: its type, and the key its image is
// kept under. Each upload has a key of its own, so clearing one never
// removes an image another owner has just put in its place.
type Upload struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

// uploaded is a logo as it is written.
type uploaded struct {
	Type string `json:"type"`
	Body []byte `json:"body"`
}

// Keep holds the owners' choices in st, which any number of processes may
// share: each read goes to it. Until it is called they are kept in this
// process's memory. A nil st changes nothing.
func (s *Set) Keep(st state.Store) {
	if st == nil {
		return
	}
	s.chosen = state.NewTable[Chosen](st, "branding")
	s.logos = state.NewTable[uploaded](st, "branding.logo")
}

// Chosen is what a workspace's owners have set.
func (s *Set) Chosen(tenant string) (Chosen, error) {
	if s == nil || s.chosen == nil || tenant == "" {
		return Chosen{}, nil
	}
	it, err := s.chosen.Lookup(tenant, "chosen")
	if errors.Is(err, state.ErrNotFound) {
		return Chosen{}, nil
	}
	if err != nil {
		return Chosen{}, fmt.Errorf("branding: read: %w", err)
	}
	return it.Value, nil
}

// Choose sets the workspace's name and accent, "" for the files' own. The
// accent is held to the contrast a file's is, on the surface it is drawn on.
func (s *Set) Choose(tenant, name string, accent spec.Pair) (Chosen, error) {
	name = strings.TrimSpace(name)
	base := s.files(tenant).Spec
	if err := (spec.Branding{Name: name, Palette: withAccent(base.Palette, accent)}).CheckChosen(); err != nil {
		return Chosen{}, fmt.Errorf("%w: %s", ErrInvalid, strings.TrimPrefix(err.Error(), "branding."))
	}
	return s.change(tenant, func(c *Chosen) error {
		if c.Name == name && c.Accent == accent {
			return state.ErrUnchanged
		}
		c.Name, c.Accent = name, accent
		return nil
	})
}

// SetLogo stores an uploaded logo. Its type is read from its own bytes. A
// dark variant needs its logo uploaded first: it replaces that one's.
func (s *Set) SetLogo(tenant, slot string, body []byte) (Chosen, error) {
	if !validSlot(slot) {
		return Chosen{}, ErrNoSlot
	}
	kind, err := logoType(body)
	if err != nil {
		return Chosen{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	// The image is written first, so choices never name one not kept.
	up := Upload{Type: kind, Key: slot + "." + rand.Text()}
	if err := s.logos.Put(tenant, up.Key, uploaded{Type: kind, Body: bytes.Clone(body)}); err != nil {
		return Chosen{}, fmt.Errorf("branding: write logo: %w", err)
	}
	var old Upload
	out, err := s.change(tenant, func(c *Chosen) error {
		if light := lightOf[slot]; light != "" && c.Logos[light].Type == "" {
			return fmt.Errorf("%w: upload the logo before its dark variant", ErrInvalid)
		}
		if c.Logos == nil {
			c.Logos = map[string]Upload{}
		}
		old = c.Logos[slot]
		c.Logos[slot] = up
		return nil
	})
	if errors.Is(err, ErrInvalid) {
		s.drop(tenant, up)
	}
	if err != nil {
		return Chosen{}, err
	}
	s.drop(tenant, old)
	return out, nil
}

// drop removes the images of uploads no choice names. The change is already
// made, and an image left behind is never drawn, so a failure is not one of
// the change.
func (s *Set) drop(tenant string, gone ...Upload) {
	for _, g := range gone {
		if g.Key != "" {
			_ = s.logos.Delete(tenant, g.Key)
		}
	}
}

// ClearLogo goes back to the files' logo. A logo takes its dark variant
// with it.
func (s *Set) ClearLogo(tenant, slot string) (Chosen, error) {
	if !validSlot(slot) {
		return Chosen{}, ErrNoSlot
	}
	slots := []string{slot}
	for dark, light := range lightOf {
		if light == slot {
			slots = append(slots, dark)
		}
	}
	var gone []Upload
	out, err := s.change(tenant, func(c *Chosen) error {
		had := len(c.Logos)
		gone = nil
		for _, sl := range slots {
			gone = append(gone, c.Logos[sl])
			delete(c.Logos, sl)
		}
		if len(c.Logos) == had {
			return state.ErrUnchanged
		}
		return nil
	})
	if err != nil {
		return Chosen{}, err
	}
	s.drop(tenant, gone...)
	return out, nil
}

func (s *Set) change(tenant string, fn func(*Chosen) error) (Chosen, error) {
	out, err := s.chosen.Update(tenant, "chosen", func(cur Chosen, _ bool) (Chosen, error) {
		cur.Logos = maps.Clone(cur.Logos)
		if err := fn(&cur); err != nil {
			return Chosen{}, err
		}
		cur.Version++
		return cur, nil
	})
	if err != nil {
		return Chosen{}, fmt.Errorf("branding: write: %w", err)
	}
	return out, nil
}

// Resolve is a tenant's branding with its owners' choices over the files'.
// The uploaded logos' bytes are left out, for Logo to read.
func (s *Set) Resolve(tenant string) (Brand, Chosen, error) {
	b := s.files(tenant)
	c, err := s.Chosen(tenant)
	if err != nil || c.Version == 0 {
		return b, c, err
	}
	if c.Name != "" {
		if b.LogoAlt == b.Name {
			b.LogoAlt = c.Name
		}
		b.Name, b.Title, b.Spec.Name = c.Name, c.Name, c.Name
		// "" draws the logo alone, which a new name does not change.
		if b.Wordmark != "" {
			b.Wordmark = c.Name
		}
	}
	if c.Accent != (spec.Pair{}) {
		b.Spec.Palette = withAccent(b.Spec.Palette, c.Accent)
		b.CSS = CSS(b.Spec, WorkspaceFonts)
	}
	of := func(slot string) *Asset {
		if up := c.Logos[slot]; up.Type != "" {
			return &Asset{Type: up.Type}
		}
		return nil
	}
	if l := of(SlotLogo); l != nil {
		b.Logo, b.LogoDark, b.LogoAlt = l, of(SlotLogoDark), b.Name
	}
	if l := of(SlotCompany); l != nil {
		b.CompanyLogo, b.CompanyLogoDark = l, of(SlotCompanyDark)
	}
	return b, c, nil
}

// LogoFile is the logo a slot is drawn with, nil for none, and whether it
// was uploaded.
func (s *Set) LogoFile(tenant, slot string) (*Asset, bool, error) {
	b, c, err := s.Resolve(tenant)
	if err != nil {
		return nil, false, err
	}
	if up := c.Logos[slot]; up.Type != "" {
		it, err := s.logos.Lookup(tenant, up.Key)
		if errors.Is(err, state.ErrNotFound) {
			return nil, true, nil
		}
		if err != nil {
			return nil, true, fmt.Errorf("branding: read logo: %w", err)
		}
		return &Asset{Type: it.Value.Type, Body: it.Value.Body}, true, nil
	}
	switch slot {
	case SlotLogo:
		return b.Logo, false, nil
	case SlotLogoDark:
		return b.LogoDark, false, nil
	case SlotCompany:
		return b.CompanyLogo, false, nil
	case SlotCompanyDark:
		return b.CompanyLogoDark, false, nil
	}
	return nil, false, ErrNoSlot
}

func validSlot(slot string) bool {
	return slices.Contains([]string{SlotLogo, SlotLogoDark, SlotCompany, SlotCompanyDark}, slot)
}

// withAccent is a palette with each theme's accent that is set over its own.
func withAccent(p *spec.Palette, accent spec.Pair) *spec.Palette {
	var out spec.Palette
	if p != nil {
		out = *p
	}
	var a spec.Pair
	if out.Accent != nil {
		a = *out.Accent
	}
	if accent.Light != "" {
		a.Light = accent.Light
	}
	if accent.Dark != "" {
		a.Dark = accent.Dark
	}
	out.Accent = &a
	return &out
}

// logoType is an uploaded logo's type, from its own bytes: what the
// uploader calls the file plays no part.
func logoType(b []byte) (string, error) {
	if len(b) == 0 {
		return "", errors.New("the logo is empty")
	}
	if len(b) > maxLogo {
		return "", fmt.Errorf("a logo is at most %d KB", maxLogo>>10)
	}
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/webp":
		return t, nil
	}
	head := bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	if bytes.HasPrefix(head, []byte("<svg")) || bytes.HasPrefix(head, []byte("<?xml")) || bytes.HasPrefix(head, []byte("<!--")) {
		if err := checkSVG(b); err != nil {
			return "", err
		}
		return "image/svg+xml", nil
	}
	return "", errors.New("a logo is an SVG, PNG, JPEG or WebP image")
}
