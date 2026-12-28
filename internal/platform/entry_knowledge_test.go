package platform_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/urmzd/humagen-sdk/agent/agenttest"
	sdktypes "github.com/urmzd/humagen-sdk/agent/types"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/catalog"
	"github.com/urmzd/humagen/pkg/corpora"
	"github.com/urmzd/humagen/pkg/inbox"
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

// salesWarehouse lists one table and answers a query only for a person with a
// login of their own.
type salesWarehouse struct{ system, path, row string }

func (w salesWarehouse) Crawl(context.Context) ([]catalog.Entry, error) {
	return []catalog.Entry{{System: w.system, Kind: "table", Path: w.path, Description: "Orders by region", Schema: []catalog.Column{{Name: "region"}, {Name: "total"}}}}, nil
}

func (w salesWarehouse) QueryAs(ctx context.Context, token func(context.Context) (string, error), _ string) (catalog.Result, error) {
	if _, err := token(ctx); err != nil {
		return catalog.Result{}, err
	}
	return catalog.Result{Columns: []string{"region", "total"}, Rows: [][]any{{w.row, int64(412)}}}, nil
}

// The coordinator comes with the tool that reads a warehouse's rows, for
// Snowflake and BigQuery alike: it finds the table, then reads the rows with
// the login of the person who asked, once they allow the query they are shown,
// and is still the platform's own agent.
// Without a login it is told to have them connect one. In a workspace with no
// warehouse it is not offered the tool.
func TestTheCoordinatorReadsAWarehousesRowsAsThePersonAsking(t *testing.T) {
	query := func(connector, table string) []sdktypes.Delta {
		return agenttest.ToolCallResponse("rows-"+connector, platform.ToolCorpusQuery, map[string]any{"corpus": "sales", "connector": connector, "sql": "SELECT region, total FROM " + table})
	}
	c := entryCast([][]sdktypes.Delta{
		say("I have no rows to read."),
		agenttest.ToolCallResponse("look", platform.ToolCorpusSearch, map[string]any{"query": "orders by region"}),
		query("snow", "SALES.PUBLIC.ORDERS"),
		say("The north sold 412."),
		query("big", "acme.sales.orders"),
		say("Connect your login first."),
	}, nil)
	roles, err := auth.ParsePolicy("test", "role admin { allow * on * }\ngrant admin to subject \"ada\"\n")
	if err != nil {
		t.Fatal(err)
	}
	snow := salesWarehouse{"snowflake", "SALES.PUBLIC.ORDERS", "north"}
	big := salesWarehouse{"bigquery", "acme.sales.orders", "south"}
	p := stage(t, c, platform.Config{
		Policy: roles, PreinstallBuiltins: true, TestBuiltinProvider: "offline", TestBuiltinModel: "offline",
		CredentialValues: map[string]bool{tenant: true},
		Connectors: []platform.CatalogConnector{
			{Tenant: tenant, Connector: catalog.Connector{Name: "snow", System: snow.system, Owner: "ada"}, Crawler: snow, Reader: snow},
			{Tenant: tenant, Connector: catalog.Connector{Name: "big", System: big.system, Owner: "ada"}, Crawler: big, Reader: big},
		},
	})
	setAgents(t, p, "~", platform.AgentsInput{Enable: []string{"*"}, Default: "*"})
	if err := p.EnsureBuiltins(t.Context(), tenant); err != nil {
		t.Fatal(err)
	}
	// allow is the warehouse whose query the person is asked about, if any.
	ask := func(text, allow string) (offered bool, last string) {
		t.Helper()
		v, err := p.StartSession(t.Context(), admin, platform.SessionInput{Project: "~", Text: text})
		if err != nil {
			t.Fatal(err)
		}
		run := sessionRun(t, v).ID
		if allow != "" {
			q := await(t, p, run, runs.Parked).Question
			if q == nil || !strings.Contains(q.Prompt, "read rows from "+allow+" with your login") || !strings.Contains(string(q.Tool.Arguments), "SELECT region, total") {
				t.Fatalf("asked %+v", q)
			}
			if in, _, err := p.Inbox.Page(tenant, inbox.Query{Reader: "ada", Limit: 10}); err != nil || !slices.ContainsFunc(in, func(m inbox.Message) bool { return m.Subject == "humagen wants to read warehouse rows" }) {
				t.Fatalf("ada's inbox = %+v, %v", in, err)
			}
			if _, err := p.AnswerQuestion(t.Context(), admin, run, q.ID, platform.QuestionAnswer{Action: platform.ActApprove}); err != nil {
				t.Fatal(err)
			}
		}
		await(t, p, run, runs.Completed)
		sent := c.requests(platform.BuiltinEntry)
		return slices.Contains(c.offered(platform.BuiltinEntry), platform.ToolCorpusQuery), sent[len(sent)-1]
	}

	if offered, _ := ask("How did the north do?", ""); offered {
		t.Fatal("offered rows with no warehouse to read")
	}
	for _, name := range []string{"snow", "big"} {
		within(t, "the "+name+" crawl", func() bool {
			at, err := p.CatalogStore.Connector(tenant, name)
			return err == nil && at.CrawledAt != nil
		})
	}
	if _, err := p.CreateCorpus(admin, platform.CorpusCreate{Name: "sales", Title: "Sales", Agents: []string{platform.BuiltinEntry}, Members: []corpora.Member{{Kind: corpora.Catalog, Name: "snow"}, {Kind: corpora.Catalog, Name: "big"}}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetCatalogLogin(admin, "snow", platform.CatalogLoginInput{Value: "pat-ada"}); err != nil {
		t.Fatal(err)
	}
	offered, last := ask("How did the north do?", "snow")
	if !offered || !strings.Contains(last, "SALES.PUBLIC.ORDERS") || !strings.Contains(last, `[["north",412]]`) {
		t.Fatalf("offered %v, and sent %s", offered, last)
	}
	if strings.Contains(last, "pat-ada") {
		t.Fatal("the login reached the model")
	}
	offered, last = ask("And the south, in BigQuery?", "")
	if !offered || !strings.Contains(last, "connect your own login") || strings.Contains(last, `"south"`) {
		t.Fatalf("with no BigQuery login: offered %v, and sent %s", offered, last)
	}
	r, err := p.Agents.Get(t.Context(), tenant, platform.BuiltinEntry, 0)
	if err != nil || r.CreatedBy != "platform" || r.Spec.Package == nil {
		t.Fatalf("giving it a warehouse changed the agent: %+v, %v", r, err)
	}
}
