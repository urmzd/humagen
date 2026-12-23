package platform

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/sandbox/isolate"
	"github.com/urmzd/humagen/pkg/background"
)

func TestBackgroundCommandDrainsRotatedLogsAcrossRestart(t *testing.T) {
	var r background.Process
	for i, part := range []string{"a\xf0\x9f", "\x98\x80b", ""} {
		o := isolate.Output{State: isolate.ProcessExited, Data: []byte(part), Offset: r.Offset}
		observeOutput(&r, o, time.Time{})
		if moreCommandOutput(o, i+1) != (part != "") {
			t.Fatalf("stopped at read %d", i)
		}
		saved, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		r = background.Process{}
		if err := json.Unmarshal(saved, &r); err != nil {
			t.Fatal(err)
		}
	}
	if r.Output != "a😀b" || r.Offset != 6 || len(r.Partial) != 0 {
		t.Fatalf("result %+v", r)
	}
}

func TestBackgroundCommandDropsPartialRuneAcrossMissingOutput(t *testing.T) {
	r := background.Process{Partial: []byte{0xc3}, Offset: 1}
	observeOutput(&r, isolate.Output{Offset: 4, Data: []byte("\xa9z")}, time.Time{})
	if !r.Cut || r.Output != "z" {
		t.Fatalf("result %+v", r)
	}
}
