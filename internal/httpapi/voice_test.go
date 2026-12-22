package httpapi

import (
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/realtime"
	"github.com/urmzd/humagen/pkg/state"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/speech"
)

// A browser's recording, as its leading bytes show: a WebM with an Opus track.
const webmVoice = "\x1a\x45\xdf\xa3....webm....A_OPUS...."

func TestTheConsoleTranscribesARecording(t *testing.T) {
	fake := &speech.Fake{Text: "Ship it on Friday.", Language: "english"}
	f := newFixtureWith(t, platform.Config{Speech: fake})
	tok := f.machine(t, "acme", "humagen:speech:write")

	out := want(t, f, tok, "GET", "/api/voice", "", http.StatusOK)
	if out["transcribe"] != true || out["max_bytes"] != float64(platform.MaxRecordingBytes) {
		t.Fatalf("voice settings = %v", out)
	}
	res, got := f.do(t, nil, "POST", "/api/voice/transcriptions", tok, webmVoice, "Content-Type", "application/octet-stream")
	if res.StatusCode != http.StatusOK || got["text"] != "Ship it on Friday." || got["language"] != "english" {
		t.Fatalf("transcription = %d %v", res.StatusCode, got)
	}
	// The type is sniffed from the bytes, never taken from the sender.
	if _, mimes := fake.Heard(); len(mimes) != 1 || mimes[0] != "audio/webm" {
		t.Fatalf("heard as %v", mimes)
	}
	if res, _ := f.do(t, nil, "POST", "/api/voice/transcriptions", tok, "<html>not audio</html>", "Content-Type", "audio/webm"); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("not audio = %d", res.StatusCode)
	}
	big := "OggS" + strings.Repeat("x", platform.MaxRecordingBytes)
	if res, _ := f.do(t, nil, "POST", "/api/voice/transcriptions", tok, big); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("over the cap = %d", res.StatusCode)
	}
	if _, mimes := fake.Heard(); len(mimes) != 1 {
		t.Fatalf("%d recordings reached the transcriber, want 1", len(mimes))
	}
}

// The routes take speech:write, which runs:write does not grant.
func TestTranscribingTakesSpeechWrite(t *testing.T) {
	f := newFixtureWith(t, platform.Config{Speech: &speech.Fake{Text: "hi"}})
	tok := f.machine(t, "acme", "humagen:runs:write", "humagen:runs:read")
	for _, r := range [][2]string{{"GET", "/api/voice"}, {"POST", "/api/voice/transcriptions"}} {
		if res, _ := f.do(t, nil, r[0], r[1], tok, webmVoice); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s without speech:write = %d", r[0], r[1], res.StatusCode)
		}
	}
	viewer := f.signIn(t, "humagen-viewers")
	if res, _ := f.do(t, viewer, "POST", "/api/voice/transcriptions", "", webmVoice); res.StatusCode != http.StatusForbidden {
		t.Errorf("a viewer transcribed: %d", res.StatusCode)
	}
	operator := f.signIn(t, "humagen-operators")
	if res, out := f.do(t, operator, "GET", "/api/voice", "", ""); res.StatusCode != http.StatusOK || out["transcribe"] != true {
		t.Errorf("an operator reading voice settings = %d %v", res.StatusCode, out)
	}
}

// With speech left out of the spec, the console is told voice notes are off.
func TestWithoutSpeechTheConsoleHasNoVoiceNotes(t *testing.T) {
	f := newFixture(t)
	tok := f.machine(t, "acme", "humagen:speech:write")
	if out := want(t, f, tok, "GET", "/api/voice", "", http.StatusOK); out["transcribe"] != false {
		t.Fatalf("voice settings = %v", out)
	}
	if res, _ := f.do(t, nil, "POST", "/api/voice/transcriptions", tok, webmVoice); res.StatusCode != http.StatusNotFound {
		t.Fatalf("transcribing with speech off = %d", res.StatusCode)
	}
}

// A provider saved before the guard stood does not start sending audio.
func TestGuardBlocksExistingAndInjectedVoiceProviders(t *testing.T) {
	store := state.NewMemory()
	cfg := platform.Config{Backends: platform.Backends{State: store}}
	original := newFixtureWith(t, cfg)
	oldAdmin := original.person(t, "acme", "owner", "Owner", "humagen-admins")
	want(t, original, oldAdmin, "PUT", "/api/voice/provider", `{"kind":"openai","key":"synthetic-test-value"}`, http.StatusOK)
	fake := &speech.Fake{Text: "synthetic"}
	live := &realtime.Fake{}
	builds := &voiceBuilds{fake: fake}
	cfg.BlockVoiceEgress, cfg.Speech, cfg.VoiceBuild = true, fake, builds.build
	cfg.Live = platform.Live{Provider: live}
	f := newFixtureWith(t, cfg)
	admin := f.person(t, "acme", "owner", "Owner", "humagen-admins")
	res, settings := f.do(t, nil, "GET", "/api/voice", admin, "")
	if res.StatusCode != http.StatusOK || res.Header.Get("Permissions-Policy") != "microphone=(self), on-device-speech-recognition=()" {
		t.Fatalf("settings response = %d, %v", res.StatusCode, res.Header)
	}
	for _, capability := range []string{"transcribe", "speak", "live", "browser_dictation"} {
		if settings[capability] != false {
			t.Fatalf("voice settings = %v", settings)
		}
	}
	view := want(t, f, admin, "GET", "/api/voice/provider", "", http.StatusOK)
	if view["provider"] == nil || view["on"] != false {
		t.Fatalf("saved provider = %v", view)
	}
	want(t, f, admin, "POST", "/api/voice/transcriptions", webmVoice, http.StatusForbidden)
	want(t, f, admin, "POST", "/api/voice/provider/check", "", http.StatusNotFound)
	id := liveSession(t, f, admin)
	want(t, f, admin, "POST", "/api/sessions/"+id+"/voice/transcriptions", webmVoice, http.StatusForbidden)
	if _, status := dialLive(t, f, admin, id); status != http.StatusConflict {
		t.Fatalf("live status %d", status)
	}
	if received, _ := fake.Heard(); len(received) != 0 || len(builds.kinds) != 0 || len(live.Conns()) != 0 {
		t.Fatal("blocked voice reached a provider")
	}
	if res, _ := f.do(t, nil, "DELETE", "/api/voice/provider", admin, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("remove = %d", res.StatusCode)
	}
	if _, ok := f.p.VoiceProvider("acme"); ok {
		t.Fatal("saved provider still present")
	}
}

// Behind a data guard voice is off until an administrator, and nobody else,
// turns it on, for one workspace. Its switch turns it off and on again.
func TestAnAdministratorTurnsVoiceOnBehindAGuard(t *testing.T) {
	fake := &speech.Fake{Text: "hello there"}
	f := newFixtureWith(t, platform.Config{BlockVoiceEgress: true, Speech: fake})
	admin := f.person(t, "acme", "owner", "Owner", "humagen-admins")
	tok := f.machine(t, "acme", "humagen:speech:write")
	other := f.machine(t, "globex", "humagen:speech:write")
	const provider, record = "/api/v1/voice/provider", "/api/v1/voice/transcriptions"
	want(t, f, tok, "PATCH", provider, `{"enabled":true}`, http.StatusForbidden)
	want(t, f, admin, "PATCH", provider, `{}`, http.StatusBadRequest)
	want(t, f, tok, "POST", record, webmVoice, http.StatusForbidden)

	view := want(t, f, admin, "PATCH", provider, `{"enabled":true}`, http.StatusOK)
	if view["guarded"] != true || view["on"] != true || view["deployment"] != true {
		t.Fatalf("view = %v", view)
	}
	want(t, f, tok, "POST", record, webmVoice, http.StatusOK)
	want(t, f, other, "POST", record, webmVoice, http.StatusForbidden)
	// The browser's own recognizer sends audio where nothing here can say.
	if out := want(t, f, tok, "GET", "/api/v1/voice", "", http.StatusOK); out["transcribe"] != true || out["browser_dictation"] != false {
		t.Fatalf("voice = %v", out)
	}
	want(t, f, admin, "PATCH", provider, `{"enabled":false}`, http.StatusOK)
	want(t, f, tok, "POST", record, webmVoice, http.StatusForbidden)

	// Setting a provider up turns voice on, and changing it leaves the switch.
	want(t, f, admin, "PUT", provider, `{"kind":"openai","key":"synthetic"}`, http.StatusOK)
	if view := want(t, f, admin, "GET", provider, "", http.StatusOK); view["on"] != true {
		t.Fatalf("view = %v", view)
	}
	want(t, f, admin, "PATCH", provider, `{"enabled":false}`, http.StatusOK)
	want(t, f, admin, "PUT", provider, `{"kind":"openai","voice":"nova"}`, http.StatusOK)
	if view := want(t, f, admin, "GET", provider, "", http.StatusOK); view["on"] != false {
		t.Fatalf("view = %v", view)
	}
	// Removing it takes the choice with it.
	if res, _ := f.do(t, nil, "DELETE", provider, admin, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("remove = %d", res.StatusCode)
	}
	want(t, f, tok, "POST", record, webmVoice, http.StatusForbidden)
}

func TestGuardRefusesVoiceBeforeReadingRecording(t *testing.T) {
	f := newFixtureWith(t, platform.Config{BlockVoiceEgress: true})
	s := Server{P: f.p}
	for _, handler := range []func(http.ResponseWriter, *http.Request, auth.Principal){s.hearInSession, s.transcribeVoice} {
		body := strings.NewReader(webmVoice)
		r := httptest.NewRequest("POST", "/", body)
		w := httptest.NewRecorder()
		handler(w, r, auth.Principal{})
		if w.Code != http.StatusForbidden || body.Len() != len(webmVoice) {
			t.Fatalf("status %d, %d bytes remain", w.Code, body.Len())
		}
	}
}
