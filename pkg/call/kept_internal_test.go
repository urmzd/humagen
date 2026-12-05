package call

import "testing"

// Call edges are stored in tags and the ledger under these keys.
func TestCallEdgeKeysAreKept(t *testing.T) {
	for got, want := range map[string]string{
		metaPrefix: "humagen.", metaRoot: "humagen.root", metaParent: "humagen.parent",
		metaDepth: "humagen.depth", metaMode: "humagen.mode", metaLease: "humagen.lease",
	} {
		if got != want {
			t.Errorf("kept key is %q, want %q", got, want)
		}
	}
}
