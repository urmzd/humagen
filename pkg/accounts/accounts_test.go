package accounts_test

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/urmzd/humagen/pkg/accounts"
	"github.com/urmzd/humagen/pkg/state"
)

func account(surface, id, subject string) accounts.Account {
	return accounts.Account{Surface: surface, ID: id, Login: "login-" + id, Subject: subject, At: time.Unix(1, 0).UTC()}
}

func TestOnePersonPerSurfaceUser(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	if _, err := s.Link("t", account(accounts.GitHub, "42", "ada")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link("t", account(accounts.GitHub, "42", "bob")); !errors.Is(err, accounts.ErrClaimed) {
		t.Fatalf("second claim: %v", err)
	}
	got, err := s.Get("t", accounts.GitHub, "", "42")
	if err != nil || got.Subject != "ada" {
		t.Fatalf("claim moved: %+v %v", got, err)
	}
	// The same user again refreshes the login.
	again := account(accounts.GitHub, "42", "ada")
	again.Login = "renamed"
	if _, err := s.Link("t", again); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Of("t", accounts.GitHub, "ada"); got.Login != "renamed" {
		t.Fatalf("login not refreshed: %+v", got)
	}
	// The same id on another surface is another user.
	slack := account(accounts.Slack, "U42", "bob")
	slack.Team = "T1"
	if _, err := s.Link("t", slack); err != nil {
		t.Fatal(err)
	}
}

func TestUnlinkFreesTheClaim(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	if _, err := s.Link("t", account(accounts.GitHub, "42", "ada")); err != nil {
		t.Fatal(err)
	}
	if err := s.Unlink("t", accounts.GitHub, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Of("t", accounts.GitHub, "ada"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("still linked: %v", err)
	}
	if _, err := s.Link("t", account(accounts.GitHub, "42", "bob")); err != nil {
		t.Fatalf("freed claim refused: %v", err)
	}
	if err := s.Unlink("t", accounts.GitHub, "nobody"); err != nil {
		t.Fatalf("unlinking nothing: %v", err)
	}
}

func TestRelinkingAnotherUserDropsTheFirst(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	if _, err := s.Link("t", account(accounts.GitHub, "1", "ada")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link("t", account(accounts.GitHub, "2", "ada")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("t", accounts.GitHub, "", "1"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("old account kept: %v", err)
	}
	if got, _ := s.Of("t", accounts.GitHub, "ada"); got.ID != "2" {
		t.Fatalf("person points at %q", got.ID)
	}
	list, err := s.List("t", accounts.GitHub, "", 10)
	if err != nil || len(list) != 1 || list[0].ID != "2" {
		t.Fatalf("list: %+v %v", list, err)
	}
}

func TestTenantsAreApart(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	if _, err := s.Link("t1", account(accounts.GitHub, "42", "ada")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("t2", accounts.GitHub, "", "42"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("another tenant read it: %v", err)
	}
	if _, err := s.Link("t2", account(accounts.GitHub, "42", "bob")); err != nil {
		t.Fatalf("another tenant's claim blocked this one: %v", err)
	}
	if list, _ := s.List("t2", accounts.GitHub, "", 10); len(list) != 1 || list[0].Subject != "bob" {
		t.Fatalf("t2 list: %+v", list)
	}
}

func TestConcurrentClaimsOneWins(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Link("t", account(accounts.GitHub, "42", string(rune('a'+i))))
		}()
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, accounts.ErrClaimed):
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("%d claims won", won)
	}
}

func TestInvalidAccounts(t *testing.T) {
	s := accounts.Open(nil)
	for _, a := range []accounts.Account{
		account("gitlab", "1", "ada"),
		account(accounts.GitHub, "", "ada"),
		account(accounts.GitHub, "a/b", "ada"),
		account(accounts.GitHub, "1", ""),
	} {
		if _, err := s.Link("t", a); !errors.Is(err, accounts.ErrInvalid) {
			t.Fatalf("%+v: %v", a, err)
		}
	}
}

// A Slack user is keyed by user and team: an Enterprise Grid user keeps one id
// across teams, and linking in a second team leaves the first team's link.
func TestSlackAccountsAreKeyedByTeam(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	in := func(team, id, subject string) accounts.Account {
		a := account(accounts.Slack, id, subject)
		a.Team = team
		return a
	}
	if _, err := s.Link("t", in("T1", "W1", "ana")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Link("t", in("T2", "W1", "ana")); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Get("t", accounts.Slack, "T1", "W1"); err != nil || got.Subject != "ana" {
		t.Fatalf("the first team's link moved: %+v %v", got, err)
	}
	if mine, _ := s.Mine("t", accounts.Slack, "ana"); len(mine) != 2 {
		t.Fatalf("ana's Slack accounts: %+v", mine)
	}
	// Another person in another team is another claim.
	if _, err := s.Link("t", in("T3", "W1", "bob")); err != nil {
		t.Fatalf("a third team: %v", err)
	}
	if _, err := s.Link("t", in("T1", "W1", "bob")); !errors.Is(err, accounts.ErrClaimed) {
		t.Fatalf("a claim in ana's team: %v", err)
	}
	if list, _ := s.List("t", accounts.Slack, "T1", 10); len(list) != 1 || list[0].Subject != "ana" {
		t.Fatalf("T1's list: %+v", list)
	}
	if _, err := s.Link("t", in("", "W1", "ana")); !errors.Is(err, accounts.ErrInvalid) {
		t.Fatalf("a Slack account without a team: %v", err)
	}
	if err := s.Unlink("t", accounts.Slack, "ana"); err != nil {
		t.Fatal(err)
	}
	if mine, _ := s.Mine("t", accounts.Slack, "ana"); len(mine) != 0 {
		t.Fatalf("ana still has %+v", mine)
	}
	if got, _ := s.Get("t", accounts.Slack, "T3", "W1"); got.Subject != "bob" {
		t.Fatalf("bob's link went with ana's: %+v", got)
	}
}

func TestRemoveUnlinksWhoeverLinkedIt(t *testing.T) {
	s := accounts.Open(state.NewMemory())
	if _, err := s.Link("t", account(accounts.GitHub, "42", "ana")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remove("t2", accounts.GitHub, "", "42"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("another tenant removed it: %v", err)
	}
	got, err := s.Remove("t", accounts.GitHub, "", "42")
	if err != nil || got.Subject != "ana" {
		t.Fatalf("removed %+v %v", got, err)
	}
	if _, err := s.Of("t", accounts.GitHub, "ana"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("ana still points at it: %v", err)
	}
	if _, err := s.Remove("t", accounts.GitHub, "", "42"); !errors.Is(err, accounts.ErrNotFound) {
		t.Fatalf("removed twice: %v", err)
	}
	if _, err := s.Link("t", account(accounts.GitHub, "42", "bob")); err != nil {
		t.Fatalf("claim after removal: %v", err)
	}
}

// Disconnecting removes every account a person linked on a surface, however
// many Slack teams they linked one in.
func TestUnlinkRemovesEveryAccountAPersonLinked(t *testing.T) {
	s := accounts.Open(nil)
	const teams = 2*accounts.MaxPerPerson + 3
	for i := range teams {
		team := fmt.Sprintf("T%03d", i)
		if _, err := s.Link("t", accounts.Account{Surface: accounts.Slack, ID: "U0ANA", Team: team, Login: "Ana", Subject: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Unlink("t", accounts.Slack, "ana"); err != nil {
		t.Fatal(err)
	}
	if mine, err := s.Mine("t", accounts.Slack, "ana"); err != nil || len(mine) != 0 {
		t.Fatalf("still linked: %d %v", len(mine), err)
	}
	for i := range teams {
		if _, err := s.Get("t", accounts.Slack, fmt.Sprintf("T%03d", i), "U0ANA"); !errors.Is(err, accounts.ErrNotFound) {
			t.Fatalf("team %d is still linked: %v", i, err)
		}
	}
}

// Page walks a team's links a page at a time, past the cursor the page
// before gave, and refuses a cursor outside the surface and team.
func TestPageWalksEveryLink(t *testing.T) {
	s := accounts.Open(nil)
	for i := range 5 {
		id := "U0" + string(rune('A'+i))
		if _, err := s.Link("t", accounts.Account{Surface: accounts.Slack, ID: id, Team: "T1", Login: id, Subject: "p" + id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Link("t", accounts.Account{Surface: accounts.Slack, ID: "U0Z", Team: "T2", Login: "z", Subject: "pz"}); err != nil {
		t.Fatal(err)
	}
	var seen []string
	after := ""
	for range 10 {
		page, next, err := s.Page("t", accounts.Slack, "T1", 2, after)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page {
			seen = append(seen, a.ID)
		}
		if next == "" || len(page) < 2 {
			break
		}
		after = next
	}
	if strings.Join(seen, ",") != "U0A,U0B,U0C,U0D,U0E" {
		t.Fatalf("paged %v, want the team's five", seen)
	}
	if _, _, err := s.Page("t", accounts.Slack, "T1", 2, "a/slack/T2/U0Z"); err == nil {
		t.Fatal("a cursor from another team was taken")
	}
}
