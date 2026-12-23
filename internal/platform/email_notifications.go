package platform

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/notifications"
	"github.com/urmzd/humagen/pkg/prefs"
)

// MaxEmailRecipients is the most mailboxes one workspace maps.
const MaxEmailRecipients = 5000

// Email delivery bounds.
const (
	// DefaultEmailWorkers is how many people are sent email at once when
	// EmailConfig.Workers is zero, and MaxEmailWorkers the most it may be.
	DefaultEmailWorkers = 8
	MaxEmailWorkers     = 64
)

type EmailConfig struct {
	Sender    notifications.EmailSender
	PublicURL string
	// Recipients is an operator-owned tenant -> subject -> mailbox mapping.
	// Delivery still needs the subject's current standing policy and project access.
	Recipients map[string]map[string]string
	// Workers is how many people are sent email at once. Zero is
	// DefaultEmailWorkers.
	Workers int
}

type emailRecipient struct{ tenant, subject, address string }

func emailRecipients(cfg *EmailConfig) []emailRecipient {
	out := []emailRecipient{}
	if cfg != nil {
		for tenant, people := range cfg.Recipients {
			for subject, address := range people {
				out = append(out, emailRecipient{tenant, subject, address})
			}
		}
	}
	slices.SortFunc(out, func(a, b emailRecipient) int {
		if n := strings.Compare(a.tenant, b.tenant); n != 0 {
			return n
		}
		return strings.Compare(a.subject, b.subject)
	})
	return out
}
func validateEmail(cfg *EmailConfig) error {
	if cfg == nil {
		return nil
	}
	u, err := url.Parse(cfg.PublicURL)
	if cfg.Sender == nil || err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("platform: email needs a sender and an absolute public HTTP(S) URL")
	}
	if cfg.Workers < 0 || cfg.Workers > MaxEmailWorkers {
		return fmt.Errorf("platform: email workers are 1 to %d", MaxEmailWorkers)
	}
	for _, people := range cfg.Recipients {
		if len(people) > MaxEmailRecipients {
			return errors.New("platform: too many email recipients")
		}
	}
	for _, r := range emailRecipients(cfg) {
		if r.tenant == "" || r.subject == "" || len(r.tenant) > 256 || len(r.subject) > 512 || strings.ContainsAny(r.tenant+r.subject+r.address, "\x00\r\n") {
			return errors.New("platform: invalid email recipient mapping")
		}
		if _, err := mail.ParseAddress(r.address); err != nil {
			return errors.New("platform: invalid email recipient mailbox")
		}
	}
	return nil
}

// EmailAvailable discloses only whether this human has a configured delivery
// target and standing permissions. It never returns someone else's mailbox.
func (p *Platform) EmailAvailable(who auth.Principal) bool {
	if p.cfg.Email == nil || who.Kind != auth.User || who.Subject == "" || p.cfg.Email.Recipients[who.Tenant][who.Subject] == "" {
		return false
	}
	return len(p.byPolicy(who.Tenant, who.Subject).Granted()) > 0
}

// newEmailOut is how email reaches the people the operator mapped a mailbox
// for: on the shared worker (outbound.go), with their own opt-in. Nil when no
// email is configured.
func (p *Platform) newEmailOut() *outbound {
	cfg := p.cfg.Email
	if cfg == nil || len(cfg.Recipients) == 0 {
		return nil
	}
	workers := cfg.Workers
	if workers == 0 {
		workers = DefaultEmailWorkers
	}
	mapped := map[string]map[string]bool{}
	for _, r := range emailRecipients(cfg) {
		if mapped[r.tenant] == nil {
			mapped[r.tenant] = map[string]bool{}
		}
		mapped[r.tenant][r.subject] = r.address != ""
	}
	return &outbound{
		p: p, name: "email", store: p.EmailNotifications, workers: workers,
		people:  func() (map[string]map[string]bool, error) { return mapped, nil },
		allowed: func(who auth.Principal, own prefs.Personal) bool { return p.EmailAvailable(who) && own.Email },
		send: func(ctx context.Context, who auth.Principal, d Notification) error {
			w := p.wording(who.Tenant)
			return cfg.Sender.Send(ctx, notifications.EmailMessage{
				ID: d.ID, To: cfg.Recipients[who.Tenant][who.Subject], Subject: w.EmailSubject,
				Body: fmt.Sprintf("%s\n\n%s/alerts\n\n%s", emailIntro(w, len(d.Items)), strings.TrimRight(cfg.PublicURL, "/"), w.EmailFooter),
			})
		},
	}
}

// DeliverEmailNotifications sends the email that is due and returns how many
// were sent (outbound.deliver).
func (p *Platform) DeliverEmailNotifications(ctx context.Context) (int, error) {
	return p.emailOut.deliver(ctx)
}

func emailIntro(w Wording, count int) string {
	if count == 1 {
		return w.EmailSingle
	}
	return strings.ReplaceAll(w.EmailMultiple, "{count}", fmt.Sprint(count))
}
