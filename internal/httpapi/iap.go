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
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/spec"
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

	// How long keys stay fresh when Google's response names no max-age, and
	// the longest they are kept whatever it names.
	iapKeysTTL    = time.Hour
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
	if err := spec.CheckIAPAudience(c.Audience); err != nil {
		return nil, fmt.Errorf("-auth=iap requires -iap-audience: %w", err)
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	keys := newIAPKeys(ctx, c)
	go keys.run()
	p.ready = keys.ready
	p.name = "IAP"
	p.hint = "open Humagen at its public URL, where Google Cloud Identity-Aware Proxy signs you in"
	p.reason = "iap"
	p.policy = c.Policy
	p.domain = c.Domain
	p.person = func(r *http.Request) (identity, error) {
		a, err := verifyIAP(r, keys, c)
		if err != nil {
			return identity{}, err
		}
		who, err := auth.IAPPrincipal(c.Tenant, a.Sub, a.Email, a.HD, c.Policy)
		return identity{Principal: who, address: auth.GoogleAddress(a.Email, a.HD, true)}, err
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
	// GCIP is set for an external identity (Identity Platform), never for a
	// Google account.
	GCIP json.RawMessage `json:"gcip"`
}

// iapGoogleAccount is the prefix of the sub IAP signs for a Google account.
// An external identity's sub is securetoken.google.com/<project>:<uid>, and a
// workforce identity's principal://...: neither is a person's Google account.
const iapGoogleAccount = "accounts.google.com:"

// humanAccount reports whether an assertion is for a person's Google account:
// its sub is a Google account's, it carries no external-identity claims, and
// its email is not a service account's. Under IAP only people sign in to the
// console; a process the server starts has its own listener.
func humanAccount(a iapAssertionClaims) bool {
	return strings.HasPrefix(a.Sub, iapGoogleAccount) && len(a.Sub) > len(iapGoogleAccount) &&
		len(a.GCIP) == 0 && !strings.HasSuffix(strings.ToLower(a.Email), ".gserviceaccount.com")
}

// verifyIAP verifies the request's one assertion and returns its claims.
// Every failure is auth.ErrUnauthenticated.
func verifyIAP(r *http.Request, keys *iapKeys, c IAPConfig) (iapAssertionClaims, error) {
	var none iapAssertionClaims
	values := r.Header.Values(iapAssertion)
	if len(values) != 1 || values[0] == "" {
		return none, auth.ErrUnauthenticated
	}
	jws, err := jose.ParseSignedCompact(values[0], []jose.SignatureAlgorithm{jose.ES256})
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
	if !humanAccount(a) {
		return none, auth.ErrUnauthenticated
	}
	if c.Domain != "" && a.HD != c.Domain {
		return none, auth.ErrUnauthenticated
	}
	return a, nil
}

// iapKeys is IAP's signing keys, read from Google and kept while fresh.
//
// There is at most one read at a time, and it runs under the server's
// context with a bounded wait, never a request's: a request that gives up
// stops waiting for it, and neither stops the read nor counts as a failure.
// Every read, scheduled or on demand, passes one gate (due): after a failure
// it waits out the backoff; while the keys are fresh it reads again only past
// their half-life, or for an unknown key id at most every iapUnknownKidEvery.
// Keys past their freshness are never used: until a read succeeds, nobody is
// let in.
type iapKeys struct {
	// ctx is the server's. A read runs under it.
	ctx    context.Context
	url    string
	client *http.Client
	now    func() time.Time

	mu       sync.Mutex
	keys     map[string]*ecdsa.PublicKey
	fetched  time.Time
	expires  time.Time
	lastTry  time.Time
	failures int
	// reading is closed when the read in flight ends; nil when none is.
	reading chan struct{}
	// wake tells run that a read ended, so it sleeps on the new deadline.
	wake chan struct{}
}

func newIAPKeys(ctx context.Context, c IAPConfig) *iapKeys {
	url := c.KeysURL
	if url == "" {
		url = IAPKeysURL
	}
	timeout := c.FetchTimeout
	if timeout <= 0 {
		timeout = iapFetchTimeout
	}
	return &iapKeys{ctx: ctx, url: url, client: &http.Client{Timeout: timeout}, now: c.Now, wake: make(chan struct{}, 1)}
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

// run reads the keys whenever the gate says they are due, until the server's
// context ends.
func (k *iapKeys) run() {
	for {
		k.mu.Lock()
		done := k.start(false)
		wait := k.untilDue()
		k.mu.Unlock()
		if done != nil {
			select {
			case <-done:
				continue
			case <-k.ctx.Done():
				return
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-k.ctx.Done():
			t.Stop()
			return
		case <-k.wake:
			t.Stop()
		case <-t.C:
		}
	}
}

// due reports whether a read may start now. unknownKid is a request's for a
// key id the fresh keys do not hold. The caller holds mu.
func (k *iapKeys) due(unknownKid bool) bool {
	now := k.now()
	switch {
	case k.lastTry.IsZero():
		return true
	case k.failures > 0:
		return !now.Before(k.lastTry.Add(backoff(k.failures)))
	case !now.Before(k.expires), !now.Before(k.halfLife()):
		return true
	case unknownKid:
		return !now.Before(k.lastTry.Add(iapUnknownKidEvery))
	}
	return false
}

// untilDue is how long until a scheduled read is due. The caller holds mu.
func (k *iapKeys) untilDue() time.Duration {
	at := k.halfLife()
	if k.failures > 0 {
		at = k.lastTry.Add(backoff(k.failures))
	}
	return max(at.Sub(k.now()), 10*time.Millisecond)
}

// halfLife is when fresh keys are read again ahead of their expiry.
func (k *iapKeys) halfLife() time.Time { return k.fetched.Add(k.expires.Sub(k.fetched) / 2) }

// start begins a read if none is in flight and the gate allows one, and
// returns the channel closed when the read in flight ends, or nil when there
// is none. The caller holds mu.
func (k *iapKeys) start(unknownKid bool) chan struct{} {
	if k.reading != nil {
		return k.reading
	}
	if !k.due(unknownKid) {
		return nil
	}
	k.reading = make(chan struct{})
	go k.read()
	return k.reading
}

// read fetches the key set under the server's context and records the result.
// The keys expire at the request's time plus their freshness (RFC 9111: the
// request time bounds the response's age from below), so a slow response
// does not extend them, and keys already expired when they arrive are refused.
func (k *iapKeys) read() {
	asked := k.now()
	keys, fresh, err := k.get(k.ctx)
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	k.lastTry = now
	expires := asked.Add(fresh)
	if err == nil && !now.Before(expires) {
		err = errors.New("iap: key set expired before it arrived")
	}
	switch {
	case err == nil:
		// The next read is due halfway through the freshness left when the
		// keys are installed, not from the request: a slow read that ends
		// past the request's midpoint does not make the next one due at once.
		k.keys, k.fetched, k.expires, k.failures = keys, now, expires, 0
	case k.ctx.Err() != nil:
		// The server is stopping: not Google's failure.
	default:
		k.failures++
	}
	close(k.reading)
	k.reading = nil
	select {
	case k.wake <- struct{}{}:
	default:
	}
}

// ready reports whether a fresh key set is held, so sign-in can let anyone in.
func (k *iapKeys) ready(context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.keys) == 0 || !k.now().Before(k.expires) {
		return errors.New("iap: no fresh key set")
	}
	return nil
}

// fresh is the key with id kid while the keys are fresh. The caller holds mu.
func (k *iapKeys) fresh(kid string) (*ecdsa.PublicKey, bool) {
	if !k.now().Before(k.expires) {
		return nil, false
	}
	key, ok := k.keys[kid]
	return key, ok
}

// key returns the fresh key with id kid. When the keys are stale or do not
// hold it, it waits for a read the gate allows, or for ctx to end.
func (k *iapKeys) key(ctx context.Context, kid string) (*ecdsa.PublicKey, error) {
	k.mu.Lock()
	if key, ok := k.fresh(kid); ok {
		k.mu.Unlock()
		return key, nil
	}
	done := k.start(true)
	k.mu.Unlock()
	if done == nil {
		return nil, errors.New("iap: no fresh key with that id")
	}
	select {
	case <-done:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if key, ok := k.fresh(kid); ok {
		return key, nil
	}
	return nil, errors.New("iap: no fresh key with that id")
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
	fresh, err := freshness(resp.Header)
	if err != nil {
		return nil, 0, err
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
	return keys, fresh, nil
}

// freshness is how long a key set stays fresh from now (RFC 9111 section
// 4.2): its Cache-Control max-age, or iapKeysTTL when it names none, less its
// Age, and at most iapKeysMaxTTL. A set already stale, or an Age that is not
// a number, is an error: nobody is let in with keys whose freshness is
// unknown.
func freshness(h http.Header) (time.Duration, error) {
	life := iapKeysTTL
	for _, part := range strings.Split(h.Get("Cache-Control"), ",") {
		v, ok := strings.CutPrefix(strings.TrimSpace(strings.ToLower(part)), "max-age=")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(strings.Trim(v, `"`), 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("iap: key set max-age %q", v)
		}
		life = time.Duration(min(n, int64(iapKeysMaxTTL/time.Second))) * time.Second
		break
	}
	if raw := h.Get("Age"); raw != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n < 0 {
			return 0, fmt.Errorf("iap: key set Age %q", raw)
		}
		life -= time.Duration(min(n, int64(iapKeysMaxTTL/time.Second))) * time.Second
	}
	life = min(life, iapKeysMaxTTL)
	if life <= 0 {
		return 0, errors.New("iap: key set is already stale")
	}
	return life, nil
}
