package auth

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// EmailConfig describes sign-in with a code sent to a person's address.
type EmailConfig struct {
	// Domains are the domains whose mailboxes may sign in, such as acme.com.
	// A domain under one is not one.
	Domains []string
	// Addresses are mailboxes that may sign in whatever their domain.
	Addresses []string
}

// Email is sign-in with a code sent to an address. It is a Provider with
// nobody to ask: whoever reads the mailbox is the person, so it proves less
// than the others do, and takes the operator's word for whose mailboxes count.
type Email struct {
	*Provider
	mailboxes
}

// mailboxes are the ones an operator lets sign in.
type mailboxes struct{ domains, addresses []string }

var (
	// mailbox is what a browser's email field takes, in lower case, with a
	// domain that has a dot. Quoted and non-ASCII names are not taken: two
	// that look alike would be two people.
	mailbox    = regexp.MustCompile(`^[a-z0-9.!#$%&'*+/=?^_{|}~-]{1,64}@` + mailDomain + `$`)
	domainName = regexp.MustCompile(`^` + mailDomain + `$`)

	// publicMail are domains where anyone can have a mailbox.
	publicMail = []string{
		"aol.com", "gmail.com", "gmx.com", "gmx.net", "googlemail.com", "hotmail.com", "icloud.com", "live.com", "mail.com", "me.com",
		"msn.com", "outlook.com", "proton.me", "protonmail.com", "yahoo.com", "yandex.com", "zoho.com",
	}
)

const (
	mailDomain = `(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])`
	// maxMailbox is the longest address mail is delivered to (RFC 5321).
	maxMailbox = 254
)

// Mailbox is an address as it is compared and mailed, and whether it is one.
func Mailbox(address string) (string, bool) {
	address = strings.ToLower(strings.TrimSpace(address))
	return address, len(address) <= maxMailbox && mailbox.MatchString(address)
}

// NewEmail returns sign-in by email for the mailboxes c names.
func NewEmail(c EmailConfig) (*Email, error) {
	if len(c.Domains) == 0 && len(c.Addresses) == 0 {
		return nil, errors.New("auth: email sign-in needs the domains or addresses that may sign in, or anyone with a mailbox could")
	}
	in, err := newMailboxes("email", c.Domains, c.Addresses)
	if err != nil {
		return nil, err
	}
	e := &Email{mailboxes: in}
	e.Provider = &Provider{ID: "email", Name: "Email", Issuer: "email", still: func(k Kept) bool { return e.Admits(k.Subject) }}
	return e, nil
}

// newMailboxes reads the domains and addresses a way to sign in lets in.
func newMailboxes(way string, domains, addresses []string) (mailboxes, error) {
	var in mailboxes
	for _, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if !domainName.MatchString(d) {
			return in, fmt.Errorf("auth: %s sign-in: %q is not a domain, such as acme.com", way, d)
		}
		if slices.Contains(publicMail, d) {
			return in, fmt.Errorf("auth: %s sign-in: anyone can have a mailbox at %s, so name the addresses there that may sign in", way, d)
		}
		in.domains = append(in.domains, d)
	}
	for _, a := range addresses {
		address, ok := Mailbox(a)
		if !ok {
			return in, fmt.Errorf("auth: %s sign-in: %q is not an email address", way, a)
		}
		in.addresses = append(in.addresses, address)
	}
	return in, nil
}

// Admits reports whether a mailbox may sign in.
func (m mailboxes) Admits(address string) bool {
	_, domain, _ := strings.Cut(address, "@")
	return slices.Contains(m.addresses, address) || slices.Contains(m.domains, domain)
}

// Proven is who reads address, as a session keeps them. The caller has seen
// the code sent there come back.
func (e *Email) Proven(address string) (Kept, error) {
	address, ok := Mailbox(address)
	if !ok || !e.Admits(address) {
		return Kept{}, ErrNotAdmitted
	}
	// An address says no name, so the person is called what its owner chose.
	name, _, _ := strings.Cut(address, "@")
	return e.keep(providerPerson{Subject: address, Name: name, Email: address, Account: address}), nil
}
