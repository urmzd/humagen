package httpapi

import (
	htmltemplate "html/template"
	"net/http"
	"path"
	"path/filepath"

	"github.com/urmzd/humagen/internal/branding"
	"github.com/urmzd/humagen/pkg/spec"
)

// The pages of a sign-in this server draws itself, between the console's card
// and an identity provider's page: which way to sign in, an address and its
// code, and a command's question. They need no script and no console, and are
// drawn as the console's title card is (apps/console/src/TitleCard.tsx): the
// deployment's mark over one column, on the middle of the page.

// signInPage is one of them.
type signInPage struct {
	Title string
	// Ask is the question, for a command here or, with Paste, elsewhere.
	Ask, Paste bool
	// App says it is the Humagen app that asks.
	App  bool
	Host string
	// Choices are the ways to sign in, when there are several.
	Choices []signInChoice
	// Links are the same for a browser that was sent to sign in.
	Links []signInLink
	// Code is what to paste in the terminal.
	Code string
	// Email asks for an address, or for the code sent to one.
	Email *emailPage
	// Onward is where the page goes by itself. It is a page and not a
	// redirect because a browser holds every redirect after a form to the
	// form-action of the page the form was on, which can name neither the
	// provider's own hops nor the command's port.
	Onward htmltemplate.URL

	Look signInLook
}

// signInLook is the deployment's own part of these pages.
type signInLook struct {
	Name string
	// Logo is the deployment's, drawn in place of Humagen's mark.
	Logo, LogoDark bool
	LogoAlt        string
	// Font is the console's, where the server serves one.
	Font string
	// Colors and Style are the deployment's palette and fonts.
	Colors, Style htmltemplate.CSS
}

// newSignInLook is what the deployment's branding says of these pages. A
// workspace's own is not known before a person has signed in.
func newSignInLook(set *branding.Set, webDir string) signInLook {
	b := branding.Default()
	if set != nil {
		b = set.System
	}
	l := signInLook{Name: b.Name, Logo: b.Logo != nil, LogoDark: b.LogoDark != nil, LogoAlt: b.LogoAlt, Style: htmltemplate.CSS(b.CSS)}
	if webDir != "" {
		// The build names the file by its content.
		if found, _ := filepath.Glob(filepath.Join(webDir, "assets", "ibm-plex-sans-latin-wght-normal-*.woff2")); len(found) == 1 {
			l.Font = path.Join("/assets", filepath.Base(found[0]))
		}
	}
	if p := b.Spec.Palette; p != nil {
		light, dark := "", ""
		for name, pair := range map[string]*spec.Pair{"--bg": p.Surface, "--fg": p.Text} {
			if pair == nil {
				continue
			}
			if pair.Light != "" {
				light += name + ":" + pair.Light.Hex() + ";"
			}
			if pair.Dark != "" {
				dark += name + ":" + pair.Dark.Hex() + ";"
			}
		}
		l.Colors = htmltemplate.CSS(":root{" + light + "}@media (prefers-color-scheme:dark){:root{" + dark + "}}")
	}
	return l
}

// The colors are the console's (packages/renderweb/src/theme.css).
var signInTemplate = htmltemplate.Must(htmltemplate.New("sign-in").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
{{if .Onward}}<meta http-equiv="refresh" content="0;url={{.Onward}}">
{{end}}<title>{{.Title}} | {{.Look.Name}}</title>
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<style>
{{if .Look.Font}}@font-face { font-family: "IBM Plex Sans Variable"; src: url("{{.Look.Font}}"); font-weight: 100 700; font-display: swap; }
{{end}}:root { color-scheme: light dark; --bg: oklch(1 0 0); --fg: oklch(0.07 0 0); }
@media (prefers-color-scheme: dark) { :root { --bg: oklch(0.18 0 0); --fg: oklch(1 0 0); } }
{{.Look.Colors}}
:root { --quiet: color-mix(in oklab, var(--fg) 72%, var(--bg)); --line: color-mix(in oklab, var(--fg) 16%, var(--bg)); --edge: color-mix(in oklab, var(--fg) 50%, var(--bg)); --font-aui-sans: "IBM Plex Sans Variable", system-ui, sans-serif; }
{{.Look.Style}}
* { box-sizing: border-box; }
body { display: grid; min-height: 100vh; min-height: 100dvh; margin: 0; padding: 2rem 1.5rem; align-content: safe center; justify-content: center; grid-template-columns: minmax(0, 24rem); background: var(--bg); color: var(--fg); font-family: var(--font-aui-sans); font-size: 1rem; line-height: 1.5; text-align: center; }
.mark { display: block; width: 3.5rem; height: 3.5rem; margin: 0 auto; }
.logo { width: auto; max-width: 100%; }
.name { margin: .5rem 0 0; font-size: 1.125rem; font-weight: 600; letter-spacing: -.01em; }
h1 { margin: 2rem 0 .5rem; font-size: 1.5rem; line-height: 1.25; letter-spacing: -.02em; text-wrap: balance; }
p { margin: 0 0 1rem; color: var(--quiet); text-wrap: balance; }
strong { color: var(--fg); overflow-wrap: anywhere; }
form, .ways { margin: 1.25rem auto 0; max-width: 20rem; }
label { display: block; margin-bottom: .375rem; font-weight: 500; text-align: left; }
input, button, .way { display: block; width: 100%; min-height: 2.75rem; border: 1px solid var(--line); border-radius: .5rem; font: inherit; }
input { margin-bottom: .75rem; padding: 0 .75rem; border-color: var(--edge); background: var(--bg); color: var(--fg); }
input[name=code] { font-size: 1.25rem; font-variant-numeric: tabular-nums; letter-spacing: .15em; text-align: center; }
button, .way { margin-bottom: .5rem; padding: .5rem 1rem; background: var(--bg); color: var(--fg); font-weight: 500; text-decoration: none; cursor: pointer; }
button:first-of-type, .way:first-of-type { border-color: transparent; background: var(--fg); color: var(--bg); }
button:hover, .way:hover { opacity: .85; }
:focus-visible { outline: 2px solid var(--fg); outline-offset: 2px; }
input:focus-visible { outline-offset: -1px; }
a, form .plain { color: var(--fg); text-decoration: underline; text-underline-offset: .2em; }
form .plain, .plain { display: inline-flex; align-items: center; width: auto; min-height: 2.75rem; margin: 0; padding: .5rem; border: 0; background: none; color: var(--fg); font-weight: 400; }
.else { display: flex; flex-wrap: wrap; align-items: center; justify-content: center; gap: 0 1rem; margin-top: 1rem; }
.else form { margin: 0; }
[role=alert] { max-width: 20rem; margin: .75rem auto 1rem; padding: .625rem .75rem; border: 1px solid var(--edge); border-radius: .5rem; color: var(--fg); }
code { display: block; margin: 1.25rem 0; padding: .75rem 1rem; border: 1px solid var(--edge); border-radius: .5rem; font: .875rem/1.5 ui-monospace, monospace; text-align: left; overflow-wrap: anywhere; user-select: all; }
small { display: block; margin-top: 1rem; color: var(--quiet); font-size: .875rem; }
</style>
</head>
<body>
<main>
{{with .Look}}{{if .Logo}}<picture>{{if .LogoDark}}<source media="(prefers-color-scheme: dark)" srcset="/branding/logo/dark">{{end}}<img class="mark logo" src="/branding/logo" alt="{{.LogoAlt}}"></picture>
{{else}}<svg class="mark" viewBox="4 4 24 24" fill="currentColor" aria-hidden="true"><rect x="5" y="5" width="9" height="9" rx="2.5"/><rect x="18" y="5" width="9" height="9" rx="2.5"/><rect x="5" y="18" width="9" height="9" rx="2.5"/><rect x="18" y="18" width="9" height="9" rx="2.5"/></svg>
{{end}}<p class="name"><strong>{{.Name}}</strong></p>
{{end}}<h1>{{.Title}}</h1>
{{if .Ask}}<p>{{if .App}}The Humagen app on this device{{else if .Paste}}humagenctl on another computer{{else}}humagenctl on this computer{{end}} asks to sign in to <strong>{{.Host}}</strong> as you. It can then do what you can do there, for up to 24 hours.</p>
<form method="post">{{range .Choices}}<button type="submit" name="provider" value="{{.ID}}">Continue with {{.Name}}</button>
{{else}}<button type="submit">Continue</button>{{end}}</form>
<small>If you did not just {{if .App}}press Sign In in the app{{else}}run humagenctl login{{if .Paste}} yourself{{end}}{{end}}, close this page.</small>
{{else if .Links}}<div class="ways">{{range .Links}}<a class="way" href="{{.To}}">Continue with {{.Name}}</a>
{{end}}</div>
{{else if .Email}}{{with .Email}}{{if .Problem}}<p role="alert">{{.Problem}}</p>
{{end}}{{if .To}}<p>If <strong>{{.To}}</strong> may sign in here, a code is on its way there.</p>
<form method="post" action="/auth/email/code"><label for="code">Code</label><input id="code" name="code" inputmode="numeric" autocomplete="one-time-code" maxlength="16" required autofocus><button type="submit">Continue</button></form>
<div class="else"><form method="post" action="/auth/email"><input type="hidden" name="address" value="{{.To}}"><button type="submit" class="plain">Send another code</button></form>
<a class="plain" href="/auth/email?another=address">Use another address</a></div>
{{else}}<p>We send a one-time code to a mailbox you can open now. There is no password.</p>
<form method="post" action="/auth/email"><label for="address">Email address</label><input id="address" name="address" type="email" autocomplete="email" maxlength="254" value="{{.Typed}}" required autofocus><button type="submit">Send Code</button></form>
{{with .Other}}<div class="else"><a class="plain" href="{{.}}">Sign in another way</a></div>
{{end}}{{end}}{{end}}{{else if .Code}}<code>{{.Code}}</code>
<small>It works once, for 5 minutes, in the terminal where you ran humagenctl login. Give it to nobody: it signs them in as you.</small>
{{else}}<p><a href="{{.Onward}}">Continue</a> if this page does not move on.</p>
{{end}}</main>
</body>
</html>
`))

func (a *Authn) showSignInPage(w http.ResponseWriter, status int, d signInPage) {
	d.Look = a.look
	if d.Look.Name == "" {
		d.Look = newSignInLook(nil, "")
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = signInTemplate.Execute(w, d)
}
