package platform

import "testing"

// Housekeeping runs and places are stored in schedules and tags under these
// keys.
func TestHousekeepingKeysAreKept(t *testing.T) {
	for got, want := range map[string]string{
		metaHook: "humagen.hook", metaFor: "humagen.for", metaKeepsNotes: "humagen.keeps_notes",
		metaPlaceProject: "humagen.place.project", metaPlaceThread: "humagen.place.thread",
	} {
		if got != want {
			t.Errorf("kept key is %q, want %q", got, want)
		}
	}
}
