// Package pushtest is the two far ends of a push notification for tests: a
// browser that reads what reached it, and the push services in between.
package pushtest

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
)

// Browser is one browser that subscribed: its address, its public key and
// its secret, the last two in base64url.
type Browser struct {
	Endpoint, P256dh, Auth string

	private *ecdh.PrivateKey
	secret  []byte
}

// NewBrowser returns a browser reached at endpoint.
func NewBrowser(endpoint string) Browser {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	secret := make([]byte, 16)
	_, _ = rand.Read(secret)
	enc := base64.RawURLEncoding
	return Browser{Endpoint: endpoint, P256dh: enc.EncodeToString(k.PublicKey().Bytes()), Auth: enc.EncodeToString(secret), private: k, secret: secret}
}

// Read decrypts a message sent to the browser (RFC 8291), as the browser does
// before its service worker sees it.
func (b Browser) Read(body []byte) (string, error) {
	if len(body) < 86 || body[20] != 65 {
		return "", errors.New("pushtest: not an aes128gcm message")
	}
	salt, key := body[:16], body[21:86]
	theirs, err := ecdh.P256().NewPublicKey(key)
	if err != nil {
		return "", err
	}
	shared, err := b.private.ECDH(theirs)
	if err != nil {
		return "", err
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		out, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			panic(err)
		}
		return out
	}
	ikm := derive(shared, b.secret, "WebPush: info\x00"+string(b.private.PublicKey().Bytes())+string(key), 32)
	block, err := aes.NewCipher(derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	text, err := gcm.Open(nil, derive(ikm, salt, "Content-Encoding: nonce\x00", 12), body[86:], nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(text), "\x02"), nil
}

// Sent is one message a push service was given.
type Sent struct {
	Endpoint string
	Header   http.Header
	Body     []byte
}

// Services stands in for every push service, as an http.RoundTripper. It
// takes each message with 201, unless Answer says otherwise.
type Services struct {
	// Answer, when set, is the status and body for a message to an endpoint,
	// or the error of a service that cannot be reached.
	Answer func(endpoint string) (int, string, error)

	mu   sync.Mutex
	sent []Sent
}

// RoundTrip implements http.RoundTripper.
func (s *Services) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.sent = append(s.sent, Sent{Endpoint: r.URL.String(), Header: r.Header.Clone(), Body: body})
	answer := s.Answer
	s.mu.Unlock()
	status, said := http.StatusCreated, ""
	if answer != nil {
		if status, said, err = answer(r.URL.String()); err != nil {
			return nil, err
		}
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Location": {"https://elsewhere.example.test/"}}, Body: io.NopCloser(strings.NewReader(said)), Request: r}, nil
}

// Take returns what was sent since the last call, taken or refused.
func (s *Services) Take() []Sent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.sent
	s.sent = nil
	return out
}
