package platform

import (
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/authz"
)

// A check made with no sign-in, a Slack click or a background run, matches
// the policy's grants as the person's last sign-in verified them: a domain
// grant and a domain deny alike. Someone who never signed in is their subject
// alone, as before.
func TestNoSignInChecksMatchWhatTheLastSignInVerified(t *testing.T) {
	pol, err := auth.ParsePolicy("verified", `
role operator { allow * on * }
role contractor { deny write on runs }
grant operator to subject "iap:accounts.google.com:1"
grant operator to subject "iap:accounts.google.com:2"
grant contractor to email domain "contractor.example"
grant operator to group "ops"
`)
	if err != nil {
		t.Fatal(err)
	}
	p, _, _ := backgroundPlatformWith(t, pol)

	signIn := func(subject string, a authz.Attributes) auth.Principal {
		t.Helper()
		who := auth.Principal{Subject: subject, Tenant: "acme", Kind: auth.User}.WithPolicy(pol)
		who = who.WithVerified(a)
		p.SeePerson(who)
		return who
	}
	signIn("iap:accounts.google.com:1", authz.Attributes{Email: "ana@contractor.example"})
	signIn("iap:accounts.google.com:2", authz.Attributes{Email: "bo@staff.example"})
	signIn("oidc|grouped", authz.Attributes{Groups: []string{"ops"}})

	// The contractor's deny holds with no sign-in, as it did at sign-in.
	if p.byPolicy("acme", "iap:accounts.google.com:1").Can(auth.RunsWrite) {
		t.Error("a background run: the domain deny was dropped")
	}
	machine := auth.Principal{Subject: "slack-app:T1", Tenant: "acme", Kind: auth.Machine}.WithPolicy(pol)
	if mayResume(machine, p.mapped(machine, "iap:accounts.google.com:1")) {
		t.Error("a Slack click: the domain deny was dropped")
	}
	if !p.byPolicy("acme", "iap:accounts.google.com:2").Can(auth.RunsWrite) {
		t.Error("a staff account lost its grant")
	}
	// A group grant from an OIDC sign-in holds too.
	if !p.byPolicy("acme", "oidc|grouped").Can(auth.RunsWrite) {
		t.Error("a group grant was dropped")
	}
	// Never signed in: the subject alone.
	if got := p.mapped(machine, "nobody"); len(got.Roles) != 0 {
		t.Errorf("someone who never signed in: %+v", got)
	}
}
