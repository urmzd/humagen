package app

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/urmzd/humagen/pkg/client"
)

// devTokenFile holds a server to what -sandbox-loopback needs: commands
// that reach the loopback reach the server itself, so its sign-in must not
// take the loopback's word for who calls. Under dev sign-in callers present a
// token, and this is the file it is kept in. It is empty when sign-in asks
// for none.
func devTokenFile(f sandboxFlags, authMode, addr string, allInOne, slack bool) (string, error) {
	if !f.confined() {
		return "", errors.New("-sandbox-loopback needs -sandbox=host")
	}
	if !allInOne {
		return "", errors.New("-sandbox-loopback needs one process with every role: a command would reach another process's server unasked")
	}
	switch authMode {
	case "oidc", "okta":
		return "", nil
	case "dev":
	default:
		return "", fmt.Errorf("-sandbox-loopback does not work with -auth=%s, which trusts what reaches it over the loopback", authMode)
	}
	if slack {
		return "", errors.New("-sandbox-loopback with -auth=dev does not work with a Slack app, which calls the server with no token")
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "0" {
		return "", fmt.Errorf("-sandbox-loopback needs -addr with a port, not %q", addr)
	}
	path := client.DevTokenPath(port)
	if path == "" {
		return "", errors.New("-sandbox-loopback: there is no home directory to keep the dev token in")
	}
	return path, nil
}

// writeDevToken makes the token callers present, a new one at each start, and
// returns it with what removes it. Call it once the server has its port: until
// then the file may be another server's.
func writeDevToken(path string) (string, func(), error) {
	none := func() {}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", none, err
	}
	token := hex.EncodeToString(raw)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", none, fmt.Errorf("-sandbox-loopback: %w", err)
	}
	// Made anew, so a link or an earlier file's mode is not written through.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", none, fmt.Errorf("-sandbox-loopback: %w", err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // a fixed name in the person's own configuration
	if err != nil {
		return "", none, fmt.Errorf("-sandbox-loopback: %w", err)
	}
	_, werr := file.WriteString(token + "\n")
	if err := errors.Join(werr, file.Close()); err != nil {
		return "", none, fmt.Errorf("-sandbox-loopback: %w", err)
	}
	return token, func() { _ = os.Remove(path) }, nil
}
