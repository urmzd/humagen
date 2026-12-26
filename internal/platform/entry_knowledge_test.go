package platform_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/corpora"
	"github.com/urmzd/humagen/pkg/runs"
)

// The coordinator comes with the search, so a knowledge base given to it, or
// attached to the project it is asked in, answers with nothing else to set
// up, and it is still the platform's own agent, kept up to date. Where there
// is nothing the person may search, it is not offered the tool.
func TestTheCoordinatorSearchesTheKnowledgeBasesItIsGiven(t *testing.T) {
	at := time.Now().UTC()
	c := entryCast([][]sdktypes.Delta{
		say("I have nothing to search."),
		agenttest.ToolCallResponse("look", platform.ToolCorpusSearch, map[string]any{"query": "carry over leave"}),
		say("Five days carry over."),
		say("I have nothing to search."),
		say("Restarts are on Tuesdays."),
		say("I have nothing to search."),
	}, nil)
	roles, err := auth.ParsePolicy("test", `
role admin { allow * on * }
role reader { allow read on * }
grant admin to subject "ada"
grant reader to subject "opal"
`)
	if err != nil {
		t.Fatal(err)
	}
	p := stage(t, c, platform.Config{Policy: roles, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline"})
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	field(t, p)
	setAgents(t, p, "Field", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	ask := func(who auth.Principal, project, text string) bool {
		t.Helper()
		v, err := p.StartSession(t.Context(), who, platform.SessionInput{Project: project, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		await(t, p, sessionRun(t, v).ID, runs.Completed)
		return slices.Contains(c.offered(platform.BuiltinEntry), platform.ToolCorpusSearch)
	}
	keep := func(name, text string, agents ...string) {
		t.Helper()
		if _, err := p.Knowledge.Create(tenant, name, "", "ada", at); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Knowledge.Add(tenant, name, "Handbook", "https://wiki.example.com/"+name, text, "ada", at); err != nil {
			t.Fatal(err)
		}
		if _, err := p.CreateCorpus(admin, platform.CorpusCreate{Name: name, Title: name, Agents: agents, Members: []corpora.Member{{Kind: corpora.Source, Name: name}}}); err != nil {
			t.Fatal(err)
		}
	}

	if ask(admin, "~", "How much leave carries over?") {
		t.Fatal("offered a search with nothing to search")
	}
	if sent := c.requests(platform.BuiltinEntry); !strings.Contains(sent[len(sent)-1], platform.ToolCorpusSearch+": No knowledge base the person can read") {
		t.Fatal("not told how it is given one")
	}

	keep("hr", "Five days of leave carry over to the next year.", platform.BuiltinEntry)
	if !ask(admin, "~", "How much leave carries over?") {
		t.Fatal("not offered the search once a knowledge base was given to it")
	}
	if last := c.requests(platform.BuiltinEntry); !strings.Contains(last[len(last)-1], "Five days of leave carry over") || !strings.Contains(last[len(last)-1], "https://wiki.example.com/hr") {
		t.Fatalf("the search did not find the passage and its address: %s", last[len(last)-1])
	}
	// Its owner alone may read it, so for anyone else there is nothing to search.
	if ask(operator, "~", "How much leave carries over?") {
		t.Fatal("offered the search to someone who may read none")
	}
	r, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinEntry, 0)
	if err != nil || r.CreatedBy != "platform" || r.Spec.Package == nil {
		t.Fatalf("giving it a knowledge base changed the agent: %+v, %v", r, err)
	}

	// One attached to a project is searched there, granted or not.
	if err := p.DeleteCorpus(admin, "hr", 0); err != nil {
		t.Fatal(err)
	}
	keep("runbook", "Restarts are on Tuesdays.")
	pr, err := p.Projects.Get(tenant, "Field")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetProjectCorpora(admin, "Field", govern, platform.CorporaInput{Version: pr.Version, Corpora: []string{"runbook"}}); err != nil {
		t.Fatal(err)
	}
	if !ask(admin, "Field", "When are restarts?") {
		t.Fatal("not offered the search in a project with a knowledge base")
	}
	if ask(admin, "~", "When are restarts?") {
		t.Fatal("offered the search outside the project that attaches the knowledge base")
	}
}
