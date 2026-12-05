// Package deploynames holds the default locations shared by deployment and startup.
package deploynames

import "path/filepath"

const (
	Name       = "humagen"
	DataVolume = "humagen-data"
	DataDir    = "/var/lib/humagen"
	SpecDir    = "/etc/humagen"
	WebDir     = "/usr/share/humagen/web"
)

func WorkspaceDir(cache string) string { return filepath.Join(cache, Name, "workspace") }
