package platform

import (
	"errors"
	"net/url"
	"strings"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/sessionlinks"
)

// LinkPath is where a link of kind posted outside the console opens: its
// opaque token goes after it. The console's address and the path's kind are
// all such a link shows.
func LinkPath(kind sessionlinks.Kind) string { return "/go/" + string(kind) + "/" }

// publicLink is the console's address of what id names, as an opaque link
// (LinkPath): the id is sealed in a token only tenant resolves. Empty
// without a canonical console address, or when no token can be made.
func (p *Platform) publicLink(tenant string, kind sessionlinks.Kind, id string) string {
	base, ok := p.consoleBase()
	if !ok || p.Links == nil {
		return ""
	}
	token, err := p.Links.Token(tenant, kind, id)
	if err != nil {
		p.log.Warn("platform: a link could not be made", "tenant", tenant, "kind", kind, "error", err)
		return ""
	}
	base.Path += LinkPath(kind) + token
	return base.String()
}

// consoleBase is the configured canonical console address, without a
// trailing slash, when it is a plain http(s) URL.
func (p *Platform) consoleBase() (*url.URL, bool) {
	if p.cfg.PublicURL == "" {
		return nil, false
	}
	base, err := url.Parse(p.cfg.PublicURL)
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, false
	}
	base.Path = strings.TrimRight(base.Path, "/")
	return base, true
}

// OpenLink is where a link of kind opens for who: the console's path of
// the session or alert its token names. It is sessionlinks.ErrNotFound
// alike for a token that does not resolve in who's tenant, for one made
// for another kind, and for what who may not read or what no longer
// exists, so a link tells nobody whether what it names exists.
func (p *Platform) OpenLink(who auth.Principal, kind sessionlinks.Kind, token string) (string, error) {
	if p.Links == nil {
		return "", sessionlinks.ErrNotFound
	}
	id, err := p.Links.Resolve(who.Tenant, kind, token)
	if err != nil {
		// The answer is the same, but a failure that is not the token's
		// is the operator's to know of.
		if !errors.Is(err, sessionlinks.ErrNotFound) {
			p.log.Error("platform: a link could not be resolved", "tenant", who.Tenant, "kind", kind, "error", err)
		}
		return "", sessionlinks.ErrNotFound
	}
	switch kind {
	case sessionlinks.Session:
		if !p.SeesSession(who, id) {
			return "", sessionlinks.ErrNotFound
		}
		if _, err := p.Threads.Get(who.Tenant, id); err != nil {
			return "", sessionlinks.ErrNotFound
		}
		return "/sessions/" + url.PathEscape(id), nil
	case sessionlinks.Alert:
		a, err := p.Alerts.Alert(who.Tenant, id)
		if err != nil || !p.Seer(who).Alert(a) {
			return "", sessionlinks.ErrNotFound
		}
		return "/alerts?" + url.Values{"alert": {id}}.Encode(), nil
	}
	return "", sessionlinks.ErrNotFound
}
