package httpapi

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	saigetypes "github.com/urmzd/humagen-sdk/agent/types"
	"github.com/urmzd/humagen-sdk/orchestration/turn/native"

	"github.com/urmzd/humagen/internal/platform"
)

// memoryAskFixture is a workspace whose memory agent, keeper, answers each
// request with what reply holds at the time.
func memoryAskFixture(t *testing.T) (*fixture, string, *atomic.Value) {
	t.Helper()
	reply := &atomic.Value{}
	reply.Store(`{"answer":"Nothing is kept yet.","used":[],"changes":[]}`)
	f := newFixtureWith(t, platform.Config{AgentOptions: []native.Option{
		native.WithProvider(native.ProviderOpenAI, func(native.Spec) (saigetypes.Provider, error) {
			return &agenttest.ScriptedProvider{Responses: [][]saigetypes.Delta{agenttest.TextResponse(reply.Load().(string))}}, nil
		}),
	}})
	owner := f.person(t, "acme", "ada", "Ada", "humagen-admins")
	want(t, f, owner, "POST", "/api/agents", helperSpec, http.StatusCreated)
	want(t, f, owner, "POST", "/api/agents", `{"name":"keeper","model":"x","provider":"openai","system_prompt":"Keep memory."}`, http.StatusCreated)
	return f, owner, reply
}

func setMemoryAgent(t *testing.T, f *fixture, owner, agent string) {
	t.Helper()
	_, st := read(t, f, owner, "/api/settings")
	st["memory_agent"] = agent
	want(t, f, owner, "PUT", "/api/settings", mustJSON(t, st), http.StatusOK)
}

// exerciseMemoryAskContract asks an agent's memory and a person's own, turns
// an agent's memory off, and deletes both, against the contract.
func exerciseMemoryAskContract(t *testing.T, c *contract) {
	t.Helper()
	f, owner, reply := memoryAskFixture(t)
	on := &contract{t: t, f: f, spec: c.spec, seen: c.seen}

	// No memory agent: the request is refused and says why.
	if got := on.call(owner, "POST", "/api/agents/{name}/memory/ask", "/api/agents/helper/memory/ask", `{"text":"What do we deploy with?"}`, http.StatusConflict); !strings.Contains(got.str("error"), "memory agent") {
		t.Errorf("the refusal does not say what is missing: %s", got.raw)
	}
	on.call(owner, "POST", "/api/me/memory/ask", "/api/me/memory/ask", `{"text":"What do I prefer?"}`, http.StatusConflict)
	setMemoryAgent(t, f, owner, "keeper")

	note := on.call(owner, "POST", "/api/agents/{name}/memory", "/api/agents/helper/memory", `{"text":"Deploys run from the old script.","kind":"decision"}`, http.StatusCreated)
	id := note.str("id")
	answer, _ := json.Marshal(map[string]any{
		"answer": "Deploys run from the old script. I proposed the change you asked for.",
		"used":   []string{id, "m_made_up"},
		"changes": []map[string]any{
			{"op": "edit", "id": id, "text": "Deploys run from the pipeline."},
			{"op": "add", "text": "Releases happen on Tuesdays.", "kind": "decision"},
		},
	})
	reply.Store("```json\n" + string(answer) + "\n```")
	got := on.call(owner, "POST", "/api/agents/{name}/memory/ask", "/api/agents/helper/memory/ask", `{"text":"Deploys now run from the pipeline, and add that releases happen on Tuesdays."}`, http.StatusOK)
	var body struct {
		Answer    string `json:"answer"`
		Run       string `json:"run"`
		Used      []struct{ ID string }
		Proposals []struct {
			ID, Text, Status, Replaces, By string
		}
	}
	if err := json.Unmarshal(got.raw, &body); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(body.Answer, "Deploys run from the old script.") || body.Run == "" {
		t.Errorf("answer = %+v", body)
	}
	if len(body.Used) != 1 || body.Used[0].ID != id {
		t.Errorf("used %+v, want only the note that exists", body.Used)
	}
	if len(body.Proposals) != 2 || body.Proposals[0].Replaces != id || body.Proposals[0].Status != "pending" || body.Proposals[1].Text != "Releases happen on Tuesdays." || body.Proposals[0].By != "ada" {
		t.Fatalf("proposals = %+v", body.Proposals)
	}
	// Nothing changed on the answer's word.
	_, raw := get(t, f, owner, "/api/agents/helper/memory")
	if !strings.Contains(raw, "Deploys run from the old script.") {
		t.Fatalf("the note changed before anyone kept the proposal: %s", raw)
	}
	on.call(owner, "POST", "/api/agents/{name}/memory/approve", "/api/agents/helper/memory/approve", `{"ids":["`+body.Proposals[0].ID+`"]}`, http.StatusOK)
	_, raw = get(t, f, owner, "/api/agents/helper/memory")
	if strings.Contains(raw, "old script") || !strings.Contains(raw, `"id":"`+id+`","text":"Deploys run from the pipeline."`) {
		t.Fatalf("keeping the edit did not correct the note in place: %s", raw)
	}

	// A person's own memory answers the same way.
	reply.Store(`{"answer":"You prefer short answers.","used":[],"changes":[]}`)
	on.call(owner, "POST", "/api/me/memory", "/api/me/memory", `{"text":"Prefer short answers.","kind":"preference"}`, http.StatusCreated)
	if mine := on.call(owner, "POST", "/api/me/memory/ask", "/api/me/memory/ask", `{"text":"What do I prefer?"}`, http.StatusOK); mine.str("answer") != "You prefer short answers." {
		t.Errorf("personal answer: %s", mine.raw)
	}
	on.call(owner, "DELETE", "/api/me/memory", "/api/me/memory", "", http.StatusNoContent)
	if _, raw := get(t, f, owner, "/api/me/memory"); strings.Contains(raw, "short answers") {
		t.Errorf("personal memory outlived Delete All: %s", raw)
	}

	// Off keeps the notes and is kept across Delete All.
	if s := on.call(owner, "GET", "/api/agents/{name}/memory/settings", "/api/agents/helper/memory/settings", "", http.StatusOK); strings.TrimSpace(string(s.raw)) != `{"on":true,"writer":"keeper"}` {
		t.Errorf("settings = %s", s.raw)
	}
	on.call(owner, "PUT", "/api/agents/{name}/memory/settings", "/api/agents/helper/memory/settings", `{}`, http.StatusBadRequest)
	if s := on.call(owner, "PUT", "/api/agents/{name}/memory/settings", "/api/agents/helper/memory/settings", `{"on":false}`, http.StatusOK); strings.TrimSpace(string(s.raw)) != `{"on":false,"writer":"keeper"}` {
		t.Errorf("settings = %s", s.raw)
	}
	on.call(owner, "DELETE", "/api/agents/{name}/memory", "/api/agents/helper/memory", "", http.StatusNoContent)
	if _, raw := get(t, f, owner, "/api/agents/helper/memory"); strings.Contains(raw, "pipeline") || strings.Contains(raw, "Tuesdays") {
		t.Errorf("notes outlived Delete All: %s", raw)
	}
	if s := on.call(owner, "GET", "/api/agents/{name}/memory/settings", "/api/agents/helper/memory/settings", "", http.StatusOK); strings.TrimSpace(string(s.raw)) != `{"on":false,"writer":"keeper"}` {
		t.Errorf("Delete All turned memory back on: %s", s.raw)
	}
}

// Asking needs the right to change the memory: a reader is refused, and a
// person whose request names a note in another memory proposes nothing.
func TestAskingMemoryTakesTheRightToChangeIt(t *testing.T) {
	f, owner, reply := memoryAskFixture(t)
	setMemoryAgent(t, f, owner, "keeper")
	reader := f.machine(t, "acme", "humagen:agents:read", "humagen:runs:read", "humagen:runs:write")
	want(t, f, reader, "POST", "/api/agents/helper/memory/ask", `{"text":"What do we deploy with?"}`, http.StatusForbidden)
	want(t, f, reader, "PUT", "/api/agents/helper/memory/settings", `{"on":false}`, http.StatusForbidden)
	want(t, f, reader, "DELETE", "/api/agents/helper/memory", "", http.StatusForbidden)
	want(t, f, reader, "GET", "/api/agents/helper/memory/settings", "", http.StatusOK)

	// The personal note's id is no note of the agent's.
	mine := want(t, f, owner, "POST", "/api/me/memory", `{"text":"Prefer short answers."}`, http.StatusCreated)["id"]
	answer, _ := json.Marshal(map[string]any{"answer": "Done.", "used": []any{mine}, "changes": []map[string]any{{"op": "forget", "id": mine}}})
	reply.Store(string(answer))
	got := want(t, f, owner, "POST", "/api/agents/helper/memory/ask", `{"text":"Forget my preference."}`, http.StatusOK)
	if used, _ := got["used"].([]any); len(used) != 0 {
		t.Errorf("used a note of another memory: %v", got)
	}
	if props, _ := got["proposals"].([]any); len(props) != 0 {
		t.Errorf("proposed a change to another memory: %v", got)
	}
	if _, raw := get(t, f, owner, "/api/me/memory"); !strings.Contains(raw, "Prefer short answers.") {
		t.Errorf("the personal note was touched: %s", raw)
	}
	// An answer that is not the object asked for is shown as it is.
	reply.Store("I could not read the notes.")
	if got := want(t, f, owner, "POST", "/api/agents/helper/memory/ask", `{"text":"Anything?"}`, http.StatusOK); got["answer"] != "I could not read the notes." {
		t.Errorf("answer = %v", got)
	}
	want(t, f, owner, "POST", "/api/agents/helper/memory/ask", `{"text":""}`, http.StatusBadRequest)
}
