package wire

import "testing"

// A revision's hash is the digest the store recorded for it, and a later
// revision never changes it. A revision written now carries apiVersion
// humagen/v1 (sdef.WriteAPIVersion), so its digest differs from the one the
// same spec had under the legacy apiVersion
// (TestARevisionStoredBeforeTheRenameKeepsItsDigest).
func TestPackageMetadataKeepsPinnedOldRevisionHash(t *testing.T) {
	store := NewMemoryAgents()
	spec := AgentSpec{Name: "pinned", Provider: "offline", Model: "offline", SystemPrompt: "Keep this prompt."}
	old, err := store.Create(t.Context(), "acme", spec, "platform")
	if err != nil {
		t.Fatal(err)
	}
	const pinned = "sha256:dc08eefa9c0fa71c3454ff10b610ae204ebf08ce460e9ce8ca142cf0d6314fa8"
	if old.Hash != pinned {
		t.Fatalf("old revision hash = %q", old.Hash)
	}
	spec.Package = &PackageBase{Name: "humagen/core", Version: "v1"}
	next, err := store.Revise(t.Context(), "acme", spec, old.Rev, "platform")
	if err != nil {
		t.Fatal(err)
	}
	if next.Spec.Package == nil || *next.Spec.Package != *spec.Package || next.Hash == old.Hash {
		t.Fatalf("package metadata did not round trip: %+v", next)
	}
	oldAgain, err := store.Get(t.Context(), "acme", "pinned", 1)
	if err != nil || oldAgain.Hash != pinned || oldAgain.Spec.Package != nil {
		t.Fatalf("pinned revision changed: %+v %v", oldAgain, err)
	}
}
