package platform

import (
	"testing"

	"github.com/urmzd/saige/orchestration/runtime"
	"github.com/urmzd/saige/orchestration/turn/native"

	"github.com/urmzd/humagen/pkg/threads"
)

func TestNativeSearchStaysLocalForMentionsAndPrivateRuns(t *testing.T) {
	p, err := New(Config{Workspace: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })

	const tenant = "acme"
	id := recordRunWith(t, p, tenant, BuiltinEntry, "ana", threads.Thread{
		Visibility: threads.Private, Participants: participantsNamed("ana"),
	}, nil)
	req := runtime.Request{Tenant: tenant, RunID: id, Definition: native.Revision{
		Spec: native.Spec{Name: BuiltinEntry, Tools: []string{ToolWebSearch}},
	}}
	if !p.nativeSafe(req) {
		t.Fatal("a plain public-context run should permit native search")
	}
	for key, value := range map[string]string{
		metaMentioned: "helper", MetaPrivateLibraryContext: "true", MetaPersonalMemoryContext: "true",
	} {
		req.Meta = map[string]string{key: value}
		if p.nativeSafe(req) {
			t.Errorf("a run carrying %s must keep local search", key)
		}
	}
	req.Meta = nil
	flagged := req
	flagged.RunID = "private-context-flag"
	if err := p.ContextFlags.Mark(tenant, flagged.RunID); err != nil {
		t.Fatal(err)
	}
	if p.nativeSafe(flagged) {
		t.Fatal("a run with pinned private content must keep local search")
	}
	if err := p.MarkPrivateContext(tenant, id); err != nil {
		t.Fatal(err)
	}
	if p.nativeSafe(req) {
		t.Fatal("a run marked private must keep local search")
	}
}
