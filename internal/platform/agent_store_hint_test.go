package platform

import (
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
)

// The entry agent's hints name the store package that would do what a
// message asks, while the workspace lacks it: one line a package, for a
// strong match alone, as words it may pass on. Once the package is installed
// the line is gone, and the entry agent's spec and package hash never change.
func TestTheEntryAgentNamesAMissingPackage(t *testing.T) {
	ctx := t.Context()
	p, err := New(Config{Workspace: t.TempDir(), TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	if err := p.EnsureBuiltins(ctx, "acme"); err != nil {
		t.Fatal(err)
	}
	before, err := p.Catalog().Get(ctx, "acme", BuiltinEntry, 0)
	if err != nil {
		t.Fatal(err)
	}

	hints := p.entryHints(ctx, "acme", "", "Write a one-page launch plan as a document", nil)
	writer := "@" + BuiltinWriter + " is not installed: install the Core pack from the Store to use the writer and the analyst"
	if !strings.Contains(hints, writer) || !strings.HasPrefix(hints, "<agents>") || !strings.HasSuffix(hints, "</agents>") {
		t.Fatalf("a new workspace's hints for a document lack the writer's package:\n%s", hints)
	}
	if n := strings.Count(hints, "Core pack"); n != 1 {
		t.Fatalf("the Core pack is named %d times:\n%s", n, hints)
	}
	if h := p.entryHints(ctx, "acme", "", "Review this pull request before I merge it", nil); !strings.Contains(h, "install the Core pack from the Store to write, test and review code") {
		t.Fatalf("hints for a review lack the Core pack:\n%s", h)
	}
	// A weak match, one word only the writer's instructions hold, adds
	// nothing; nor does a message nothing in the store matches.
	for _, message := range []string{"spreadsheet", "Good morning"} {
		if h := p.entryHints(ctx, "acme", "", message, nil); strings.Contains(h, "not installed") {
			t.Fatalf("%q named a package:\n%s", message, h)
		}
	}

	admin := auth.Principal{Tenant: "acme", Subject: "ada", Kind: auth.User, Roles: []auth.Role{auth.Admin}}
	if _, err := p.InstallPackage(ctx, admin, "humagen/core"); err != nil {
		t.Fatal(err)
	}
	hints = p.entryHints(ctx, "acme", "", "Write a one-page launch plan as a document", nil)
	if strings.Contains(hints, "not installed") || !strings.Contains(hints, "@"+BuiltinWriter+" (matched") {
		t.Fatalf("an installed package is still named, or its writer is not offered:\n%s", hints)
	}

	after, err := p.Catalog().Get(ctx, "acme", BuiltinEntry, 0)
	if err != nil {
		t.Fatal(err)
	}
	if after.Spec.SystemPrompt != before.Spec.SystemPrompt || after.Spec.Package == nil || before.Spec.Package == nil || after.Spec.Package.Version != before.Spec.Package.Version {
		t.Fatalf("the entry agent's spec changed: %+v, then %+v", before.Spec.Package, after.Spec.Package)
	}
	if strings.Contains(after.Spec.SystemPrompt, "not installed") {
		t.Fatal("the entry agent's prompt names what is not installed")
	}
}
