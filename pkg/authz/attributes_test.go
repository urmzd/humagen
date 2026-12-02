package authz

import "testing"

// Only what a grant can match is kept: the email, the groups, and the string
// claims a grant names. A claim no grant names stays with the token.
func TestAttributesKeepOnlyWhatAGrantMatches(t *testing.T) {
	p, err := Load("attrs", `
role viewer { allow read on runs }
grant viewer to claim "dept" = "eng"
grant viewer to email domain "example.com"
`, []string{"runs:read"})
	if err != nil {
		t.Fatal(err)
	}
	id := Identity{Subject: "s", Tenant: "t", Email: "a@example.com", Groups: []string{"ops"},
		Claims: map[string]any{"dept": "eng", "name": "Ana", "level": 3.0}}
	a := id.Attributes(p)
	if a.Email != "a@example.com" || len(a.Groups) != 1 || len(a.Claims) != 1 || a.Claims["dept"] != "eng" {
		t.Fatalf("kept %+v", a)
	}
	back := a.Identity("s", "t")
	if got := p.Roles(back); len(got) != 1 || got[0] != "viewer" {
		t.Fatalf("the kept attributes match %v", got)
	}
	c := a.Clone()
	c.Groups[0], c.Claims["dept"] = "x", "x"
	if a.Groups[0] != "ops" || a.Claims["dept"] != "eng" || a.Equal(c) || !a.Equal(a.Clone()) {
		t.Fatal("a clone shares its slices or maps")
	}
	if !(Attributes{}).IsZero() || a.IsZero() {
		t.Fatal("IsZero")
	}
}
