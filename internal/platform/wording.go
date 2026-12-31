package platform

import (
	"strings"

	"github.com/urmzd/humagen/pkg/inbox"
)

// Wording is a workspace's product name and the text its branding replaces
// (docs/reference/spec.md#branding). An empty field is Humagen's own.
type Wording struct {
	// Name is the product's name, which Humagen's own text says in place of
	// "Humagen" and a replacement says for {name}.
	Name          string
	WelcomeTitle  string
	WelcomeText   string
	EmailSubject  string
	EmailSingle   string
	EmailMultiple string
	EmailFooter   string
	PushMultiple  string
	PushOn        string
	PushOther     string
	// PushKinds is what a notification says of one update, by its kind,
	// where the person has not asked for details.
	PushKinds map[inbox.Kind]string
}

// wording is the tenant's text, every field filled: its branding's, else
// Humagen's under the product's name.
func (p *Platform) wording(tenant string) Wording {
	var w Wording
	if p.cfg.Wording != nil {
		w = p.cfg.Wording(tenant)
	}
	name := w.Name
	if name == "" {
		name = SystemDisplay
	}
	pick := func(own, humagen string) string {
		if own == "" {
			return strings.ReplaceAll(humagen, "Humagen", name)
		}
		return strings.ReplaceAll(own, "{name}", name)
	}
	kinds := make(map[inbox.Kind]string, len(pushKinds))
	for kind, humagen := range pushKinds {
		kinds[kind] = pick(w.PushKinds[kind], humagen)
	}
	return Wording{
		Name:          name,
		WelcomeTitle:  pick(w.WelcomeTitle, welcomeTitle),
		WelcomeText:   pick(w.WelcomeText, welcomeText),
		EmailSubject:  pick(w.EmailSubject, emailSubject),
		EmailSingle:   pick(w.EmailSingle, emailSingle),
		EmailMultiple: pick(w.EmailMultiple, emailMultiple),
		EmailFooter:   pick(w.EmailFooter, emailFooter),
		PushMultiple:  pick(w.PushMultiple, pushMultiple),
		PushOn:        pick(w.PushOn, pushOn),
		PushOther:     pick(w.PushOther, pushOther),
		PushKinds:     kinds,
	}
}
