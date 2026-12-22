package push

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/push/pushtest"
)

func b64(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The example of RFC 8291, section 5 and appendix A: the same keys, salt and
// text give the same bytes.
func TestEncryptGivesTheRFCsExample(t *testing.T) {
	local, err := ecdh.P256().NewPrivateKey(b64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	to := Subscription{Endpoint: "https://web.push.apple.com/x", Keys: SubscriptionKeys{
		P256dh: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:   "BTBZMqHH6r4Tts7J_aSIgg",
	}}
	got, err := encrypt(to, local, b64(t, "DGv6ra1nlYgDCS1FRnbzlw"), []byte("When I grow up, I want to be a watermelon"))
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if g := base64.RawURLEncoding.EncodeToString(got); g != want {
		t.Fatalf("got  %s\nwant %s", g, want)
	}
}

func subscription(b pushtest.Browser) Subscription {
	return Subscription{Endpoint: b.Endpoint, Keys: SubscriptionKeys{P256dh: b.P256dh, Auth: b.Auth}}
}

func newSubscription(endpoint string) Subscription {
	return subscription(pushtest.NewBrowser(endpoint))
}

// answers is a push service that answers every message the same way.
func answers(status int, body string, err error) *pushtest.Services {
	return &pushtest.Services{Answer: func(string) (int, string, error) { return status, body, err }}
}

func client(t *testing.T, s *pushtest.Services) *Client {
	t.Helper()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewClient(key, "https://humagen.example.test", s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestSendIsReadByTheDeviceAndSignedForItsService(t *testing.T) {
	s := &pushtest.Services{}
	c := client(t, s)
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }
	phone := pushtest.NewBrowser("https://web.push.apple.com/device-secret")
	if err := c.Send(t.Context(), subscription(phone), []byte(`{"title":"Humagen"}`), Options{TTL: time.Hour, Topic: "ntf-1", Urgent: true}); err != nil {
		t.Fatal(err)
	}
	first := s.Take()[0]
	if got, err := phone.Read(first.Body); err != nil || got != `{"title":"Humagen"}` {
		t.Fatalf("the device read %q, %v", got, err)
	}
	h := first.Header
	for name, want := range map[string]string{"Ttl": "3600", "Topic": "ntf-1", "Urgency": "high", "Content-Encoding": "aes128gcm"} {
		if h.Get(name) != want {
			t.Errorf("%s = %q, want %q", name, h.Get(name), want)
		}
	}
	// The token: for Apple's origin, by this server, for less than a day,
	// and signed with the key beside it.
	auth := strings.TrimPrefix(h.Get("Authorization"), "vapid t=")
	jwt, k, ok := strings.Cut(auth, ", k=")
	if !ok || k != c.PublicKey() {
		t.Fatalf("Authorization %q", h.Get("Authorization"))
	}
	part := strings.Split(jwt, ".")
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(b64(t, part[1]), &claims); err != nil {
		t.Fatal(err)
	}
	if claims.Aud != "https://web.push.apple.com" || claims.Sub != "https://humagen.example.test" || claims.Exp != now.Add(12*time.Hour).Unix() {
		t.Fatalf("claims %+v", claims)
	}
	sig, digest := b64(t, part[2]), sha256.Sum256([]byte(part[0]+"."+part[1]))
	if !ecdsa.Verify(&c.key.private.PublicKey, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("the token's signature does not verify")
	}
	// The next message in the hours after carries the same token; Apple asks
	// for a new one at most hourly. One is made again before it ends.
	var got http.Header
	for _, step := range []struct {
		after time.Duration
		same  bool
	}{{5 * time.Hour, true}, {2 * time.Hour, false}} {
		now = now.Add(step.after)
		if err := c.Send(t.Context(), subscription(phone), []byte("x"), Options{}); err != nil {
			t.Fatal(err)
		}
		got = s.Take()[0].Header
		if (got.Get("Authorization") == h.Get("Authorization")) != step.same {
			t.Fatalf("after %s the token was reused: %v, want %v", step.after, !step.same, step.same)
		}
	}
	if got.Get("TTL") != "86400" || got.Get("Topic") != "" || got.Get("Urgency") != "" {
		t.Fatalf("defaults: %v", got)
	}
}

func TestSendSaysWhatTheServiceAnsweredAndNeverTheDevice(t *testing.T) {
	to := newSubscription("https://web.push.apple.com/device-secret")
	for _, c := range []struct {
		name string
		s    *pushtest.Services
		gone bool
		want string
	}{
		{"gone", answers(410, "", nil), true, ""},
		{"not found", answers(404, "", nil), true, ""},
		{"refused", answers(403, `{"reason":"BadJwtToken"}`, nil), false, "answered 403 BadJwtToken"},
		{"refused with a page", answers(500, "<html>device-secret", nil), false, "answered 500"},
		{"redirect", answers(302, "", nil), false, "answered 302"},
		{"no network", answers(0, "", errors.New("dial refused")), false, "could not be reached"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := client(t, c.s).Send(context.Background(), to, []byte("x"), Options{})
			if err == nil || errors.Is(err, ErrGone) != c.gone || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v", err)
			}
			if strings.Contains(err.Error(), "device-secret") {
				t.Fatalf("the error names the device: %v", err)
			}
			if n := len(c.s.Take()); n != 1 {
				t.Fatalf("%d requests, want 1: a redirect is never followed", n)
			}
		})
	}
	if printed := fmt.Sprintf("%v %+v %#v", to, to, to); strings.Contains(printed, "device-secret") || strings.Contains(printed, to.Keys.Auth) {
		t.Fatalf("a subscription printed its address: %s", printed)
	}
}

func TestOnlyPushServicesAreReached(t *testing.T) {
	for endpoint, ok := range map[string]bool{
		"https://web.push.apple.com/abc":                         true,
		"https://fcm.googleapis.com/fcm/send/abc":                true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc": true,
		"https://wns2-par02p.notify.windows.com/w/?token=abc":    true,
		"https://web.push.apple.com:443/abc":                     true,
		"http://web.push.apple.com/abc":                          false,
		"https://web.push.apple.com:8443/abc":                    false,
		"https://web.push.apple.com.example.test/abc":            false,
		"https://evilpush.apple.com/abc":                         false,
		"https://googleapis.com/abc":                             false,
		"https://user@web.push.apple.com/abc":                    false,
		"https://127.0.0.1/abc":                                  false,
		"https://metadata.google.internal/computeMetadata":       false,
		"https://example.test/?x=.push.apple.com":                false,
		"": false,
		"https://web.push.apple.com/" + strings.Repeat("a", 2048): false,
	} {
		if err := CheckEndpoint(endpoint); (err == nil) != ok {
			t.Errorf("%.80q: %v, want ok %v", endpoint, err, ok)
		}
	}
	s := &pushtest.Services{}
	err := client(t, s).Send(t.Context(), newSubscription("https://10.0.0.1/x"), nil, Options{})
	if n := len(s.Take()); !errors.Is(err, ErrInvalid) || n != 0 {
		t.Fatalf("sent to a private address: %v, %d requests", err, n)
	}
}

func TestCheckRefusesKeysNoBrowserGives(t *testing.T) {
	good := newSubscription("https://web.push.apple.com/x")
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Subscription){
		"no key":     func(s *Subscription) { s.Keys.P256dh = "" },
		"not base64": func(s *Subscription) { s.Keys.P256dh = "!!" },
		"not on the curve": func(s *Subscription) {
			s.Keys.P256dh = base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...))
		},
		"no secret":    func(s *Subscription) { s.Keys.Auth = "" },
		"short secret": func(s *Subscription) { s.Keys.Auth = "AAAA" },
	} {
		s := good
		change(&s)
		if err := s.Check(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMessagesAreBounded(t *testing.T) {
	s := &pushtest.Services{}
	c, to := client(t, s), newSubscription("https://web.push.apple.com/x")
	if err := c.Send(t.Context(), to, make([]byte, MaxPayload), Options{}); err != nil {
		t.Fatal(err)
	}
	if n := len(s.Take()[0].Body); n != recordSize {
		t.Fatalf("the longest message is %d bytes on the wire, want %d", n, recordSize)
	}
	if err := c.Send(t.Context(), to, make([]byte, MaxPayload+1), Options{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("one byte more: %v", err)
	}
}

func TestAKeyIsReadBackAndADamagedOneRefused(t *testing.T) {
	k, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := k.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseKey(raw)
	if err != nil || again.Public() != k.Public() || len(b64(t, k.Public())) != 65 {
		t.Fatalf("read back %v, %v", again.Public() == k.Public(), err)
	}
	for _, bad := range [][]byte{nil, raw[:31], make([]byte, 32)} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("%d bytes were taken as a key", len(bad))
		}
	}
	for contact, ok := range map[string]bool{"https://humagen.example.test": true, "mailto:ops@example.test": true, "http://localhost:8080": false, "ops@example.test": false, "mailto:": false, "": false} {
		if err := CheckContact(contact); (err == nil) != ok {
			t.Errorf("contact %q: %v", contact, err)
		}
	}
}
