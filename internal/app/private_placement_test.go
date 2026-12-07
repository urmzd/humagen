package app

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

func TestPrivatePlacementPreservesMessagesAndAudience(t *testing.T) {
	ctx := context.Background()
	st := state.NewMemory()
	const tenant = "test"
	now := time.Now().UTC()
	directory, err := people.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	const owner = "person:ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if err := directory.BindOffline(ctx, tenant, "https://accounts.example.com", "verified-subject", owner); err != nil {
		t.Fatal(err)
	}
	places, err := projects.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	target, err := places.EnsurePersonal(tenant, owner, now)
	if err != nil {
		t.Fatal(err)
	}
	conversations, err := threads.Open(st)
	if err != nil {
		t.Fatal(err)
	}
	prototype := threads.Thread{Visibility: threads.Private, CreatedBy: owner, Channel: projects.General}
	private, first, err := conversations.Start(tenant, prototype, threads.Message{By: owner, Text: "Private text"}, now)
	if err != nil {
		t.Fatal(err)
	}
	group := prototype
	group.Participants = []threads.Participant{{Kind: threads.Person, Name: "another-reader"}}
	multi, err := conversations.Create(tenant, group, now)
	if err != nil {
		t.Fatal(err)
	}
	external := prototype
	external.Surface = &threads.Surface{Client: "other", Channel: "D123", TS: "1.2"}
	surface, err := conversations.Create(tenant, external, now)
	if err != nil {
		t.Fatal(err)
	}
	got, err := filePrivateThreads(ctx, st, tenant, owner, target.Name, now.Add(time.Minute))
	if err != nil || got != (privatePlacementCounts{console: 1, skipped: 2}) {
		t.Fatalf("placement = %+v, %v", got, err)
	}
	after, err := conversations.Get(tenant, private.ID)
	private.Project, private.Moves, private.Version = target.Name, private.Moves+1, private.Version+1
	if err != nil || !reflect.DeepEqual(after, private) {
		t.Fatalf("placement changed fields beyond project and move version: %+v, %v", after, err)
	}
	msgs, _, err := conversations.Messages(tenant, private.ID, "", 1)
	if err != nil || len(msgs) != 1 || !reflect.DeepEqual(msgs[0], first) {
		t.Fatalf("placement changed the message: %+v, %v", msgs, err)
	}
	for _, before := range []threads.Thread{multi, surface} {
		after, err := conversations.Get(tenant, before.ID)
		if err != nil || !reflect.DeepEqual(after, before) {
			t.Fatalf("placement changed an unsupported thread: %+v, %v", after, err)
		}
	}
	got, err = filePrivateThreads(ctx, st, tenant, owner, target.Name, now)
	if err != nil || got != (privatePlacementCounts{skipped: 2}) {
		t.Fatalf("second placement = %+v, %v", got, err)
	}
}
