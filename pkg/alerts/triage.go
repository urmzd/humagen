package alerts

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen/pkg/state"
)

// Triage is a suggestion about an alert: its probable cause, how severe it
// looks, what to check next, and the alerts that look related. It is never a
// decision. Writing it changes nothing else on the alert: not its state, its
// priority, its severity or who it is for. Only a person resolves, snoozes or
// reopens an alert.
//
// Every alert that opens is labelled by the rules first (Suggest), a pure
// function of the alert and the alerts before it. A workspace that chose a
// triage agent then asks it too, and its suggestion replaces the rules' when
// it answers in the expected shape. Until then the rules' suggestion shows,
// marked Pending.
type Triage struct {
	// Source is who suggested it: the rules, or the workspace's triage agent.
	Source TriageSource `json:"source"`
	// Agent is the triage agent asked, when one was.
	Agent string `json:"agent,omitempty"`
	// Pending says the triage agent was asked and has not answered yet.
	Pending bool `json:"pending,omitempty"`
	// Run is the triage agent's run, when one was started.
	Run string `json:"run,omitempty"`
	// Cause is the probable cause, in a sentence or two.
	Cause string `json:"cause"`
	// Severity is how severe the alert looks. It does not change the
	// alert's own severity or priority.
	Severity TriageSeverity `json:"severity"`
	// NextStep is one suggested thing to check or do.
	NextStep string `json:"next_step"`
	// Related are recent alerts that look like the same problem, newest
	// first. A reader is shown only those they may read.
	Related []TriageRef `json:"related,omitempty"`
	// Note says why the agent's suggestion is not the one shown, when it is
	// not.
	Note string    `json:"note,omitempty"`
	At   time.Time `json:"at"`
	// Verdict is what a person said of it: they used its priority, or it is
	// not right. Empty until someone says.
	Verdict  TriageVerdict `json:"verdict,omitempty"`
	JudgedBy string        `json:"judged_by,omitempty"`
	JudgedAt time.Time     `json:"judged_at,omitzero"`
}

// TriageVerdict is what a person said of a triage.
type TriageVerdict string

const (
	// TriageApplied is a triage whose priority a person used for the alert.
	TriageApplied TriageVerdict = "applied"
	// TriageWrong is a triage a person said is not right.
	TriageWrong TriageVerdict = "wrong"
)

// PriorityOf is the alert priority a triage's severity suggests: critical is
// urgent, warning normal and info low.
func PriorityOf(s TriageSeverity) Priority {
	switch s {
	case SuggestCritical:
		return Urgent
	case SuggestWarning:
		return Normal
	}
	return Low
}

// TriageSource is who suggested a triage.
type TriageSource string

const (
	TriageRules TriageSource = "rules"
	TriageAgent TriageSource = "agent"
)

// TriageSeverity is how severe a triage says an alert looks.
type TriageSeverity string

const (
	SuggestInfo     TriageSeverity = "info"
	SuggestWarning  TriageSeverity = "warning"
	SuggestCritical TriageSeverity = "critical"
)

// TriageRef names a related alert.
type TriageRef struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// Bounds on a triage.
const (
	// MaxTriageText bounds the cause, the next step and the note, in bytes.
	MaxTriageText = 400
	// MaxRelated is how many related alerts a triage names.
	MaxRelated = 5
	// RelatedWindow is how far back related alerts are looked for.
	RelatedWindow = 7 * 24 * time.Hour
	// repeats is how many related alerts make a warning look critical.
	repeats = 3
)

func (t Triage) validate() error {
	switch {
	case t.Source != TriageRules && t.Source != TriageAgent:
		return fmt.Errorf("%w: a triage comes from the rules or an agent", ErrInvalid)
	case t.Source == TriageAgent && t.Agent == "":
		return fmt.Errorf("%w: an agent's triage names the agent", ErrInvalid)
	case t.Severity != SuggestInfo && t.Severity != SuggestWarning && t.Severity != SuggestCritical:
		return fmt.Errorf("%w: a triage severity is info, warning or critical", ErrInvalid)
	case strings.TrimSpace(t.Cause) == "" || strings.TrimSpace(t.NextStep) == "":
		return fmt.Errorf("%w: a triage names a cause and a next step", ErrInvalid)
	case len(t.Cause) > MaxTriageText || len(t.NextStep) > MaxTriageText || len(t.Note) > MaxTriageText:
		return fmt.Errorf("%w: a triage's words are at most %d characters each", ErrInvalid, MaxTriageText)
	case len(t.Related) > MaxRelated:
		return fmt.Errorf("%w: a triage names at most %d related alerts", ErrInvalid, MaxRelated)
	case t.At.IsZero():
		return fmt.Errorf("%w: a triage has a time", ErrInvalid)
	}
	return nil
}

// JudgeTriage records what a person said of an alert's triage, in one write:
// TriageApplied also sets the alert's priority to the one the triage
// suggests (PriorityOf), and TriageWrong leaves the alert as it is. A triage
// still waiting on its agent, or an alert with none, cannot be judged.
func (e *Engine) JudgeTriage(tenant, id, by string, verdict TriageVerdict, at time.Time) (Alert, error) {
	if by == "" || at.IsZero() || verdict != TriageApplied && verdict != TriageWrong {
		return Alert{}, fmt.Errorf("%w: a verdict is applied or wrong, by someone, at a time", ErrInvalid)
	}
	var out Alert
	_, err := e.kept.Update(tenant, alertKey(id), func(s stored, exists bool) (stored, error) {
		if !exists || s.Alert == nil || s.Alert.ID != id {
			return s, fmt.Errorf("%w: alert %q", ErrNotFound, id)
		}
		a := *s.Alert
		if a.Triage == nil || a.Triage.Pending {
			return s, fmt.Errorf("%w: the alert has no triage to judge yet", ErrInvalid)
		}
		t := *a.Triage
		t.Related = slices.Clone(t.Related)
		t.Verdict, t.JudgedBy, t.JudgedAt = verdict, by, at
		a.Triage = &t
		if verdict == TriageApplied {
			a.Priority = PriorityOf(t.Severity)
		}
		s.Alert = &a
		out = a.alert()
		return s, nil
	})
	return out, wrap(err)
}

// UpdateTriage changes an alert's triage and nothing else, by compare and
// set: fn sees the triage as it stands (nil when it has none) and returns the
// next one, or false to leave it. It returns the alert as it then is.
func (e *Engine) UpdateTriage(tenant, id string, fn func(cur *Triage) (Triage, bool)) (Alert, error) {
	var out Alert
	_, err := e.kept.Update(tenant, alertKey(id), func(s stored, exists bool) (stored, error) {
		if !exists || s.Alert == nil || s.Alert.ID != id {
			return s, fmt.Errorf("%w: alert %q", ErrNotFound, id)
		}
		a := *s.Alert
		var cur *Triage
		if a.Triage != nil {
			c := *a.Triage
			c.Related = slices.Clone(c.Related)
			cur = &c
		}
		next, change := fn(cur)
		if !change {
			out = a.alert()
			return s, state.ErrUnchanged
		}
		if err := next.validate(); err != nil {
			return s, err
		}
		next.Related = slices.Clone(next.Related)
		a.Triage = &next
		s.Alert = &a
		out = a.alert()
		return s, nil
	})
	return out, wrap(err)
}

// OnRaise names a function told of every alert once it is kept: raised by a
// rule, by the platform, by an agent or by a session's lifecycle. A retry
// that raises nothing new tells it nothing. It is called after the write, in
// the raiser's goroutine, so it must not block: anything slow it starts runs
// on its own.
func (e *Engine) OnRaise(fn func(tenant string, a Alert)) {
	e.onRaise.Store(&fn)
}

// raised tells the watcher of the alerts just kept.
func (e *Engine) raised(tenant string, raised []Alert) {
	fn := e.onRaise.Load()
	if fn == nil || *fn == nil {
		return
	}
	for _, a := range raised {
		(*fn)(tenant, a)
	}
}

// Related are the alerts in all that look like the same problem as a: raised
// from the same run, or by the same rule (or the same platform key) about the
// same agent, within RelatedWindow before it. Newest first, at most
// MaxRelated.
func Related(a Alert, all []Alert) []TriageRef {
	var found []Alert
	for _, b := range all {
		if b.ID == a.ID || b.At.After(a.At) || a.At.Sub(b.At) > RelatedWindow {
			continue
		}
		sameRun := a.RunID != "" && b.RunID == a.RunID
		sameRule := a.Rule != "" && b.Rule == a.Rule && b.Agent == a.Agent
		sameSource := a.Rule == "" && b.Rule == "" && a.Kind == b.Kind && a.Agent != "" && b.Agent == a.Agent
		if sameRun || sameRule || sameSource {
			found = append(found, b)
		}
	}
	slices.SortStableFunc(found, func(x, y Alert) int { return y.At.Compare(x.At) })
	out := make([]TriageRef, 0, min(len(found), MaxRelated))
	for _, b := range found {
		if len(out) == MaxRelated {
			break
		}
		out = append(out, TriageRef{ID: b.ID, Title: clipText(b.Title, 200)})
	}
	return out
}

// Suggest is the rules' triage of an alert: a pure function of it, of the
// error of the run that raised it (runError, "" when there is none), and of
// the alerts kept before it. It is what an alert shows when the workspace
// chose no triage agent, and while the one it chose works.
//
// seen reports the related alerts the alert's own readers may read, nil for
// all of them. Only those count as repeats: the cause and the severity say
// nothing of an alert a reader may not see. Every related alert is still
// named, and each reader is shown only those they may read.
func Suggest(a Alert, runError string, all []Alert, seen func(Alert) bool) Triage {
	related := Related(a, all)
	repeated := 0
	for _, r := range related {
		if i := slices.IndexFunc(all, func(b Alert) bool { return b.ID == r.ID }); i >= 0 && (seen == nil || seen(all[i])) {
			repeated++
		}
	}
	t := Triage{Source: TriageRules, Severity: SuggestWarning, Related: related, At: a.At}
	switch {
	case a.Severity == Critical || a.Priority == Urgent:
		t.Severity = SuggestCritical
	case a.Priority == Low:
		t.Severity = SuggestInfo
	}
	who := a.Agent
	if who == "" {
		who = "The agent"
	}
	switch a.Kind {
	// A run no rule spoke for is raised as a "failure", from its inbox message.
	case RunFailed, "failure":
		t.Cause, t.NextStep = failureCause(who, runError)
	case FailureRate:
		t.Cause = "Several runs failed, so the cause is likely shared: a provider, a key or a tool."
		t.NextStep = "Open two of the failed runs and compare their errors."
	case SlowRun:
		t.Cause = "The run took longer than the rule allows."
		t.NextStep = "Open the run's trace and find the step that took longest."
	case EvalBelow:
		t.Cause = "Fewer eval cases passed than expected. A recent change may be why."
		t.NextStep = "Compare the failed cases with the last run that passed."
	case Spend:
		t.Cause = "Spending passed the rule's threshold."
		t.NextStep = "Check which agent or conversation spent the most in Usage."
	case Budget:
		t.Cause = "A limit is close or reached, so runs may be refused."
		t.NextStep = "Raise the limit in Settings, Limits, or wait for it to reset."
	case "approval":
		t.Cause = "Waiting for a person to approve a tool call."
		t.NextStep = "Review the approval in its session, and allow or deny it."
	case "clarification":
		t.Cause = "Waiting for a person to answer a question."
		t.NextStep = "Open the question in its session and answer it."
	case "connection":
		t.Cause = "A connection was refused, so its tools fail."
		t.NextStep = "Reconnect the account in Settings, Connections."
	case "eval":
		t.Cause = "The answer failed a check, so it may be incomplete."
		t.NextStep = "Press Review to see which checks failed and why."
	default:
		t.Cause = firstSentence(a.Body)
		switch {
		case t.Cause != "":
		case a.Agent != "":
			t.Cause = "Raised by " + a.Agent + " for a person to act on."
		default:
			t.Cause = "Raised for a person to act on."
		}
		t.NextStep = "Open the session and do what it asks."
	}
	if n := repeated; n >= repeats {
		t.Cause = clipText(fmt.Sprintf("%s It happened %d times in the 7 days before.", t.Cause, n), MaxTriageText)
		if t.Severity == SuggestWarning {
			t.Severity = SuggestCritical
		}
	}
	t.Cause, t.NextStep = clipText(t.Cause, MaxTriageText), clipText(t.NextStep, MaxTriageText)
	return t
}

// failureCause names what a run's error most likely means, and what to
// check, from its words alone.
func failureCause(who, runError string) (string, string) {
	e := strings.ToLower(runError)
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(e, w) })
	}
	// A status code counts only as a word of its own: an id in the error may
	// hold the same digits.
	code := func(codes ...string) bool {
		return slices.ContainsFunc(strings.FieldsFunc(e, func(r rune) bool { return r < '0' || r > '9' }), func(f string) bool {
			return slices.Contains(codes, f)
		})
	}
	switch {
	case has("deadline exceeded", "timeout", "timed out"):
		return who + " reached its time limit.", "Find the step that was still working."
	case code("429") || has("rate limit", "too many requests", "overloaded"):
		return "The model provider is at its rate limit.", "Raise the provider's limit, or give the agent a fallback model."
	case code("401", "403") || has("api key", "api-key", "unauthorized", "forbidden", "credential"):
		return "A credential was refused.", "Check the key in Settings, or reconnect."
	case code("402") || has("spend limit", "budget"):
		return "A spend limit refused the run.", "Check the limit in Settings, Limits."
	case has("max iterations", "maximum iterations"):
		return who + " ran out of steps.", "Ask for less at once, or raise the agent's step limit."
	case has("tool"):
		return who + " failed in a tool call.", "Read the failing tool's error."
	case strings.TrimSpace(runError) != "":
		// Runtime errors nest: the line that names the cause is the last.
		lines := strings.Split(strings.TrimSpace(runError), "\n")
		return clipText(who+" failed: "+firstSentence(lines[len(lines)-1]), MaxTriageText), "Check the run's last steps."
	}
	return who + " failed.", "Check the run's last steps."
}

// firstSentence is text's first line, its first sentence, on one line.
func firstSentence(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.Join(strings.Fields(line), " ")
	if i := strings.Index(line, ". "); i > 0 {
		line = line[:i+1]
	}
	return clipText(line, 300)
}

// clipText shortens text to a limit in bytes, on a rune boundary.
func clipText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && s[limit]&0xC0 == 0x80 {
		limit--
	}
	return strings.TrimSpace(s[:limit])
}
