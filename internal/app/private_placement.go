package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/clients"
	"github.com/urmzd/humagen/pkg/people"
	"github.com/urmzd/humagen/pkg/projects"
	"github.com/urmzd/humagen/pkg/state"
	"github.com/urmzd/humagen/pkg/threads"
)

func migratePrivatePlacement(ctx context.Context, args []string, out io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("migrate private-placement", flag.ContinueOnError)
	fs.SetOutput(out)
	tenant := fs.String("tenant", "", "tenant containing the conversations")
	owner := fs.String("owner", "", "verified human owner")
	project := fs.String("project", "", "existing personal project of the owner")
	apply := fs.Bool("apply", false, "commit after all application and durable writers are stopped")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *tenant == "" || !people.ValidPersonID(*owner) || !projects.ValidName(*project) || fs.NArg() != 0 {
		return errors.New("private-placement requires -tenant NAME -owner ID -project NAME")
	}
	dsn := strings.TrimSpace(getenv(postgresURLEnv))
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil || dsn == "" {
		return fmt.Errorf("private-placement requires a valid $%s", postgresURLEnv)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return errors.New("could not open the private placement database")
	}
	defer pool.Close()

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '5s'"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "LOCK TABLE humagen_state, orchestration_runs, orchestration_run_queue IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return fmt.Errorf("lock the migration stores: %w", err)
	}
	var busy bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM orchestration_run_queue WHERE ready_at IS NOT NULL OR lease_until IS NOT NULL)
		OR EXISTS (SELECT FROM orchestration_runs WHERE status NOT IN ('succeeded', 'failed', 'canceled', 'cancelled'))`).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return errors.New("private placement requires an empty run queue and no active runs")
	}
	check, err := filePrivateThreads(ctx, state.InPostgresTransaction(tx), *tenant, *owner, *project, time.Now().UTC())
	if err != nil {
		return err
	}
	if *apply {
		err = tx.Commit(ctx)
	} else {
		err = tx.Rollback(ctx)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Console: %d\nSlack direct: %d\nLeft unfiled: %d\n", check.console, check.direct, check.skipped)
	if *apply {
		fmt.Fprintln(out, "Private placement committed.")
	} else {
		fmt.Fprintln(out, "Private placement verified and rolled back.")
	}
	return nil
}

type privatePlacementCounts struct{ console, direct, skipped int }

func filePrivateThreads(ctx context.Context, st state.Store, tenant, owner, destination string, at time.Time) (privatePlacementCounts, error) {
	var counts privatePlacementCounts
	directory, err := people.Open(st)
	if err != nil {
		return counts, err
	}
	if err := directory.RequireActive(ctx, tenant, owner); err != nil {
		return counts, errors.New("the personal project owner must be active in this tenant")
	}
	places, err := projects.Open(st)
	if err != nil {
		return counts, err
	}
	project, err := places.Get(tenant, destination)
	if err != nil {
		return counts, err
	}
	if project.Archived || project.PersonalOwner != owner || !slices.Equal(project.Members, []projects.Entry{{Who: owner, Role: projects.Owner}}) {
		return counts, errors.New("the destination must be the verified owner's personal project")
	}
	general, err := places.Channel(tenant, destination, projects.General)
	if err != nil {
		return counts, err
	}
	if general.Archived || general.Slack != nil {
		return counts, errors.New("the destination requires an active general channel without a surface binding")
	}
	conversations, err := threads.Open(st)
	if err != nil {
		return counts, err
	}
	hosts, err := clients.Open(st)
	if err != nil {
		return counts, err
	}
	audiences := state.NewTable[platform.SessionAudience](st, "session-audiences")
	all, err := conversations.Records(tenant, func(threads.Thread) bool { return true })
	if err != nil {
		return counts, err
	}
	hasChildren := make(map[string]bool)
	for _, th := range all {
		if th.Session != nil && threads.SessionParent(th.Session.Parent) {
			hasChildren[th.Session.Parent] = true
		}
	}
	for _, th := range all {
		if th.Project != projects.Root || th.Visibility != threads.Private || th.CreatedBy != owner {
			continue
		}
		if hasChildren[th.ID] || th.Archive != nil || th.ReadOnly {
			counts.skipped++
			continue
		}
		if th.Surface != nil {
			ok, err := privatePlacementDirect(tenant, owner, th, hosts, audiences)
			if err != nil {
				return counts, err
			}
			if !ok {
				counts.skipped++
				continue
			}
		} else if th.Session != nil && !strings.HasPrefix(th.Session.Parent, "console://") {
			counts.skipped++
			continue
		}
		moved, err := conversations.PlacePrivateOffline(tenant, th.ID, owner, destination, at)
		if err != nil {
			return counts, err
		}
		switch {
		case !moved:
			counts.skipped++
		case th.Surface == nil:
			counts.console++
		default:
			counts.direct++
		}
	}
	return counts, nil
}

func privatePlacementDirect(tenant, owner string, th threads.Thread, hosts *clients.Memory, audiences *state.Table[platform.SessionAudience]) (bool, error) {
	if th.Session == nil || !strings.HasPrefix(th.Surface.Channel, "D") ||
		!strings.HasPrefix(th.Session.Parent, "slack://") {
		return false, nil
	}
	host, err := hosts.Get(tenant, th.Surface.Client)
	if errors.Is(err, clients.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if host.Surface != clients.Slack || !host.Enabled || host.Slack == nil ||
		th.Session.Parent != "slack://"+host.Identity.Team+"/"+th.Surface.Channel+"/"+th.Surface.TS {
		return false, nil
	}
	knownOwner := false
	for _, subject := range host.Slack.People {
		if subject == owner {
			knownOwner = true
			break
		}
	}
	if !knownOwner {
		return false, nil
	}
	item, err := audiences.Lookup(tenant, th.ID)
	if errors.Is(err, state.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	aud := item.Value
	return aud.Kind == "direct" && aud.Unmapped == 0 && slices.Equal(aud.Members, []string{owner}), nil
}
