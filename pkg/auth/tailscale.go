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
	return proxiedPrincipal("tailscale:", tenant, login, name, "", policy)
}

// IAPPrincipal maps a person Google Cloud Identity-Aware Proxy signed an
// assertion for to a user. The caller must verify that assertion before
// calling this. The subject is IAP's signed sub, iap:accounts.google.com:<id>:
// Google never gives that id to another account, so a grant to it cannot pass
// to whoever later holds the same address. The verified email is kept apart,
// for "email domain" grants and for mail, never as the subject or the name:
// IAP's assertion carries no display name, so the name is left empty.
func IAPPrincipal(tenant, sub, email string, policy *Policy) (Principal, error) {
	if email == "" || strings.ContainsAny(email, " \t\r\n,") {
		return Principal{}, ErrUnauthenticated
	}
	p, err := proxiedPrincipal("iap:", tenant, sub, "", email, policy)
	if err != nil {
		return Principal{}, err
	}
	p.Email = email
	return p, nil
}

// proxiedPrincipal is a person a trusted proxy on this host vouched for. Roles
// come only from the policy's grants to the namespaced subject, and to the
// verified email's domain when the proxy verified one.
func proxiedPrincipal(scheme, tenant, login, name, email string, policy *Policy) (Principal, error) {
	if tenant == "" || login == "" || strings.ContainsAny(login, " \t\r\n,") {
		return Principal{}, ErrUnauthenticated
	}
	if policy == nil {
		policy = DefaultPolicy()
	}
	id := authz.Identity{Subject: scheme + login, Tenant: tenant, Email: email}
	held := policy.c.Held(id)
	var roles []Role
	for _, h := range held {
		roles = append(roles, Role(h.Role))
	}
	return Principal{Subject: id.Subject, Tenant: tenant, Kind: User, Name: name,
		Roles: roles, policy: policy, held: held}, nil
}
