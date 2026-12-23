// Package push sends Web Push messages: a notification a person's browser or
// installed app shows while Humagen is closed. It holds the protocol (RFC
// 8030, with a message encrypted for one browser by RFC 8291 and signed for
// its push service by RFC 8292) and the devices each person turned
// notifications on for. Who is told what, and when, is the platform's.
//
// A device's address is chosen by the browser that sends it, so it is a URL
// from outside that this server then posts to. Only the push services a
// browser uses are ever reached (CheckEndpoint), over HTTPS and with no
// redirect followed.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Bounds.
const (
	// recordSize is the one record a message is: every push service takes
	// 4096 bytes (RFC 8030, 7.2), Apple's no more.
	recordSize = 4096
	// headerSize is what the record's own header takes: the salt, the
	// record size, the key's length and the key (RFC 8188, 2.1).
	headerSize = 16 + 4 + 1 + 65
	// MaxPayload is the longest message: what is left of the record after
	// its header, the cipher's tag and the byte that ends the text.
	MaxPayload = recordSize - headerSize - 16 - 1
	// maxEndpoint is the longest device address kept.
	maxEndpoint = 2048
	// tokenFor is how long a signed token stands, under the day a push
	// service allows, and tokenRenew when the next is made: Apple asks for
	// a new one no more than once an hour.
	tokenFor   = 12 * time.Hour
	tokenRenew = 6 * time.Hour
	// sendTimeout bounds one post to a push service.
	sendTimeout = 10 * time.Second
)

// Errors.
var (
	// ErrInvalid reports a device address or key no browser gives.
	ErrInvalid = errors.New("push: invalid")
	// ErrGone reports a device that takes no more messages: the person
	// turned notifications off, or removed the app.
	ErrGone = errors.New("push: the device is gone")
)

// services are the hosts of the push services browsers use, each with its
// subdomains: Safari's and every browser's on iPhone, Chrome's, Firefox's,
// and Edge's.
var services = []string{
	"push.apple.com",
	"fcm.googleapis.com",
	"push.services.mozilla.com",
	"notify.windows.com",
}

// Subscription is one browser's address for push messages and the keys a
// message to it is encrypted with, as PushSubscription.toJSON gives them.
type Subscription struct {
	Endpoint string           `json:"endpoint"`
	Keys     SubscriptionKeys `json:"keys"`
}

// SubscriptionKeys are a browser's public key and its shared secret, each in
// base64url.
type SubscriptionKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// String and GoString keep the address out of a log: whoever holds it and the
// server's key can reach the device.
func (Subscription) String() string   { return "push.Subscription(redacted)" }
func (Subscription) GoString() string { return "push.Subscription(redacted)" }

// CheckEndpoint reports whether a device's address is one of a known push
// service's.
func CheckEndpoint(endpoint string) error {
	if endpoint == "" || len(endpoint) > maxEndpoint {
		return fmt.Errorf("%w: a device's address is 1 to %d bytes", ErrInvalid, maxEndpoint)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return fmt.Errorf("%w: a device's address is an https URL", ErrInvalid)
	}
	host := strings.ToLower(u.Hostname())
	for _, service := range services {
		if host == service || strings.HasSuffix(host, "."+service) {
			return nil
		}
	}
	return fmt.Errorf("%w: the device's address is not at a push service this server knows", ErrInvalid)
}

// Check reports whether a subscription can be sent to: a known push
// service's address, a key on the curve and a secret of its length.
func (s Subscription) Check() error {
	if err := CheckEndpoint(s.Endpoint); err != nil {
		return err
	}
	_, _, err := s.keys()
	return err
}

func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	raw, err := decode(s.Keys.P256dh)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: the device's key is not base64", ErrInvalid)
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: the device's key is not a P-256 key", ErrInvalid)
	}
	secret, err := decode(s.Keys.Auth)
	if err != nil || len(secret) != 16 {
		return nil, nil, fmt.Errorf("%w: the device's secret is 16 bytes in base64", ErrInvalid)
	}
	return key, secret, nil
}

// decode reads base64url, padded or not: browsers leave the padding out.
func decode(s string) ([]byte, error) {
	if len(s) > 256 {
		return nil, ErrInvalid
	}
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// Key is the server's key pair, which a browser ties a subscription to: a
// message signed with another key is refused.
type Key struct{ private *ecdsa.PrivateKey }

// NewKey makes a key pair.
func NewKey() (Key, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return Key{}, err
	}
	return ParseKey(k.Bytes())
}

// ParseKey reads a key pair from its private half, as Bytes gives it.
func ParseKey(raw []byte) (Key, error) {
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return Key{}, errors.New("push: the server's key is damaged")
	}
	return Key{private: k}, nil
}

// Bytes is the private half, to be kept.
func (k Key) Bytes() ([]byte, error) { return k.private.Bytes() }

// Public is what the console hands the browser when it subscribes.
func (k Key) Public() string {
	raw, err := k.private.PublicKey.Bytes()
	if err != nil {
		return "" // only for a key that is not on the curve, which ParseKey refuses
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// CheckContact reports whether contact is one a push service accepts as who
// runs this server: an https URL or a mailto: address.
func CheckContact(contact string) error {
	u, err := url.Parse(contact)
	switch {
	case err != nil:
	case u.Scheme == "https" && u.Host != "" && u.User == nil:
		return nil
	case u.Scheme == "mailto":
		if _, err := mail.ParseAddress(u.Opaque); err == nil {
			return nil
		}
	}
	return errors.New("push: the contact is an https URL or a mailto: address")
}

// Options are how a push service treats one message.
type Options struct {
	// TTL is how long the service keeps the message for a device that is
	// off. Zero is a day.
	TTL time.Duration
	// Topic, at most 32 characters of base64url, makes a message replace
	// one the device has not received yet.
	Topic string
	// Urgent asks for the message at once, whatever the device's battery.
	Urgent bool
}

// Client sends messages under one server key. It is safe for use by many
// goroutines.
type Client struct {
	key     Key
	contact string
	http    *http.Client
	now     func() time.Time

	mu     sync.Mutex
	tokens map[string]token
}

type token struct {
	value string
	made  time.Time
}

// NewClient returns a client that signs with key and names contact as who
// runs the server. transport is what it sends through; nil is Go's default.
func NewClient(key Key, contact string, transport http.RoundTripper) (*Client, error) {
	if key.private == nil {
		return nil, errors.New("push: a client needs a key")
	}
	if err := CheckContact(contact); err != nil {
		return nil, err
	}
	return &Client{
		key: key, contact: contact, now: time.Now, tokens: map[string]token{},
		http: &http.Client{
			Transport:     transport,
			Timeout:       sendTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// PublicKey is what a browser subscribes with.
func (c *Client) PublicKey() string { return c.key.Public() }

// Send encrypts payload for one device and gives it to the device's push
// service. ErrGone means the device takes no more messages and is to be
// forgotten; any other error may pass.
func (c *Client) Send(ctx context.Context, to Subscription, payload []byte, o Options) error {
	if err := to.Check(); err != nil {
		return err
	}
	local, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	_, _ = rand.Read(salt) // never fails (crypto/rand)
	body, err := encrypt(to, local, salt, payload)
	if err != nil {
		return err
	}
	signed, err := c.token(to.Endpoint)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, to.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("%w: the device's address is not a URL", ErrInvalid)
	}
	ttl := o.TTL
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	req.Header.Set("Authorization", "vapid t="+signed+", k="+c.key.Public())
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(ttl/time.Second)))
	if o.Topic != "" {
		req.Header.Set("Topic", o.Topic)
	}
	if o.Urgent {
		req.Header.Set("Urgency", "high")
	}
	res, err := c.http.Do(req)
	if err != nil {
		// A url.Error quotes the whole address, which is the device's alone.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return fmt.Errorf("push: %s could not be reached: %w", req.URL.Hostname(), err)
	}
	defer func() { _ = res.Body.Close() }()
	said, _ := io.ReadAll(io.LimitReader(res.Body, 512))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	default:
		return fmt.Errorf("push: %s answered %d%s", req.URL.Hostname(), res.StatusCode, reason(said))
	}
}

// reason is the push service's own word for a refusal, such as Apple's
// {"reason": "BadJwtToken"}, and nothing else it said.
func reason(body []byte) string {
	var said struct {
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &said) != nil || said.Reason == "" || len(said.Reason) > 64 {
		return ""
	}
	for _, r := range said.Reason {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') {
			return ""
		}
	}
	return " " + said.Reason
}

// token is the signed statement of who sends, for the push service at an
// endpoint: made once and used again until tokenRenew.
func (c *Client) token(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", ErrInvalid
	}
	audience := u.Scheme + "://" + u.Host
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if held, ok := c.tokens[audience]; ok && now.Sub(held.made) < tokenRenew && !now.Before(held.made) {
		return held.value, nil
	}
	// Edge's hosts are many; what is past its time is dropped as one is made.
	for at, held := range c.tokens {
		if now.Sub(held.made) >= tokenRenew {
			delete(c.tokens, at)
		}
	}
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": now.Add(tokenFor).Unix(), "sub": c.contact})
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	text := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + enc.EncodeToString(claims)
	digest := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, c.key.private, digest[:])
	if err != nil {
		return "", err
	}
	// JWS writes the two numbers one after the other (RFC 7518, 3.4).
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	value := text + "." + enc.EncodeToString(signature)
	c.tokens[audience] = token{value: value, made: now}
	return value, nil
}

// encrypt writes payload for one browser as RFC 8291 says: a key agreed
// between the browser's key and local, one made for this message alone.
func encrypt(to Subscription, local *ecdh.PrivateKey, salt, payload []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, fmt.Errorf("%w: a message is at most %d bytes", ErrInvalid, MaxPayload)
	}
	theirs, secret, err := to.keys()
	if err != nil {
		return nil, err
	}
	shared, err := local.ECDH(theirs)
	if err != nil {
		return nil, fmt.Errorf("%w: the device's key agrees on nothing", ErrInvalid)
	}
	ours := local.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, secret, "WebPush: info\x00"+string(theirs.Bytes())+string(ours), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, headerSize+len(payload)+1+gcm.Overhead())
	out = append(out, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(ours)))
	out = append(out, ours...)
	// 2 ends the last record's text (RFC 8188, 2).
	return gcm.Seal(out, nonce, append(bytes.Clone(payload), 2), nil), nil
}
