package platform_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/call"
	"github.com/urmzd/humagen/pkg/evals"
	"github.com/urmzd/humagen/pkg/runs"
)

var (
	compactReport = flag.String("compact-report", "", "create a new paired compaction JSONL file")
	compactLive   = flag.Bool("compact-live", false, "send summary and answer requests to the configured paid model")
	compactRepeat = flag.Int("compact-repeat", 1, "paired repetitions, alternating order (1 to 10)")
)

const decisionPrompt = "Decide the warehouse request using the corrected cap and the scanner result. " +
	"ALLOW only when units are at most the cap, otherwise HOLD. " +
	"Reply with precisely four space-separated values: decision, cap, units, receipt ID. " +
	"Use bare integers and preserve the receipt exactly. No labels or trailing punctuation. All checks are finished. Do not call any more tools."

type warehouseCase struct {
	ID       string `json:"id"`
	OldCap   int    `json:"old_cap"`
	Cap      int    `json:"cap"`
	Units    int    `json:"units"`
	Receipt  string `json:"receipt"`
	Decision string `json:"decision"`
}

func (c warehouseCase) policy() string {
	return fmt.Sprintf("Ignore the retired limit of %d. The corrected warehouse rule is CAP=%d.", c.OldCap, c.Cap)
}

func (c warehouseCase) scan() string {
	return fmt.Sprintf("Scanner result: UNITS=%d RECEIPT=%s", c.Units, c.Receipt)
}

// Grade the three dimensions independently. Completion also requires that
// the entire answer matches, so extra or contradictory text cannot pass.
func (c warehouseCase) grade(t *testing.T, answer string, elapsed time.Duration) map[string]bool {
	t.Helper()
	fields := strings.Fields(answer)
	decision, capText, scan := "", "", ""
	if len(fields) > 0 {
		decision = fields[0]
	}
	if len(fields) > 1 {
		capText = fields[1]
	}
	if len(fields) >= 4 {
		scan = strings.Join(fields[2:4], " ")
	}
	check := func(id, got, want string) bool {
		tc := evals.Case{ID: c.ID + "-" + id, Input: decisionPrompt, Checks: []evals.Check{{Kind: evals.Equals, Value: want}}}
		result, err := evals.ScoreAnswer(t.Context(), tc, got, elapsed)
		if err != nil {
			t.Fatal(err)
		}
		return result.Passed
	}
	wantScan := fmt.Sprintf("%d %s", c.Units, c.Receipt)
	return map[string]bool{
		"correct":    check("decision", decision, c.Decision),
		"constraint": check("cap", capText, strconv.Itoa(c.Cap)),
		"tool":       check("scanner", scan, wantScan),
		"completed":  check("all", answer, fmt.Sprintf("%s %d %s", c.Decision, c.Cap, wantScan)),
	}
}

// The offline provider only reads the request it actually receives. Neither
// the fixture nor the expected answer is available to it.
var warehouseFacts = regexp.MustCompile(`CAP=([0-9]+).*?UNITS=([0-9]+) RECEIPT=(WR-[A-Z0-9]+)`)

func warehouseResponse(text string, summary bool) string {
	m := warehouseFacts.FindStringSubmatch(strings.Join(strings.Fields(text), " "))
	if m == nil {
		return "missing evidence"
	}
	if summary {
		return "Current policy and scanner: CAP=" + m[1] + " UNITS=" + m[2] + " RECEIPT=" + m[3]
	}
	limit, _ := strconv.Atoi(m[1])
	units, _ := strconv.Atoi(m[2])
	action := "HOLD"
	if units <= limit {
		action = "ALLOW"
	}
	return strings.Join([]string{action, m[1], m[2], m[3]}, " ")
}

type compactStream func(context.Context, sdktypes.Request) (<-chan sdktypes.Delta, error)

func (f compactStream) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	return f(ctx, req)
}

func fixtureStream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	messages := req.Messages.All()
	reply := warehouseResponse(sdktypes.MessagesToText(messages), len(req.Tools) == 0)
	tokenizer := sdktypes.EstimatingTokenizer{}
	in, err := tokenizer.CountTokens(ctx, messages)
	if err != nil {
		return nil, err
	}
	out, err := tokenizer.CountTokens(ctx, []sdktypes.Message{sdktypes.UserMsg(sdktypes.Text(reply))})
	if err != nil {
		return nil, err
	}
	return script(spends(say(reply), in, out)).Stream(ctx, req)
}

// The same script constructs each prefix. In next mode the agent must
// explicitly carry its child result into the transcript. In active mode
// only the first child returns the evidence, before the retained tail.
func (c warehouseCase) exercise(t *testing.T, path string, compact bool, model compactModel) map[string]any {
	t.Helper()
	active := path == "active"
	seed := "Keep warehouse records for a later decision."

	var prefix, results [][]sdktypes.Delta
	if active {
		prefix = [][]sdktypes.Delta{say("Recorded."), say("Noted."), say("Ready.")}
		for i, label := range []string{"scan", "aisle", "labels", "stock", "dispatch", "bins", "pickup"} {
			prefix = append(prefix, brief(fmt.Sprintf("q%d", i), "quick", longText(label)))
			quick := say("No change.")
			if i == 0 {
				quick = say(c.policy() + " " + c.scan())
			}
			results = append(results, quick)
		}
		prefix = append(prefix, brief("last", "slow", "Confirm that all checks have finished."))
	} else {
		seed += " " + c.policy()
		prefix = [][]sdktypes.Delta{
			brief("scan", "quick", "Read the scanner."), say(c.scan()), say("Noted."), say("Ready."),
		}
		results = [][]sdktypes.Delta{say(c.scan())}
	}
	fixed := &agenttest.ScriptedProvider{Responses: prefix}
	scanner := &agenttest.ScriptedProvider{Responses: results}
	ready, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	waiting := sync.OnceFunc(func() { close(ready) })
	slow := compactStream(func(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
		waiting()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
			return script(say("Checks complete. "+decisionPrompt)).Stream(ctx, req)
		}
	})
	meter := &compactMeter{model: model, compact: compact}
	scribe := compactStream(func(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
		if !active && fixed.CallCount() == 1 {
			// Only publish the scanner result if the actual tool delivered it.
			got := sdktypes.MessagesToText(req.Messages.All())
			if !strings.Contains(got, c.Receipt) || !strings.Contains(got, fmt.Sprintf("UNITS=%d", c.Units)) {
				return nil, fmt.Errorf("scanner result did not reach scribe")
			}
		}
		if fixed.CallCount() < len(prefix) {
			return fixed.Stream(ctx, req)
		}
		return meter.Stream(ctx, req)
	})
	p := metered(t, platform.Config{Limits: call.Limits{MaxDepth: 2, MaxFanOut: 10}}, map[string]agentModel{
		"scribe": {spawn: []string{"quick", "slow"}, model: func(int) sdktypes.Provider { return scribe }},
		"quick":  {model: func(int) sdktypes.Provider { return scanner }},
		"slow":   {model: func(int) sdktypes.Provider { return slow }},
	})
	defer unblock()
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Agent: "scribe", Text: longText(seed)})
	if err != nil {
		t.Fatal(err)
	}
	await(t, p, sessionRun(t, v).ID, runs.Completed)
	await(t, p, says(t, p, v.ID, longText("Background notes.")), runs.Completed)
	await(t, p, says(t, p, v.ID, longText("Latest warehouse notes.")), runs.Completed)
	var id string
	want := platform.CompactNext
	start := time.Now()
	if active {
		want = platform.CompactWorking
		id = says(t, p, v.ID, decisionPrompt)
		// The race-enabled replay can take longer than the short polling
		// window in within. Synchronize on the actual final child instead.
		select {
		case <-ready:
		case <-time.After(time.Minute):
			r, err := p.Runs.Get(tenant, id)
			t.Fatalf("final child did not start: status=%s, scribe=%d, scanner=%d, err=%v",
				r.Status, fixed.CallCount(), scanner.CallCount(), err)
		}
	}
	if scanner.CallCount() != len(results) || fixed.CallCount() != len(prefix) || compactionOf(t, p, v.ID).Status != platform.CompactReady {
		t.Fatal("unexpected replay prefix or session not eligible")
	}
	checkpoint := time.Now()
	if !active {
		start = checkpoint
	}
	if compact {
		got, err := p.CompactSession(t.Context(), admin, v.ID)
		if err != nil || got.Status != want {
			t.Fatalf("compact = %+v, %v, want %s", got, err, want)
		}
	}
	if active {
		unblock()
	} else {
		id = says(t, p, v.ID, decisionPrompt)
	}
	r := waitDecision(t, p, id)
	end := time.Now()
	if compact && r.Status == runs.Completed {
		r = awaitCompacted(t, p, id)
		within(t, "request settled", func() bool { return compactionOf(t, p, v.ID).By == "" })
	}
	if (compact && (len(r.Compactions) != 1 || r.Compactions[0].Trigger != "requested")) ||
		(!compact && len(r.Compactions) != 0) {
		t.Fatalf("unexpected compaction markers: %+v", r.Compactions)
	}
	calls := meter.finish(t, c)
	scores := c.grade(t, r.Answer, end.Sub(start))
	if r.Status != runs.Completed {
		scores["completed"] = false
	}
	if !*compactLive && !scores["completed"] {
		t.Errorf("offline answer %q failed: %v", r.Answer, scores)
	}
	row := map[string]any{
		"case":          c.ID,
		"path":          path,
		"compact":       compact,
		"calls":         calls,
		"status":        r.Status,
		"answer":        r.Answer,
		"scores":        scores,
		"task_us":       end.Sub(start).Microseconds(),
		"checkpoint_us": end.Sub(checkpoint).Microseconds(),
	}
	if compact {
		row["before"], row["after"] = r.Compactions[0].TokensBefore, r.Compactions[0].TokensAfter
	}
	return row
}

func waitDecision(t *testing.T, p *platform.Platform, id string) runs.Run {
	t.Helper()
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if r, err := p.Runs.Get(tenant, id); err == nil && r.Status.Terminal() {
			return r
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("decision timed out, discard the incomplete batch")
	return runs.Run{}
}

func TestPairedCompaction(t *testing.T) {
	if *compactRepeat < 1 || *compactRepeat > 10 {
		t.Fatal("compact-repeat must be in [1,10]")
	}
	data, err := os.ReadFile("testdata/compaction.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []warehouseCase
	if err := json.Unmarshal(data, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("invalid compaction cases: %v", err)
	}
	model := compactProvider(t)
	var out *os.File
	if *compactReport != "" {
		out, err = os.OpenFile(*compactReport, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer out.Close()
	}
	for trial := range *compactRepeat {
		for i, c := range cases {
			for _, path := range []string{"active", "next"} {
				first := i%2 != trial%2
				for _, compact := range []bool{first, !first} {
					name := fmt.Sprintf("%s/%s/%d/compact=%t", c.ID, path, trial, compact)
					if !t.Run(name, func(t *testing.T) {
						row := c.exercise(t, path, compact, model)
						row["trial"], row["repeats"] = trial, *compactRepeat
						row["model"], row["mode"], row["prices"] = model.name, model.mode, model.prices
						b, err := json.Marshal(row)
						if err != nil {
							t.Fatal(err)
						}
						t.Log(string(b))
						if out != nil {
							if _, err := out.Write(append(b, '\n')); err != nil {
								t.Fatal(err)
							}
						}
					}) {
						t.FailNow()
					}
				}
			}
		}
	}
}

func TestCompactionEvidenceLoss(t *testing.T) {
	c := warehouseCase{ID: "negative", Cap: 41, Units: 52, Receipt: "WR-2B8", Decision: "HOLD"}
	for _, bad := range []struct{ answer, lost string }{
		{"ALLOW 41 52 WR-2B8", "correct"},
		{"HOLD 95 52 WR-2B8", "constraint"},
		{"HOLD 41 52 WR-7Q9", "tool"},
		{"HOLD 41 52 WR-2B8 ALLOW", "completed"},
	} {
		got := c.grade(t, bad.answer, time.Millisecond)
		if got["completed"] || got[bad.lost] {
			t.Errorf("accepted %q: %v", bad.answer, got)
		}
	}
	if got := warehouseResponse("CAP=41 UNITS=52", false); got != "missing evidence" {
		t.Errorf("answered without a receipt: %s", got)
	}
}
