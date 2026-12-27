package client

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// A development server whose sandbox lets commands reach the loopback asks
// every caller for a token (-sandbox-loopback). It writes the token beside
// its configuration, where a confined command cannot read, and a new one at
// each start.

// DevTokenPath is the file the development server on port keeps its token
// in: in HUMAGEN_HOME, else in humagen under XDG_CONFIG_HOME, else in
// ~/.config/humagen. It is empty when there is no home directory.
func DevTokenPath(port string) string {
	dir := strings.TrimSpace(os.Getenv("HUMAGEN_HOME"))
	if dir == "" {
		base := os.Getenv("XDG_CONFIG_HOME")
		if !filepath.IsAbs(base) {
			home, err := os.UserHomeDir()
			if err != nil {
				return ""
			}
			base = filepath.Join(home, ".config")
		}
		dir = filepath.Join(base, "humagen")
	}
	return filepath.Join(dir, "dev-token-"+port)
}

// DevToken is the token the development server at base asks for, or empty
// when base is not on this machine or its server keeps none.
func DevToken(base *url.URL) string {
	if base.Scheme != "http" || !loopback(base.Hostname()) || base.Port() == "" {
		return ""
	}
	raw, err := os.ReadFile(DevTokenPath(base.Port())) //nolint:gosec // a fixed name in the person's own configuration
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// bearer is the token a request carries: the client's own, else, for a
// server on this machine, the development server's when it has one. It is
// read per request, since a server writes a new one when it starts.
func (c *Client) bearer() string {
	if c.token != "" {
		return c.token
	}
	return DevToken(&c.base)
}
