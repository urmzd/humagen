package clients

import (
	"fmt"
	"regexp"

	"github.com/urmzd/humagen/pkg/projects"
)

// HomeChannel is the channel a client's threads are filed in when its home
// names none: every project has it.
const HomeChannel = "general"

var channelSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// Home is the project under which each Slack channel or GitHub repository
// that nobody linked gets a project of its own, and where a place's threads
// go once that project is archived. A client with none is given one project
// to hold them instead. A direct message is not filed here: it goes in the
// Personal project of the person who sent it.
type Home struct {
	// Project is a project's name, or "~" for the root.
	Project string `json:"project"`
	// Channel is a channel of that project. Empty is general.
	Channel string `json:"channel,omitempty"`
}

// Validate checks a home's shape: a project's name or "~", and a channel
// slug. Whether the project and channel exist is the workspace's to say.
func (h Home) Validate() error {
	if h.Project != projects.RootAddress && !projects.ValidName(h.Project) {
		return fmt.Errorf("%w: a client's home is a project's name, or ~ for the workspace", ErrInvalid)
	}
	if h.Channel != "" && !channelSlug.MatchString(h.Channel) {
		return fmt.Errorf("%w: a channel is 1 to 40 lowercase letters, digits and dashes", ErrInvalid)
	}
	return nil
}

// HomeOf is where a client files the threads it starts outside a bound
// channel: its home, with the root as "" and general filled in.
func (c Client) HomeOf() Home {
	if c.Home == nil {
		return Home{Project: projects.Root, Channel: HomeChannel}
	}
	h := Home{Project: projects.NameOf(c.Home.Project), Channel: c.Home.Channel}
	if h.Channel == "" {
		h.Channel = HomeChannel
	}
	return h
}
