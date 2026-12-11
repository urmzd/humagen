package platform_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/session"
	"github.com/urmzd/humagen-sdk/sandbox/controlplane"

	_ "github.com/urmzd/humagen/internal/platform"
)

// A runtime error that crossed the wire still answers errors.Is for the
// sentinel it wrapped, because the platform registers the runtime's wire
// codes: the checks the platform makes on an answer, a session and the
// control plane hold on an error that was encoded and decoded.
func TestRuntimeErrorsKeepTheirSentinelAcrossTheWire(t *testing.T) {
	for name, sentinel := range map[string]error{
		"orchestration/runtime": runtime.ErrNoQuestion,
		"orchestration/session": session.ErrDenied,
		"sandbox/controlplane":  controlplane.ErrFull,
	} {
		raw, err := json.Marshal(sdktypes.EncodeError(fmt.Errorf("a turn failed: %w", sentinel)))
		if err != nil {
			t.Fatal(err)
		}
		var wire sdktypes.EncodedError
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if got := sdktypes.DecodeError(&wire); !errors.Is(got, sentinel) {
			t.Errorf("%s: %v does not match %v after crossing the wire (%s)", name, got, sentinel, raw)
		}
	}
}
