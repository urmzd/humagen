package platform

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/urmzd/humagen-sdk/agent/projectcontext"
	"github.com/urmzd/humagen-sdk/orchestration/runtime"
	"github.com/urmzd/humagen-sdk/orchestration/turn"
	"github.com/urmzd/humagen/internal/repoguidance"
	"github.com/urmzd/humagen/internal/wire"
	"github.com/urmzd/humagen/pkg/blob"
	"github.com/urmzd/humagen/pkg/runs"
)

func TestPinnedRepositorySkillProvidesOnlyItsVerifiedSnapshot(t *testing.T) {
	ctx := t.Context()
	const source = ".agents/skills/review/SKILL.md"
	manifest, err := projectcontext.Discover(ctx, fstest.MapFS{
		source:                           {Data: []byte("---\nname: review\ndescription: Review this project\nallowed-tools: file_read shell\n---\nRead the relevant code.\n")},
		".agents/skills/review/guide.md": {Data: []byte("Sample guide.\n")},
		".claude/commands/manual.md":     {Data: []byte("Manual command.\n")},
	}, projectcontext.Origin{Repository: "github.com/acme/repo", Ref: strings.Repeat("1", 40), Reader: "github-tree"})
	if err != nil {
		t.Fatal(err)
	}
	p := &Platform{Blobs: blob.NewMemory(), Runs: runs.NewIndex()}
	pin, err := repoguidance.Save(ctx, p.Blobs, dirName("tenant-a"), manifest)
	if err != nil {
		t.Fatal(err)
	}
	offers := repositorySkillOffers(manifest)
	if len(offers) != 1 || offers[0].Name != "repo:review" {
		t.Fatalf("offered skills = %+v", offers)
	}
	record := repoSkillPin{Manifest: pin, Path: source, Hash: offers[0].Hash}
	if _, err := p.repositorySkill(ctx, "tenant-b", "repo:review", record); err == nil {
		t.Fatal("another tenant could read a repository skill")
	}
	if _, err := p.repositorySkill(ctx, "tenant-a", "repo:other", record); err == nil {
		t.Fatal("a pinned skill loaded under a different name")
	}
	guidance, err := (wire.RepositoryGuidance{Pin: pin, Skills: true}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	tag := wire.NewEvent(wire.Raise{ID: "parent", Tenant: "tenant-a", Agent: "agent", Text: "Review.", Origin: runs.OriginAPI,
		Context: map[string]string{wire.MetaRepositoryGuidance: guidance}})
	if err := p.Runs.Record("parent", tag, 1); err != nil {
		t.Fatal(err)
	}
	req := runtime.Request{Tenant: "tenant-a", RunID: "parent", Repository: &turn.RepositoryContext{Digest: pin.Digest, Skills: offers}}
	req.Definition.Spec.Tools = []string{ToolLoadSkill, "file_read", "github_comment"}
	s, err := p.pinRepositorySkill(ctx, req, "repo:review")
	if err != nil {
		t.Fatal(err)
	}
	if s.Instructions != "Read the relevant code.\n" {
		t.Fatalf("the skill reads %q", s.Instructions)
	}
	pkg, err := p.pinnedPackage("tenant-a", s)
	if err != nil {
		t.Fatal(err)
	}
	data, _, err := pkg.ReadResource("guide.md", maxSkillFileRead)
	if err != nil || string(data) != "Sample guide.\n" {
		t.Fatalf("supporting file = %q, %v", data, err)
	}

	raw, err := json.Marshal([]pinnedSkill{s})
	if err != nil {
		t.Fatal(err)
	}
	const ask = "Review the change."
	loaded, err := p.withRepositorySkill(runtime.Request{Tenant: "tenant-a", Text: ask, Meta: map[string]string{runs.MetaSkills: string(raw)}})
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Text != ask || loaded.Repository == nil || len(loaded.Repository.Instructions) != 1 ||
		loaded.Repository.Instructions[0].Text != "Read the relevant code.\n" {
		t.Fatalf("repository skill did not reach the untrusted context layer: %+v", loaded.Repository)
	}

	// One a session goes on with is found by name at the commit its run is
	// pinned to, and a run at a commit without it goes on without it.
	carried, ok := carriedRepositorySkill(tag, sessionSkill{Name: "repo:review"})
	if !ok || carried.Repository.Path != "" || carried.Instructions != "" {
		t.Fatalf("carried = %+v, %v", carried, ok)
	}
	gone, ok := carriedRepositorySkill(tag, sessionSkill{Name: "repo:gone"})
	if !ok {
		t.Fatal("a run with the repository's guidance carried no skill of it")
	}
	carried.Carried, gone.Carried = true, true
	if raw, err = json.Marshal([]pinnedSkill{carried, gone}); err != nil {
		t.Fatal(err)
	}
	next, err := p.withRepositorySkill(runtime.Request{Tenant: "tenant-a", Text: ask, Meta: map[string]string{runs.MetaSkills: string(raw)}})
	if err != nil {
		t.Fatal(err)
	}
	told, err := pinnedSkillsOf(next.Meta)
	if err != nil || len(told) != 1 || told[0].Name != "repo:review" || len(told[0].Resources) != 1 || len(next.Repository.Instructions) != 1 {
		t.Fatalf("the turn goes on with %+v, %v", told, err)
	}
	// One asked for in this turn is never dropped quietly.
	gone.Carried, gone.Repository.Path, gone.Repository.Hash = false, ".agents/skills/gone/SKILL.md", "0"
	if raw, err = json.Marshal([]pinnedSkill{gone}); err != nil {
		t.Fatal(err)
	}
	if _, err := p.withRepositorySkill(runtime.Request{Tenant: "tenant-a", Text: ask, Meta: map[string]string{runs.MetaSkills: string(raw)}}); err == nil {
		t.Fatal("a turn asked for a skill the repository does not have, and was not told")
	}
}
