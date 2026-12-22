package branding

import (
	"context"
	"testing"

	"github.com/urmzd/humagen/pkg/state"
)

// between runs a step once, right before the first image is removed.
type between struct {
	state.Store
	step func()
}

func (b *between) Write(ctx context.Context, namespace string, ops ...state.Op) error {
	if step := b.step; step != nil && namespace == "branding.logo" {
		b.step = nil
		step()
	}
	return b.Store.Write(ctx, namespace, ops...)
}

func TestRemovingALogoKeepsOneUploadedMeanwhile(t *testing.T) {
	const old, fresh = "\x89PNG\r\n\x1a\n old", "\x89PNG\r\n\x1a\n new"
	st := &between{Store: state.NewMemory()}
	s := &Set{}
	s.Keep(st)
	if _, err := s.SetLogo("acme", SlotLogo, []byte(old)); err != nil {
		t.Fatal(err)
	}
	st.step = func() {
		if _, err := s.SetLogo("acme", SlotLogo, []byte(fresh)); err != nil {
			t.Error(err)
		}
	}
	if _, err := s.ClearLogo("acme", SlotLogo); err != nil {
		t.Fatal(err)
	}
	a, uploaded, err := s.LogoFile("acme", SlotLogo)
	if err != nil || !uploaded || a == nil || string(a.Body) != fresh {
		t.Fatalf("the logo uploaded meanwhile: %+v %v %v", a, uploaded, err)
	}
}

func TestALogosImageGoesWhenNothingNamesIt(t *testing.T) {
	const png = "\x89PNG\r\n\x1a\n mark"
	st := state.NewMemory()
	s := &Set{}
	s.Keep(st)
	images := func() int {
		t.Helper()
		rs, err := st.Load(t.Context(), "branding.logo")
		if err != nil {
			t.Fatal(err)
		}
		return len(rs)
	}
	if _, err := s.SetLogo("acme", SlotLogoDark, []byte(png)); err == nil || images() != 0 {
		t.Fatalf("a refused dark variant: %v, %d images kept", err, images())
	}
	for _, slot := range []string{SlotLogo, SlotLogo, SlotLogoDark} {
		if _, err := s.SetLogo("acme", slot, []byte(png)); err != nil {
			t.Fatal(err)
		}
	}
	if n := images(); n != 2 {
		t.Fatalf("%d images for a logo and its dark variant", n)
	}
	if _, err := s.ClearLogo("acme", SlotLogo); err != nil || images() != 0 {
		t.Fatalf("cleared: %v, %d images kept", err, images())
	}
}
