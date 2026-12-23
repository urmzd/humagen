package app

import (
	"cmp"
	"log/slog"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/push"
	"github.com/urmzd/humagen/pkg/spec"
)

// pushConfiguration is how push notifications are sent, or nil where they are
// not: turned off, or a server with no https address, which no browser on
// another device may subscribe to either.
func pushConfiguration(system spec.System, publicURL string, log *slog.Logger) *platform.PushConfig {
	set := system.Spec.Notifications.Push
	if set.Enabled != nil && !*set.Enabled {
		return nil
	}
	contact := cmp.Or(set.Contact, publicURL)
	if push.CheckContact(contact) != nil {
		log.Info("push notifications are off: they need server.public_url to be an https address, or notifications.push.contact")
		return nil
	}
	return &platform.PushConfig{Contact: contact}
}
