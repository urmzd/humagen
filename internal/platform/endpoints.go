package platform

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/auth"
)

// Compatible endpoints. A provider's base URL is any server that speaks its
// kind's API: OpenAI's, Anthropic's or Google's. Servers of open models speak
// one or more of them.

const (
	// maxFoundModels bounds the models one look-up lists.
	maxFoundModels = 500
	// maxModelList bounds the answer it reads.
	maxModelList = 4 << 20
	// findModelsTimeout bounds one look-up.
	findModelsTimeout = 10 * time.Second
)

// apiRoot is a base URL as the kind's client wants it, whichever of the
// server's addresses a person pasted. OpenAI's client is given the /v1
// address; Anthropic's and Google's add their version themselves.
func apiRoot(kind, base string) string {
	base = strings.TrimRight(base, "/")
	var ends []string
	switch kind {
	case KindOpenAI:
		ends = []string{"/chat/completions", "/responses", "/models"}
	case KindAnthropic:
		ends = []string{"/messages", "/models", "/v1"}
	case KindGoogle:
		ends = []string{"/models", "/v1beta"}
	}
	for _, end := range ends {
		base = strings.TrimSuffix(base, end)
	}
	return base
}

// googleEndpoint is a client that sends Gemini API requests to the server at
// base, over client. The key is left out when the server takes none.
func googleEndpoint(base string, keyed bool, client *http.Client) (*http.Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, errors.New("the base URL could not be read")
	}
	next := http.DefaultTransport
	if client != nil {
		next = client.Transport
	}
	return noRedirect(googleTransport{base: u, keyed: keyed, next: next}), nil
}

type googleTransport struct {
	base  *url.URL
	keyed bool
	next  http.RoundTripper
}

func (t googleTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.URL.Scheme, req.URL.Host, req.Host = t.base.Scheme, t.base.Host, t.base.Host
	req.URL.Path, req.URL.RawPath = strings.TrimRight(t.base.Path, "/")+r.URL.Path, ""
	if !t.keyed {
		req.Header.Del("X-Goog-Api-Key")
	}
	return t.next.RoundTrip(req)
}

// FindModels asks a provider, as someone is writing it, which models it
// serves. Nothing is saved and no tokens are spent. With no key given, the
// provider saved as name is asked with its own, but only at the address and
// kind it was given for.
func (p *Platform) FindModels(ctx context.Context, who auth.Principal, name string, in ModelProviderInput) ([]string, error) {
	if !who.Can(auth.ClientsWrite) {
		return nil, auth.ErrForbidden
	}
	if in.Vertex != nil || in.Bedrock != nil || in.WorkloadIdentity != nil || in.Kind == KindFireworks {
		return nil, fmt.Errorf("%w: this provider lists no models here; type the model's name", ErrModelProvider)
	}
	m := ModelProvider{Name: "new", Kind: in.Kind, BaseURL: apiRoot(in.Kind, strings.TrimSpace(in.BaseURL)), KeyRef: strings.TrimSpace(in.KeyRef)}
	key := strings.TrimSpace(in.Key)
	if key != "" && m.KeyRef != "" {
		return nil, fmt.Errorf("%w: give a key or a reference to one, not both", ErrModelProvider)
	}
	if had, ok := p.workspaceProvider(who.Tenant, name); ok && key == "" && m.KeyRef == "" &&
		had.Kind == m.Kind && had.BaseURL == m.BaseURL && had.Vertex == nil && had.Bedrock == nil {
		m = had
	}
	shape := m
	shape.KeyStored = shape.KeyStored || key != ""
	if err := p.checkProviderShape(shape); err != nil {
		return nil, err
	}
	if key == "" {
		var err error
		if key, err = p.modelKey(who.Tenant, m)(ctx); err != nil {
			return nil, err
		}
	}
	return listModels(ctx, m.Kind, m.BaseURL, key)
}

func listModels(ctx context.Context, kind, base, key string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, findModelsTimeout)
	defer cancel()
	var at, header string
	switch kind {
	case KindAnthropic:
		at, header = cmp.Or(base, "https://api.anthropic.com")+"/v1/models?limit=1000", "X-Api-Key"
	case KindGoogle:
		at, header = cmp.Or(base, "https://generativelanguage.googleapis.com")+"/v1beta/models?pageSize=1000", "X-Goog-Api-Key"
	default:
		at, header = cmp.Or(base, native.DefaultOpenAIBaseURL)+"/models", "Authorization"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: the base URL could not be read", ErrModelProvider)
	}
	if kind == KindAnthropic {
		req.Header.Set("Anthropic-Version", "2023-06-01")
	}
	if key != "" {
		if header == "Authorization" {
			key = "Bearer " + key
		}
		req.Header.Set(header, key)
	}
	res, err := noRedirect(http.DefaultTransport).Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: no server answered at that address", ErrModelProvider)
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w: the key was refused (%d)", ErrModelProvider, res.StatusCode)
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("%w: the server answered %d to a list of its models", ErrModelProvider, res.StatusCode)
	}
	// OpenAI and Anthropic list data[].id, Google models[].name.
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, maxModelList)).Decode(&body); err != nil {
		return nil, fmt.Errorf("%w: the server's list of models could not be read", ErrModelProvider)
	}
	out := []string{}
	for _, m := range body.Data {
		out = append(out, m.ID)
	}
	for _, m := range body.Models {
		out = append(out, strings.TrimPrefix(m.Name, "models/"))
	}
	out = slices.DeleteFunc(out, func(id string) bool { return id == "" || len(id) > 200 })
	slices.Sort(out)
	out = slices.Compact(out)
	return out[:min(len(out), maxFoundModels)], nil
}
