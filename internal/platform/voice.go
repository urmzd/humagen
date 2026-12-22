package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/attachment"
	filesblob "github.com/urmzd/humagen-sdk/orchestration/blob"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/speech"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

// MaxVoiceNotes bounds how many voice notes one message has transcribed.
// The rest stay attachments, as every voice note does.
const MaxVoiceNotes = 4

// VoiceNoteMark starts each transcript in a message's text, so a reader
// and an agent both know the words were spoken.
const VoiceNoteMark = "[Voice note"

// TranscribeVoiceNotes is the ingress hook for voice. Given a message that
// starts a turn, its text and the attachments its channel stored, it
// transcribes each audio attachment and returns the text with each
// transcript after it, marked as a voice note. The attachments are not
// changed, so the recording stays with the message.
//
// It knows nothing of the channel: Slack calls it with the files of a
// message, the console's transcription route uses the same transcriber,
// and a WhatsApp or iMessage connector that stores a voice note as an audio
// attachment calls it the same way. It transcribes with the workspace's
// voice provider, else the System spec's speech kind. With neither, or no
// audio, the text comes back unchanged. A note that cannot be transcribed
// is said to be so, and the message still posts. The result stays within
// threads.MaxText.
func (p *Platform) TranscribeVoiceNotes(ctx context.Context, tenant, text string, files []attachment.Attachment) string {
	out, _ := p.transcribeVoiceNotes(ctx, tenant, text, files)
	return out
}

// transcribeVoiceNotes is TranscribeVoiceNotes, and whether any note's words
// were heard: such a message was spoken, and its answer can be spoken back.
func (p *Platform) transcribeVoiceNotes(ctx context.Context, tenant, text string, files []attachment.Attachment) (string, bool) {
	h := p.heardBy(tenant)
	if h.t == nil || p.files == nil {
		return text, false
	}
	var notes []string
	heard := false
	for _, a := range files {
		if len(notes) == MaxVoiceNotes {
			break
		}
		if a.Unread != "" || a.Kind() != attachment.KindAudio && !speech.IsAudio(a.MediaType) {
			continue
		}
		note, ok := p.voiceNote(ctx, tenant, a, h)
		notes = append(notes, note)
		heard = heard || ok
	}
	if len(notes) == 0 {
		return text, false
	}
	out := strings.TrimSpace(text)
	for _, n := range notes {
		if out != "" {
			out += "\n\n"
		}
		out += n
	}
	return clipRunes(out, threads.MaxText), heard
}

// voiceNote is one attachment's transcript, marked, and true; or a note
// that it could not be heard, and false.
func (p *Platform) voiceNote(ctx context.Context, tenant string, a attachment.Attachment, h hearing) (string, bool) {
	r, _, err := p.files.Get(ctx, tenant, filesblob.Digest(a.Digest))
	if err != nil {
		p.log.Warn("voice note: read", "tenant", tenant, "file", a.Label(), "err", err)
		return VoiceNoteMark + ": " + a.Label() + " could not be read]", false
	}
	defer r.Close()
	heard, err := speech.Hear(ctx, h.t, r, a.MediaType)
	if err == nil {
		h.meter(p, speechUse{tenant: tenant}, heard.Duration)
	}
	text, lang := heard.Text, heard.Language
	switch {
	case errors.Is(err, speech.ErrTooLarge):
		return VoiceNoteMark + ": " + a.Label() + " is too long to transcribe]", false
	case errors.Is(err, speech.ErrEmpty):
		return VoiceNoteMark + ": " + a.Label() + " had no words in it]", false
	case err != nil:
		p.log.Warn("voice note: transcribe", "tenant", tenant, "file", a.Label(), "err", err)
		return VoiceNoteMark + ": " + a.Label() + " could not be transcribed]", false
	}
	if lang != "" {
		return fmt.Sprintf("%s, %s] %s", VoiceNoteMark, lang, text), true
	}
	return VoiceNoteMark + "] " + text, true
}

// MaxRecordingBytes bounds a recording the console sends to be
// transcribed: about ten minutes of Opus at the browser's usual rate.
const MaxRecordingBytes = 10 << 20

// ErrSpeechOff is a workspace with no voice provider, on a deployment whose
// System spec has no speech kind.
var ErrSpeechOff = errors.New("platform: voice is off: no voice provider is set up")

// ErrNotAudio is a recording whose bytes are not audio.
var ErrNotAudio = errors.New("platform: the recording is not audio")

// VoiceSettings is what the console needs to offer voice.
type VoiceSettings struct {
	BrowserDictation bool `json:"browser_dictation"`
	// Transcribe is whether a recording is turned into words here: by the
	// workspace's voice provider or the deployment's speech kind.
	Transcribe bool `json:"transcribe"`
	// Speak is whether voice mode is on: the workspace has a voice provider,
	// which also speaks.
	Speak bool `json:"speak"`
	// Provider is the voice provider's kind, groq or openai, when it has one.
	Provider string `json:"provider,omitempty"`
	MaxBytes int64  `json:"max_bytes"`
	// Live is whether live voice is on: this server has a realtime voice
	// provider. LiveMaxSeconds and LiveMaxMicros bound one live
	// conversation.
	Live           bool  `json:"live"`
	LiveMaxSeconds int   `json:"live_max_seconds,omitempty"`
	LiveMaxMicros  int64 `json:"live_max_cost_micros,omitempty"`
}

// Voice says what voice a workspace has.
func (p *Platform) Voice(tenant string) VoiceSettings {
	out := VoiceSettings{MaxBytes: MaxRecordingBytes, BrowserDictation: !p.cfg.BlockVoiceEgress}
	on := p.VoiceOn(tenant)
	if live := p.liveFor(tenant); live.On() {
		out.Live, out.LiveMaxSeconds, out.LiveMaxMicros = true, int(live.MaxDuration/time.Second), live.MaxMicros
	}
	if _, vp, ok := p.workspaceVoice(tenant); ok {
		out.Transcribe, out.Speak, out.Provider = true, true, vp.Kind
		return out
	}
	out.Transcribe = p.cfg.Speech != nil && on
	return out
}

// VoiceTranscript is a recording's words.
type VoiceTranscript struct {
	Text     string `json:"text"`
	Language string `json:"language,omitempty"`
}

// TranscribeRecording transcribes a recording a person in tenant made, with
// the same transcriber TranscribeVoiceNotes uses. What the bytes are is
// sniffed, not taken from the sender. The recording is not kept; what it
// cost is counted.
func (p *Platform) TranscribeRecording(ctx context.Context, tenant string, audio []byte) (VoiceTranscript, error) {
	h := p.heardBy(tenant)
	if h.t == nil {
		return VoiceTranscript{}, ErrSpeechOff
	}
	if len(audio) > MaxRecordingBytes {
		return VoiceTranscript{}, speech.ErrTooLarge
	}
	mt := attachment.Sniff(audio, "")
	if attachment.KindOf(mt) != attachment.KindAudio && !speech.IsAudio(mt) {
		return VoiceTranscript{}, ErrNotAudio
	}
	heard, err := speech.Hear(ctx, h.t, bytes.NewReader(audio), mt)
	if err != nil {
		return VoiceTranscript{}, err
	}
	h.meter(p, speechUse{tenant: tenant}, heard.Duration)
	return VoiceTranscript{Text: clipRunes(heard.Text, threads.MaxText), Language: heard.Language}, nil
}

// voiceOnKey is the record of whether an administrator turned a workspace's
// voice on or off, in the settings namespace.
const voiceOnKey = "voice-on"

type voiceOn struct {
	On bool `json:"on"`
	// Guarded says a data guard stood when it was turned on. Voice turned on
	// without one is off once one stands, until an administrator decides again.
	Guarded bool      `json:"guarded,omitempty"`
	SetBy   string    `json:"set_by"`
	SetAt   time.Time `json:"set_at"`
}

// VoiceOn says whether tenant's voice is on. Voice is turned on as a model
// provider is: by setting one up, or with its switch. Until an administrator
// decides, a deployment with a data guard leaves it off, since the guard
// cannot inspect a recording before it leaves, only the words it became. A
// decision that cannot be read is off.
func (p *Platform) VoiceOn(tenant string) bool {
	undecided := !p.cfg.BlockVoiceEgress
	if tenant == "" || p.settings.rec.st == nil {
		return undecided
	}
	var v voiceOn
	_, err := p.settings.rec.lookup(tenant, voiceOnKey, &v)
	switch {
	case errors.Is(err, state.ErrNotFound):
		return undecided
	case err != nil:
		p.log.Error("platform: whether voice is on could not be read", "tenant", tenant, "error", err)
		return false
	}
	return v.On && (v.Guarded || undecided)
}

// VoiceGuarded says a data guard stands in this deployment, which cannot
// inspect audio.
func (p *Platform) VoiceGuarded() bool { return p.cfg.BlockVoiceEgress }

// DeploymentVoice says the deployment has a speech or live voice service of
// its own, which a workspace with no voice provider uses.
func (p *Platform) DeploymentVoice() bool { return p.cfg.Speech != nil || p.cfg.Live.On() }

// SetVoiceOn turns who's workspace's voice on or off, keeping its provider
// and key. Only someone who may manage the workspace's clients may.
func (p *Platform) SetVoiceOn(who auth.Principal, on bool) error {
	if !who.Can(auth.ClientsWrite) {
		return auth.ErrForbidden
	}
	op, err := recordOp(who.Tenant, voiceOnKey, voiceOn{On: on, Guarded: p.cfg.BlockVoiceEgress, SetBy: who.Subject, SetAt: p.now()}, 0)
	if err != nil {
		return err
	}
	if err := p.settings.rec.write(op); err != nil {
		return err
	}
	p.log.Info("platform: voice turned on or off", "tenant", who.Tenant, "on", on, "guarded", p.cfg.BlockVoiceEgress, "by", who.Subject)
	return nil
}
