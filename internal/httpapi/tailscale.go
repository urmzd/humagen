package httpapi

import (
	"mime"
	"net/http"

	"github.com/urmzd/humagen/pkg/auth"
)

// NewTailscaleAuthn authenticates through Tailscale Serve identity headers.
// addr must listen on loopback and publicURL must be the HTTPS Serve origin.
func NewTailscaleAuthn(addr, publicURL, tenant string, policy *auth.Policy) (*Authn, error) {
	p, err := newProxyAuth("tailscale", addr, publicURL, tenant)
	if err != nil {
		return nil, err
	}
	p.name = "Tailscale"
	p.hint = "open Humagen through its Tailscale Serve URL from a user-owned tailnet device"
	p.policy = policy
	p.marks = []string{"tailscale-"}
	p.person = func(r *http.Request) (auth.Principal, error) {
		login, err := identityHeader(r, "Tailscale-User-Login")
		if err != nil {
			return auth.Principal{}, err
		}
		name, err := identityHeader(r, "Tailscale-User-Name")
		if err != nil {
			return auth.Principal{}, err
		}
		return auth.TailscalePrincipal(tenant, login, name, policy)
	}
	return &Authn{Secure: true, proxy: p}, nil
}

func identityHeader(r *http.Request, key string) (string, error) {
	values := r.Header.Values(key)
	if len(values) == 0 {
		return "", nil
	}
	if len(values) != 1 {
		return "", auth.ErrUnauthenticated
	}
	s, err := new(mime.WordDecoder).DecodeHeader(values[0])
	if err != nil {
		return "", auth.ErrUnauthenticated
	}
	return s, nil
}
