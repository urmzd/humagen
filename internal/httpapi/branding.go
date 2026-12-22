package httpapi

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/urmzd/humagen/internal/branding"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/spec"
)

// brandingRoutes serves the branding a person's workspace has: what the
// console shows once they sign in. The deployment's logo is public, like
// its icons, since the sign-in page shows it.
func (s *Server) brandingRoutes(mux *routes) {
	mux.HandleFunc("GET /api/v1/branding", s.authed("", s.getBranding))
	mux.HandleFunc("GET /api/v1/branding/logo", s.authed("", s.getBrandingLogo))
	mux.HandleFunc("GET /api/v1/branding/logo/dark", s.authed("", s.getBrandingLogoDark))
	mux.HandleFunc("GET /api/v1/branding/company-logo", s.authed("", s.getBrandingCompanyLogo))
	mux.HandleFunc("GET /api/v1/branding/company-logo/dark", s.authed("", s.getBrandingCompanyLogoDark))
	mux.HandleFunc("PUT /api/v1/branding", s.authed(auth.ProjectsGovern, s.putBranding))
	mux.HandleFunc("PUT /api/v1/branding/logos/{slot}", s.authed(auth.ProjectsGovern, s.putBrandingLogo))
	mux.HandleFunc("DELETE /api/v1/branding/logos/{slot}", s.authed(auth.ProjectsGovern, s.deleteBrandingLogo))
	mux.HandleFunc("GET /api/v1/branding/style.css", s.authed("", s.getBrandingStyle))
	mux.HandleFunc("GET /api/v1/branding/fonts/{name}", s.authed("", s.getBrandingFont))
	mux.HandleFunc("GET /branding/logo", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, s.Branding.For("").Logo)
	})
	mux.HandleFunc("GET /branding/logo/dark", func(w http.ResponseWriter, r *http.Request) {
		serveAsset(w, r, s.Branding.For("").LogoDark)
	})
	mux.HandleFunc("GET /branding/fonts/{name}", func(w http.ResponseWriter, r *http.Request) {
		serveFont(w, r, s.Branding.For(""))
	})
}

// brandingView is what the console reads to brand itself.
type brandingView struct {
	Name     string  `json:"name"`
	Wordmark string  `json:"wordmark"`
	Title    string  `json:"title"`
	Logo     *string `json:"logo"`
	// LogoDark is null to draw Logo in both themes.
	LogoDark *string `json:"logo_dark"`
	LogoAlt  string  `json:"logo_alt"`
	// LogoVector and LogoDarkVector are whether each logo is an SVG, drawn at
	// any size; a raster logo is never drawn larger than its pixels.
	LogoVector     bool `json:"logo_vector"`
	LogoDarkVector bool `json:"logo_dark_vector"`
	// CompanyLogo is null when the product's logo stands alone.
	CompanyLogo     *string `json:"company_logo"`
	CompanyLogoDark *string `json:"company_logo_dark"`
	CompanyLogoAlt  string  `json:"company_logo_alt"`
	Style           *string `json:"style"`
	// Starters are null for the console's own.
	Starters []spec.Starter    `json:"starters"`
	Copy     map[string]string `json:"copy"`
	// EntryAgent is the entry agent's agent name, which people see as Name.
	EntryAgent string `json:"entry_agent"`
	// TermsURL is null when the branding names no page of terms.
	TermsURL *string `json:"terms_url"`
	// Chosen is what the workspace's owners set in the console.
	Chosen brandingChosen `json:"chosen"`
}

// brandingChosen is the owners' own choices, "" where the files' stand.
type brandingChosen struct {
	Name        string   `json:"name"`
	AccentLight string   `json:"accent_light"`
	AccentDark  string   `json:"accent_dark"`
	Logos       []string `json:"logos"`
}

func (s *Server) getBranding(w http.ResponseWriter, _ *http.Request, who auth.Principal) {
	b, c, err := s.Branding.Resolve(who.Tenant)
	if err != nil {
		s.problem(w, err)
		return
	}
	// An address that changes with the choices, so a browser that drew the
	// last logo or accent reads the new one.
	at := func(path string) *string {
		if c.Version > 0 {
			path += "?v=" + strconv.Itoa(c.Version)
		}
		return &path
	}
	v := brandingView{Name: b.Name, Wordmark: b.Wordmark, Title: b.Title, LogoAlt: b.LogoAlt, CompanyLogoAlt: b.CompanyLogoAlt, Starters: b.Spec.Starters, Copy: b.Spec.Copy}
	v.EntryAgent, _ = s.P.EntryAgent(who.Tenant)
	v.Chosen = brandingChosen{Name: c.Name, AccentLight: string(c.Accent.Light), AccentDark: string(c.Accent.Dark), Logos: slices.AppendSeq([]string{}, maps.Keys(c.Logos))}
	slices.Sort(v.Chosen.Logos)
	if v.Copy == nil {
		v.Copy = map[string]string{}
	}
	if b.Logo != nil {
		v.Logo, v.LogoVector = at("/api/v1/branding/logo"), b.Logo.Type == spec.LogoTypes[".svg"]
	}
	if b.LogoDark != nil {
		v.LogoDark, v.LogoDarkVector = at("/api/v1/branding/logo/dark"), b.LogoDark.Type == spec.LogoTypes[".svg"]
	}
	if b.CompanyLogo != nil {
		v.CompanyLogo = at("/api/v1/branding/company-logo")
	}
	if b.CompanyLogoDark != nil {
		v.CompanyLogoDark = at("/api/v1/branding/company-logo/dark")
	}
	if b.CSS != "" {
		v.Style = at("/api/v1/branding/style.css")
	}
	if u := b.Spec.TermsURL; u != "" {
		v.TermsURL = &u
	}
	ok(w, http.StatusOK, v)
}

func (s *Server) getBrandingLogo(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	s.serveLogo(w, r, who, branding.SlotLogo)
}

func (s *Server) getBrandingLogoDark(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	s.serveLogo(w, r, who, branding.SlotLogoDark)
}

func (s *Server) getBrandingCompanyLogo(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	s.serveLogo(w, r, who, branding.SlotCompany)
}

func (s *Server) getBrandingCompanyLogoDark(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	s.serveLogo(w, r, who, branding.SlotCompanyDark)
}

// serveLogo answers one of a workspace's logos. An uploaded one is served
// so that opening it as a page runs nothing from it.
func (s *Server) serveLogo(w http.ResponseWriter, r *http.Request, who auth.Principal, slot string) {
	a, uploaded, err := s.Branding.LogoFile(who.Tenant, slot)
	if err != nil {
		s.problem(w, err)
		return
	}
	if uploaded {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	}
	serveAsset(w, r, a)
}

// putBranding sets the workspace's name and accent. It takes
// projects:govern, which owns the workspace, so one person's taste is not
// everyone's console.
func (s *Server) putBranding(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	var body struct {
		Name        string `json:"name"`
		AccentLight string `json:"accent_light"`
		AccentDark  string `json:"accent_dark"`
	}
	if !decode(w, r, &body) {
		return
	}
	_, err := s.Branding.Choose(who.Tenant, body.Name, spec.Pair{Light: spec.Color(body.AccentLight), Dark: spec.Color(body.AccentDark)})
	s.brandingChanged(w, r, who, "name and accent", err)
}

func (s *Server) putBrandingLogo(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	// One byte over the limit is read, so an oversized upload is told apart
	// from one that fits exactly.
	data, err := io.ReadAll(io.LimitReader(r.Body, branding.MaxLogo+1))
	if err != nil {
		fail(w, http.StatusBadRequest, "the logo could not be read")
		return
	}
	slot := r.PathValue("slot")
	_, err = s.Branding.SetLogo(who.Tenant, slot, data)
	s.brandingChanged(w, r, who, slot, err)
}

func (s *Server) deleteBrandingLogo(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	slot := r.PathValue("slot")
	_, err := s.Branding.ClearLogo(who.Tenant, slot)
	s.brandingChanged(w, r, who, slot, err)
}

// brandingChanged answers a change with the branding as it now stands.
func (s *Server) brandingChanged(w http.ResponseWriter, r *http.Request, who auth.Principal, what string, err error) {
	switch {
	case errors.Is(err, branding.ErrNoSlot):
		fail(w, http.StatusNotFound, "no logo of that kind")
	case errors.Is(err, branding.ErrInvalid):
		failCode(w, http.StatusBadRequest, "branding_invalid", detail(err, branding.ErrInvalid))
	case err != nil:
		s.problem(w, err)
	default:
		s.Log.Info("httpapi: branding changed", "subject", who.Subject, "tenant", who.Tenant, "what", what)
		s.getBranding(w, r, who)
	}
}

func (s *Server) getBrandingStyle(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	css := s.Branding.For(who.Tenant).CSS
	serveAsset(w, r, &branding.Asset{Type: "text/css; charset=utf-8", Body: []byte(css)})
}

func (s *Server) getBrandingFont(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	serveFont(w, r, s.Branding.For(who.Tenant))
}

// serveFont answers one of a brand's font files by the name it is served
// under, cached for a day: a change of file is a restart, which a
// stylesheet read again picks up.
func serveFont(w http.ResponseWriter, r *http.Request, b branding.Brand) {
	a, ok := b.Fonts[r.PathValue("name")]
	if !ok {
		fail(w, http.StatusNotFound, "no font of that name")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	serveAsset(w, r, &a)
}

func serveAsset(w http.ResponseWriter, r *http.Request, a *branding.Asset) {
	if a == nil {
		fail(w, http.StatusNotFound, "no branding of that kind is set")
		return
	}
	w.Header().Set("Content-Type", a.Type)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(a.Body))
}

// brandedFile answers a console file branding replaces: the page itself, the
// manifest and the icons. It reports false for any other.
func brandedFile(w http.ResponseWriter, r *http.Request, dir, file string, b *branding.Set) bool {
	if b == nil {
		return false
	}
	switch file {
	case "/index.html":
		raw, err := os.ReadFile(filepath.Join(dir, "index.html"))
		if err != nil {
			return false
		}
		w.Header().Set("Cache-Control", "no-cache")
		serveAsset(w, r, &branding.Asset{Type: "text/html; charset=utf-8", Body: b.Page(raw)})
	case "/manifest.webmanifest":
		raw, err := os.ReadFile(filepath.Join(dir, "manifest.webmanifest"))
		if err != nil {
			return false
		}
		serveAsset(w, r, &branding.Asset{Type: "application/manifest+json", Body: b.WebManifest(raw)})
	default:
		name := path.Base(file)
		icon, ok := b.Icons[name]
		if !ok || file != "/"+name {
			return false
		}
		serveAsset(w, r, &icon)
	}
	return true
}
