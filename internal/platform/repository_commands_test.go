package platform

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/urmzd/humagen-sdk/agent/projectcontext"
	"github.com/urmzd/humagen-sdk/orchestration/event"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/operations"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestOnlyAPersonCanInvokeAPinnedRepositoryCommand(t *testing.T) {
	ctx := t.Context()
	const body = "Read files for review.\n"
	manifest, err := projectcontext.Discover(ctx, fstest.MapFS{
		".claude/commands/read.md":          {Data: []byte("---\nallowed-tools: file_read shell\n---\n" + body)},
		".agents/skills/other/SKILL.md":     {Data: []byte("---\nname: other\ndescription: Another skill\n---\nSkill body.\n")},
		".claude/commands/other-command.md": {Data: []byte("Separate command body.")},
	}, projectcontext.Origin{Repository: "github.com/acme/repo", Ref: strings.Repeat("1", 40), Reader: "github-tree"})
	if err != nil {
		t.Fatal(err)
	}
	p := &Platform{Blobs: blob.NewMemory()}
	pin, err := repoguidance.Save(ctx, p.Blobs, dirName("t"), manifest)
	if err != nil {
		t.Fatal(err)
	}
	tag := func(text string, actor event.Actor, skills bool) event.Envelope {
		t.Helper()
		guidance, err := (wire.RepositoryGuidance{Pin: pin, Skills: skills}).Encode()
		if err != nil {
			t.Fatal(err)
		}
		return wire.NewEvent(wire.Raise{ID: "run", Tenant: "t", Agent: "agent", Actor: actor, Text: text, Origin: runs.OriginAPI,
			Context: map[string]string{wire.MetaRepositoryGuidance: guidance, operations.MetaTools: `["file_read"]`}})
	}
	person := event.Actor{User: "account"}
	tests := []struct {
		name  string
		text  string
		actor event.Actor
		on    bool
		fail  bool
	}{
		{"bot", "$repo:read", event.Actor{User: "bot", Bot: true}, true, false},
		{"example", "`$repo:read`", person, true, false},
		{"unqualified", "$read", person, true, false},
		{"disabled", "$repo:read", person, false, true},
		{"model-only", "$repo:other", person, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			commands, err := p.invokedRepositorySkills(ctx, tag(tc.text, tc.actor, tc.on))
			if (err != nil) != tc.fail || len(commands) != 0 {
				t.Fatalf("got %v, %v", commands, err)
			}
		})
	}
	root := tag("/repo:read", person, true)
	commands, err := p.invokedRepositorySkills(ctx, root)
	if err != nil || len(commands) != 1 || !commands[0].Repository.Person {
		t.Fatalf("pin of /repo:read = %v, %v", commands, err)
	}
	root = tag("$repo:read", person, true)
	commands, err = p.invokedRepositorySkills(ctx, root)
	if err != nil || len(commands) != 1 || !commands[0].Repository.Person {
		t.Fatalf("pin = %v, %v", commands, err)
	}
	if err := pinInvokedRepositorySkills(&root, commands); err != nil {
		t.Fatal(err)
	}
	meta := wire.Meta(root)
	if meta[operations.MetaTools] != `["file_read"]` {
		t.Fatalf("the command widened the run's tools: %s", meta[operations.MetaTools])
	}
	var pinned []pinnedSkill
	if err := json.Unmarshal([]byte(meta[runs.MetaSkills]), &pinned); err != nil ||
		len(pinned) != 1 || pinned[0].Instructions != "" {
		t.Fatalf("pin stored anything beyond the command's reference: %+v, %v", pinned, err)
	}
	req, err := p.withRepositorySkill(runtime.Request{Tenant: "t", Text: wire.TextOf(root), Meta: meta})
	if err != nil || req.Repository == nil || len(req.Repository.Instructions) != 1 ||
		req.Repository.Instructions[0].Text != body {
		t.Fatalf("command did not become untrusted context: %+v, %v", req.Repository, err)
	}
}
