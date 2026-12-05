package glossary

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/urmzd/saige/orchestration/runtime"
)

func catalog(t *testing.T, block string) runtime.Catalog {
	t.Helper()
	v, err := New(context.Background(), json.RawMessage(block))
	if err != nil {
		t.Fatal(err)
	}
	c, ok := v.(runtime.Catalog)
	if !ok {
		t.Fatalf("New returned %T, which the tools slot does not take", v)
	}
	return c
}

func TestTheToolAnswersATermInAnyCase(t *testing.T) {
	tools, err := catalog(t, `{"terms": {"SLA": "The response time a contract promises."}}`)(runtime.Request{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tool, err := tools.Lookup(ToolName)
	if err != nil {
		t.Fatal(err)
	}
	got, err := tool.Execute(context.Background(), map[string]any{"term": " sla "})
	if err != nil || got != "The response time a contract promises." {
		t.Fatalf("got %q, %v", got, err)
	}
	got, _ = tool.Execute(context.Background(), map[string]any{"term": "KPI"})
	if !strings.Contains(got, "not in the glossary") || !strings.Contains(got, "sla") {
		t.Fatalf("an unknown term answered %q", got)
	}
}

func TestABlockWithNoTermsOrAnUnknownFieldIsRefused(t *testing.T) {
	for _, block := range []string{`{}`, `{"terms": {}}`, `{"term": {"SLA": "x"}}`} {
		if _, err := New(context.Background(), json.RawMessage(block)); err == nil {
			t.Errorf("block %s was accepted", block)
		}
	}
}
