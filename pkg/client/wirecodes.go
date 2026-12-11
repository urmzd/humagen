package client

import agenttypes "github.com/urmzd/humagen-sdk/agent/types"

// The wire codes of this package's sentinel errors, so errors.Is holds for
// them after an error crosses a process boundary (see
// types.RegisterWireSentinel). Codes are part of the wire contract: never
// rename one. The SDK's platformclient package, which this package replaces,
// keeps its own platformclient.* codes.
func init() {
	agenttypes.RegisterWireSentinel("client.sign_in_required", ErrSignInRequired)
	agenttypes.RegisterWireSentinel("client.not_humagen_server", ErrNotHumagenServer)
}
