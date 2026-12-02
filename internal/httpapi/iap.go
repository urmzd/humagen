package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/urmzd/humagen/pkg/auth"
)

const (
	// IAPIssuer is the issuer of every assertion Identity-Aware Proxy signs.
	IAPIssuer = "https://cloud.google.com/iap"
	// IAPKeysURL is where Google publishes the keys IAP signs with.
	IAPKeysURL = "https://www.gstatic.com/iap/verify/public_key-jwk"
	// iapAssertion is the header IAP puts its signed assertion in.
	iapAssertion = "X-Goog-Iap-Jwt-Assertion"

	// Google's limits for an assertion
	// (https://cloud.google.com/iap/docs/signed-headers-howto): 30 seconds of
	// clock skew either way, and a lifetime of at most 10 minutes plus twice
	// the skew.
	iapSkew        = 30 * time.Second
	iapMaxLifetime = 10*time.Minute + 2*iapSkew

	// How long keys are kept when Google's response names no max-age, and
	// the bounds on one it names.
	iapKeysTTL    = time.Hour
	iapKeysMinTTL = 5 * time.Minute
	iapKeysMaxTTL = 24 * time.Hour
	// iapFetchTimeout bounds one read of the keys.
	iapFetchTimeout = 10 * time.Second
	// iapUnknownKidEvery is how often an unknown key id may make the keys be
	// read again, so assertions naming made-up ids cannot hammer Google.
	iapUnknownKidEvery = 30 * time.Second
	// iapMaxBackoff caps the wait between failed reads.
	iapMaxBackoff = 5 * time.Minute
	// iapMaxKeysBody caps the size of the key set read.
	iapMaxKeysBody = 1 << 20
)

// iapAudiencePattern is the aud IAP writes for a global backend service.
var iapAudiencePattern = regexp.MustCompile(`^/projects/[0-9]+/global/backendServices/[0-9]+$`)

// IAPConfig is what -auth=iap needs.
type IAPConfig struct {
	// Addr is the listen address. It must be loopback: a proxy in the same
	// pod forwards what the load balancer sends.
	Addr string
	// PublicURL is the HTTPS origin people open, behind IAP.
	PublicURL string
	Tenant    string
	Policy    *auth.Policy
	// Audience is the backend service IAP guards, exactly as IAP writes it
	// in aud: /projects/<number>/global/backendServices/<id>.
	Audience string
	// Domain, when set, is the only Google Workspace or Cloud Identity
	// domain (the hd claim) let in. IAP's own policy decides first.
	Domain string
	// KeysURL is where the signing keys are read; empty is IAPKeysURL.
	KeysURL string
	// FetchTimeout bounds one read of the keys; zero is 10 seconds.
	FetchTimeout time.Duration
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// NewIAPAuthn authenticates by the assertion Google Cloud Identity-Aware
// Proxy signs for every request it lets through. The assertion is verified
// here, signature, key id, issuer, audience and time, so nothing between IAP
// and this server is trusted to vouch for anyone. The unsigned
// X-Goog-Authenticated-User-* headers are never read. The keys are read in
// the background until ctx ends.
func NewIAPAuthn(ctx context.Context, c IAPConfig) (*Authn, error) {
	p, err := newProxyAuth("iap", c.Addr, c.PublicURL, c.Tenant)
	if err != nil {
		return nil, err
	}
	if !iapAudiencePattern.MatchString(c.Audience) {
		return nil, fmt.Errorf("-auth=iap requires -iap-audience, /projects/<number>/global/backendServices/<id>, not %q", c.Audience)
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	keys := newIAPKeys(c)
	go keys.run(ctx)
	p.name = "IAP"
	p.hint = "open Humagen at its public URL, where Google Cloud Identity-Aware Proxy signs you in"
	p.policy = c.Policy
	p.person = func(r *http.Request) (auth.Principal, error) {
		a, err := verifyIAP(r, keys, c)
		if err != nil {
			return auth.Principal{}, err
		}
		return auth.IAPPrincipal(c.Tenant, a.Sub, a.Email, c.Policy)
	}
	return &Authn{Secure: true, proxy: p}, nil
}

// iapAssertionClaims are the claims read from an assertion. aud is a string:
// an array, which JWT allows, is refused.
type iapAssertionClaims struct {
	Iss   string `json:"iss"`
	Aud   string `json:"aud"`
	Sub   string `json:"sub"`
	Email string `json:"email"`
	HD    string `json:"hd"`
	Iat   *int64 `json:"iat"`
	Exp   *int64 `json:"exp"`
}

// verifyIAP verifies the request's one assertion and returns its claims.
// Every failure is auth.ErrUnauthenticated.
func verifyIAP(r *http.Request, keys *iapKeys, c IAPConfig) (iapAssertionClaims, error) {
	var none iapAssertionClaims
	values := r.Header.Values(iapAssertion)
	if len(values) != 1 || values[0] == "" {
		return none, auth.ErrUnauthenticated
	}
	jws, err := jose.ParseSigned(values[0], []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(jws.Signatures) != 1 {
		return none, auth.ErrUnauthenticated
	}
	kid := jws.Signatures[0].Protected.KeyID
	if kid == "" || jws.Signatures[0].Protected.Algorithm != string(jose.ES256) {
		return none, auth.ErrUnauthenticated
	}
	key, err := keys.key(r.Context(), kid)
	if err != nil {
		return none, fmt.Errorf("%w: %v", auth.ErrUnauthenticated, err)
	}
	payload, err := jws.Verify(key)
	if err != nil {
		return none, auth.ErrUnauthenticated
	}
	var a iapAssertionClaims
	if err := json.Unmarshal(payload, &a); err != nil {
		return none, auth.ErrUnauthenticated
	}
	if a.Iss != IAPIssuer || a.Aud != c.Audience || a.Sub == "" || a.Email == "" || a.Iat == nil || a.Exp == nil {
		return none, auth.ErrUnauthenticated
	}
	now := c.Now()
	iat, exp := time.Unix(*a.Iat, 0), time.Unix(*a.Exp, 0)
	if iat.After(now.Add(iapSkew)) || !now.Before(exp.Add(iapSkew)) || !exp.After(iat) || exp.Sub(iat) > iapMaxLifetime {
		return none, auth.ErrUnauthenticated
	}
	if c.Domain != "" && a.HD != c.Domain {
		return none, auth.ErrUnauthenticated
	}
	return a, nil
}

// iapKeys is IAP's signing keys, read from Google in the background and kept
// until they expire. A key id it does not hold makes it read the keys again,
// at most every iapUnknownKidEvery. Expired keys are never used: until a read
// succeeds, nobody is let in.
type iapKeys struct {
	url    string
	client *http.Client
	now    func() time.Time

	// fetch is held for one read, so concurrent misses make one request.
	fetch sync.Mutex

	mu       sync.Mutex
	keys     map[string]*ecdsa.PublicKey
	expires  time.Time
	lastTry  time.Time
	failures int
}

func newIAPKeys(c IAPConfig) *iapKeys {
	url := c.KeysURL
	if url == "" {
		url = IAPKeysURL
	}
	timeout := c.FetchTimeout
	if timeout <= 0 {
		timeout = iapFetchTimeout
	}
	return &iapKeys{url: url, client: &http.Client{Timeout: timeout}, now: c.Now}
}

// backoff is how long to wait after n failed reads in a row.
func backoff(n int) time.Duration {
	if n <= 0 {
		return 0
	}
	if n > 9 {
		return iapMaxBackoff
	}
	return min(time.Second<<(n-1), iapMaxBackoff)
}

// run reads the keys now and again before they expire, backing off after a
// failed read, until ctx ends.
func (k *iapKeys) run(ctx context.Context) {
	for {
		var wait time.Duration
		if err := k.refresh(ctx); err != nil {
			k.mu.Lock()
			wait = backoff(k.failures)
			k.mu.Unlock()
		} else {
			k.mu.Lock()
			wait = max(k.expires.Sub(k.now())/2, time.Second)
			k.mu.Unlock()
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// key returns the key with id kid, reading the keys again when they have
// expired or do not hold it, as backoff and iapUnknownKidEvery allow.
func (k *iapKeys) key(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	if key, ok := k.cached(kid); ok {
		return key, nil
	}
	if !k.mayRead() {
		return nil, errors.New("iap: no current key with that id")
	}
	k.fetch.Lock()
	defer k.fetch.Unlock()
	// Another request may have read them while this one waited.
	if key, ok := k.cached(kid); ok {
		return key, nil
	}
	if !k.mayRead() {
		return nil, errors.New("iap: no current key with that id")
	}
	if err := k.read(ctx); err != nil {
		return nil, err
	}
	if key, ok := k.cached(kid); ok {
		return key, nil
	}
	return nil, errors.New("iap: no key with that id")
}

func (k *iapKeys) cached(kid string) (*ecdsa.PublicKey, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.now().Before(k.expires) {
		return nil, false
	}
	key, ok := k.keys[kid]
	return key, ok
}

// mayRead reports whether a read on demand is allowed now: not within the
// backoff of a failed read, and, while the keys are current, not within
// iapUnknownKidEvery of the last read.
func (k *iapKeys) mayRead() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	if k.lastTry.IsZero() {
		return true
	}
	if k.failures > 0 {
		return !now.Before(k.lastTry.Add(backoff(k.failures)))
	}
	if now.Before(k.expires) {
		return !now.Before(k.lastTry.Add(iapUnknownKidEvery))
	}
	return true
}

// refresh reads the keys, one read at a time.
func (k *iapKeys) refresh(ctx context.Context) error {
	k.fetch.Lock()
	defer k.fetch.Unlock()
	return k.read(ctx)
}

// read fetches the key set and keeps its P-256 keys. The caller holds fetch.
func (k *iapKeys) read(ctx context.Context) error {
	keys, ttl, err := k.get(ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	k.lastTry = k.now()
	if err != nil {
		k.failures++
		return err
	}
	k.keys, k.expires, k.failures = keys, k.lastTry.Add(ttl), 0
	return nil
}

func (k *iapKeys) get(ctx context.Context) (map[string]*ecdsa.PublicKey, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.url, nil)
	if err != nil {
		return nil, 0, err
	}
	resp, err := k.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("iap: reading keys: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("iap: reading keys: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, iapMaxKeysBody+1))
	if err != nil {
		return nil, 0, fmt.Errorf("iap: reading keys: %w", err)
	}
	if len(body) > iapMaxKeysBody {
		return nil, 0, errors.New("iap: key set too large")
	}
	var set jose.JSONWebKeySet
	if err := json.NewDecoder(bytes.NewReader(body)).Decode(&set); err != nil {
		return nil, 0, fmt.Errorf("iap: key set: %w", err)
	}
	keys := map[string]*ecdsa.PublicKey{}
	for _, j := range set.Keys {
		pub, ok := j.Key.(*ecdsa.PublicKey)
		if !ok || j.KeyID == "" || pub.Curve != elliptic.P256() || (j.Algorithm != "" && j.Algorithm != string(jose.ES256)) {
			continue
		}
		keys[j.KeyID] = pub
	}
	if len(keys) == 0 {
		return nil, 0, errors.New("iap: key set holds no ES256 key")
	}
	return keys, maxAge(resp.Header.Get("Cache-Control")), nil
}

// maxAge is how long a key set may be kept, from its Cache-Control max-age,
// bounded, or iapKeysTTL when it names none.
func maxAge(cacheControl string) time.Duration {
	for _, part := range strings.Split(cacheControl, ",") {
		v, ok := strings.CutPrefix(strings.TrimSpace(strings.ToLower(part)), "max-age=")
		if !ok {
			continue
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return iapKeysTTL
		}
		return min(max(time.Duration(n)*time.Second, iapKeysMinTTL), iapKeysMaxTTL)
	}
	return iapKeysTTL
}
