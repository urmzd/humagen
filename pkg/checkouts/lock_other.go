//go:build !unix

package checkouts

import "os"

// lockDir holds nothing where the operating system offers no flock: run
// one process per cache directory there.
func lockDir(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
}

func unlockDir(f *os.File) error { return f.Close() }
