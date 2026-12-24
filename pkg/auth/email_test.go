package auth_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/urmzd/humagen/pkg/auth"
)

func TestEmailSignsInOnlyTheMailboxesNamed(t *testing.T) {
	e, err := auth.NewEmail(auth.EmailConfig{Domains: []string{"Acme.com"}, Addresses: []string{"Contractor@gmail.com"}})
	if err != nil {
		t.Fatal(err)
	}
	for typed, want := range map[string]string{
		" Ada@ACME.com ":                      "ada@acme.com",
		"contractor@gmail.com":                "contractor@gmail.com",
		"other@gmail.com":                     "",
		"ada@sub.acme.com":                    "",
		"ada@notacme.com":                     "",
		"ada@acme.com.evil.com":               "",
		"ada@evil.com@acme.com":               "",
		"Ada <ada@acme.com>":                  "",
		"\"a b\"@acme.com":                    "",
		"ada@acme.com\r\nBcc: x":              "",
		"аda@acme.com":                        "", // a Cyrillic letter
		strings.Repeat("a", 65) + "@acme.com": "",
		"@acme.com":                           "",
		"":                                    "",
	} {
		kept, err := e.Proven(typed)
		if want == "" {
			if !errors.Is(err, auth.ErrNotAdmitted) {
				t.Errorf("%q signs in as %+v, %v", typed, kept, err)
			}
			continue
		}
		if err != nil || kept.Subject != want {
			t.Errorf("%q = %+v, %v", typed, kept, err)
		}
	}

	kept, err := e.Proven("ada@acme.com")
	if err != nil {
		t.Fatal(err)
	}
	who, err := e.Recall(kept, "acme", auth.DefaultPolicy())
	if err != nil || who.Subject != "email:ada@acme.com" || who.Name != "ada" || who.Email != "ada@acme.com" || len(who.Roles) != 0 {
		t.Fatalf("recalled %+v, %v", who, err)
	}
	// A mailbox the operator takes off the list is out at its next request.
	narrowed, err := auth.NewEmail(auth.EmailConfig{Addresses: []string{"contractor@gmail.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := narrowed.Recall(kept, "acme", auth.DefaultPolicy()); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Fatalf("a mailbox no longer named is still signed in: %v", err)
	}
}

func TestEmailNeedsMailboxesThatAreSomebodys(t *testing.T) {
	for want, c := range map[string]auth.EmailConfig{
		"anyone with a mailbox could":   {},
		"anyone can have a mailbox at":  {Domains: []string{"GMail.com"}},
		"is not a domain":               {Domains: []string{"@acme.com"}},
		"is not an email address":       {Addresses: []string{"acme.com"}},
		`"localhost" is not a domain`:   {Domains: []string{"localhost"}},
		`"*.acme.com" is not a domain,`: {Domains: []string{"*.acme.com"}},
	} {
		if _, err := auth.NewEmail(c); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %q", c, err, want)
		}
	}
}
