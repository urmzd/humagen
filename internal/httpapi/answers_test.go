package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
)

// twoWriter is a model that writes two files in one message, then says it
// is done once it has their results.
type twoWriter struct{}

func (twoWriter) Stream(ctx context.Context, req sdktypes.Request) (<-chan sdktypes.Delta, error) {
	reply := agenttest.TextResponse("Done.")
	if !strings.Contains(fmt.Sprintf("%+v", req.Messages.All()), "ToolResultPart") {
		renumber := agenttest.Reindexer()
		reply = nil
		for _, call := range [][]sdktypes.Delta{
			agenttest.ToolCallResponse("call-a", platform.ToolFileWrite, map[string]any{"path": "a.md", "content": "a"}),
			agenttest.ToolCallResponse("call-b", platform.ToolFileWrite, map[string]any{"path": "b.md", "content": "b"}),
		} {
			for _, d := range call {
				reply = append(reply, renumber(d))
			}
		}
	}
	return (&agenttest.ScriptedProvider{Responses: [][]sdktypes.Delta{reply}}).Stream(ctx, req)
}

// postAnswers posts a batch of answers and returns each question's status.
func postAnswers(t *testing.T, f *fixture, tok, run, body string, code int) map[string]map[string]any {
	t.Helper()
	res, out := f.do(t, nil, "POST", "/api/runs/"+run+"/answers", tok, body)
	if res.StatusCode != code {
		t.Fatalf("POST /api/runs/%s/answers %s = %d %v, want %d", run, body, res.StatusCode, out, code)
	}
	got := map[string]map[string]any{}
	list, _ := out["answers"].([]any)
	for _, a := range list {
		a := a.(map[string]any)
		got[a["question"].(string)] = a
	}
	return got
}

// A batch of answers is one request: it needs runs:write, finds only the
// caller's workspace's run, is bounded, answers only the questions it
// names, each as a single answer would be checked, and says what became of
// each.
func TestABatchOfAnswersIsCheckedPerQuestion(t *testing.T) {
	f := newFixtureWith(t, platform.Config{
		AgentOptions: []native.Option{native.WithProvider(native.ProviderOpenAI, func(native.Spec) (sdktypes.Provider, error) { return twoWriter{}, nil })},
	})
	ana := f.person(t, "acme", "ana", "Ana", "humagen-operators")
	olu := f.person(t, "acme", "olu", "Olu", "humagen-operators")
	vic := f.person(t, "acme", "vic", "Vic", "humagen-viewers")
	globex := f.person(t, "globex", "gus", "Gus", "humagen-admins")
	admin := f.person(t, "acme", "ada", "Ada", "humagen-admins")
	want(t, f, admin, "POST", "/api/agents", `{"name":"writer","model":"m","provider":"openai","system_prompt":"Write.","tools":["file_write"],"approvals":["file_write"],"approvers":["role:operator"]}`, http.StatusCreated)
	run := want(t, f, ana, "POST", "/api/runs", `{"agent":"writer","text":"Write both"}`, http.StatusAccepted)["id"].(string)
	var asked []string
	for deadline := time.Now().Add(10 * time.Second); len(asked) < 2 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		asked = asked[:0]
		now := want(t, f, ana, "GET", "/api/runs/"+run, "", http.StatusOK)
		qs, _ := now["questions"].([]any)
		for _, q := range qs {
			asked = append(asked, q.(map[string]any)["id"].(string))
		}
	}
	if len(asked) != 2 {
		t.Fatalf("the run asked %v, want two approvals", asked)
	}
	a, b := asked[0], asked[1]
	both := fmt.Sprintf(`{"action":"approve","questions":[%q,%q]}`, a, b)

	// Refused before anything is answered.
	if res, _ := f.do(t, nil, "POST", "/api/runs/"+run+"/answers", vic, both); res.StatusCode != http.StatusForbidden {
		t.Fatalf("a viewer's batch = %d, want 403", res.StatusCode)
	}
	if res, _ := f.do(t, nil, "POST", "/api/runs/"+run+"/answers", globex, both); res.StatusCode != http.StatusNotFound {
		t.Fatalf("another workspace's batch = %d, want 404", res.StatusCode)
	}
	many := make([]string, platform.MaxBatchAnswers+1)
	for i := range many {
		many[i] = fmt.Sprintf("%q", fmt.Sprint("q-", i))
	}
	for _, body := range []string{
		`{"action":"approve","questions":[` + strings.Join(many, ",") + `]}`,
		`{"action":"approve","questions":[]}`,
		fmt.Sprintf(`{"action":"choose","questions":[%q]}`, a),
		fmt.Sprintf(`{"action":"approve","questions":[%q],"note":"x"}`, a),
	} {
		if res, out := f.do(t, nil, "POST", "/api/runs/"+run+"/answers", olu, body); res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s = %d %v, want 400", body, res.StatusCode, out)
		}
	}

	// The person who asked for the work may not approve its calls.
	self := postAnswers(t, f, ana, run, fmt.Sprintf(`{"action":"approve","questions":[%q]}`, a), http.StatusOK)
	if s := self[a]; s["status"] != platform.BatchRefused || !strings.Contains(fmt.Sprint(s["reason"]), "someone else must approve") {
		t.Fatalf("the asker's own approval = %v", s)
	}

	// One answered, one not waiting.
	first := postAnswers(t, f, olu, run, fmt.Sprintf(`{"action":"approve","questions":[%q,"q-404"]}`, a), http.StatusOK)
	if first[a]["status"] != platform.BatchAnswered || first["q-404"]["status"] != platform.BatchNotFound {
		t.Fatalf("the first batch = %v", first)
	}
	o := first[a]["message"].(map[string]any)["parts"].([]any)[0].(map[string]any)["outcome"].(map[string]any)
	if o["action"] != "approve" || o["by"] != "olu" || o["by_name"] != "Olu" {
		t.Fatalf("the answered question records %v", o)
	}
	// Then both, pressed again: the first stands, the second is answered.
	second := postAnswers(t, f, olu, run, both, http.StatusOK)
	if second[a]["status"] != platform.BatchSettled || second[b]["status"] != platform.BatchAnswered {
		t.Fatalf("the second batch = %v", second)
	}
	// Both answered, the run goes on.
	var status any
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if status = want(t, f, ana, "GET", "/api/runs/"+run, "", http.StatusOK)["status"]; status != "parked" {
			return
		}
	}
	t.Fatalf("the run is %v once both calls were approved", status)
}
