package authz

import (
	"maps"
	"slices"
)

// Attributes are what a sign-in verified about a caller beyond their subject
// and tenant: what a grant may match. They are kept with the person when they
// sign in, so a check made with no sign-in, such as a Slack click or a
// background run, matches the same grants, allows and denies alike, as the
// person's last sign-in did.
type Attributes struct {
	Email  string            `json:"email,omitempty"`
	Groups []string          `json:"groups,omitempty"`
	Claims map[string]string `json:"claims,omitempty"`
}

// Attributes are the identity's attributes a grant of p can match: its email,
// its groups, and the string claims some grant names. Claims no grant names
// are not kept.
func (id Identity) Attributes(p *Policy) Attributes {
	a := Attributes{Email: id.Email, Groups: slices.Clone(id.Groups)}
	if p == nil {
		return a
	}
	for _, g := range p.file.Grants {
		if g.Subject.Kind != SubjectClaim {
			continue
		}
		if v, ok := id.Claims[g.Subject.Claim].(string); ok {
			if a.Claims == nil {
				a.Claims = map[string]string{}
			}
			a.Claims[g.Subject.Claim] = v
		}
	}
	return a
}

// Identity is the caller with these attributes.
func (a Attributes) Identity(subject, tenant string) Identity {
	id := Identity{Subject: subject, Tenant: tenant, Email: a.Email, Groups: slices.Clone(a.Groups)}
	if len(a.Claims) > 0 {
		id.Claims = make(map[string]any, len(a.Claims))
		for k, v := range a.Claims {
			id.Claims[k] = v
		}
	}
	return id
}

// Equal reports whether a and b hold the same attributes.
func (a Attributes) Equal(b Attributes) bool {
	return a.Email == b.Email && slices.Equal(a.Groups, b.Groups) && maps.Equal(a.Claims, b.Claims)
}

// IsZero reports whether a holds nothing.
func (a Attributes) IsZero() bool {
	return a.Email == "" && len(a.Groups) == 0 && len(a.Claims) == 0
}

// Clone is a copy of a that shares nothing with it.
func (a Attributes) Clone() Attributes {
	a.Groups = slices.Clone(a.Groups)
	a.Claims = maps.Clone(a.Claims)
	return a
}
