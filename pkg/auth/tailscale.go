package auth

import (
	"strings"

	"github.com/urmzd/humagen/pkg/authz"
)

// TailscalePrincipal maps a login authenticated by Tailscale Serve to a user.
// The caller must verify the proxy before calling this. A login is namespaced
// to avoid collisions with OIDC subjects. No groups or verified email claims
// are inferred from a login name.
func TailscalePrincipal(tenant, login, name string, policy *Policy) (Principal, error) {
	return proxiedPrincipal("tailscale:", tenant, login, name, policy)
}

// IAPPrincipal maps an email that Google Cloud Identity-Aware Proxy signed
// for to a user. The caller must verify IAP's signed assertion before calling
// this. The subject is namespaced, iap:<email>, as a Tailscale login is.
func IAPPrincipal(tenant, email string, policy *Policy) (Principal, error) {
	return proxiedPrincipal("iap:", tenant, email, email, policy)
}

// proxiedPrincipal is a person a trusted proxy on this host vouched for. Roles
// come only from the policy's grants to the namespaced subject.
func proxiedPrincipal(scheme, tenant, login, name string, policy *Policy) (Principal, error) {
	if tenant == "" || login == "" || strings.ContainsAny(login, " \t\r\n,") {
		return Principal{}, ErrUnauthenticated
	}
	if policy == nil {
		policy = DefaultPolicy()
	}
	id := authz.Identity{Subject: scheme + login, Tenant: tenant}
	held := policy.c.Held(id)
	var roles []Role
	for _, h := range held {
		roles = append(roles, Role(h.Role))
	}
	return Principal{Subject: id.Subject, Tenant: tenant, Kind: User, Name: name,
		Roles: roles, policy: policy, held: held}, nil
}
