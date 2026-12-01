package platform

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/sessionlinks"
	"github.com/urmzd/humagen/pkg/state"
)

// A link that cannot be resolved for a reason other than the token, such
// as a store that fails, still answers not found, and the reason is logged
// for the operator.
func TestALinkThatFailsToResolveIsLogged(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	var logged bytes.Buffer
	p.log = slog.New(slog.NewTextHandler(&logged, nil))
	st := state.NewMemory()
	b := state.NewTable[[]byte](st, "session.links").Batch()
	b.Create("t", "seed", []byte("short"))
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	if p.Links, err = sessionlinks.Open(st); err != nil {
		t.Fatal(err)
	}
	who := auth.Principal{Subject: "ana", Tenant: "t", Kind: auth.User}
	if _, err := p.OpenLink(who, sessionlinks.Session, "AEkowtjAK2wFMa12FxqQVN80zkvO11ilgUo57yzI"); !errors.Is(err, sessionlinks.ErrNotFound) {
		t.Fatalf("OpenLink = %v, want not found", err)
	}
	if !strings.Contains(logged.String(), "invalid seed") {
		t.Fatalf("the failure was not logged: %q", logged.String())
	}
	// A token that is not one is not found, and nothing is logged.
	logged.Reset()
	if _, err := p.OpenLink(auth.Principal{Subject: "ana", Tenant: "other", Kind: auth.User}, sessionlinks.Session, "AEkowtjAK2wFMa12FxqQVN80zkvO11ilgUo57yzI"); !errors.Is(err, sessionlinks.ErrNotFound) || logged.Len() != 0 {
		t.Fatalf("OpenLink = %v, logged %q", err, logged.String())
	}
}
