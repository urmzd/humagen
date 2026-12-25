package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/internal/wire"
)

// migrateBuiltinNames is humagenctl migrate builtin-names.
func migrateBuiltinNames(ctx context.Context, args []string, out io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("migrate builtin-names", flag.ContinueOnError)
	fs.SetOutput(out)
	stateKind := addStateFlags(fs, getenv)
	tenant := fs.String("tenant", "", "the one tenant to migrate. Empty is every tenant")
	apply := fs.Bool("apply", false, "write the changes. Without it nothing is written")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("migrate builtin-names: unexpected %q", fs.Arg(0))
	}
	kind := strings.TrimSpace(*stateKind.kind)
	if kind == "" || kind == "memory" {
		return fmt.Errorf("migrate builtin-names: %w: -state is memory, which starts empty; set $%s and -state postgres to read the database", errNothingToMigrate, postgresURLEnv)
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	backends, release, _, err := openState(ctx, stateKind, getenv, log)
	if err != nil {
		return err
	}
	defer release()
	return builtinNamesWith(ctx, backends, storeName(kind, getenv), *tenant, *apply, out)
}

// builtinNamesWith opens the platform on backends, as a server opens it but
// never runs it, and renames each tenant's built-in agents.
func builtinNamesWith(ctx context.Context, backends platform.Backends, store, tenant string, apply bool, out io.Writer) error {
	dir, err := os.MkdirTemp("", "humagen-migrate-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	quiet := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
	p, err := platform.New(platform.Config{Backends: backends, Log: quiet, Workspace: dir})
	if err != nil {
		return err
	}
	defer func() { _ = p.Close() }()
	// Read from the agents, not the runs: a workspace that has run nothing
	// yet has agents to rename too.
	catalog, ok := p.Agents.(*wire.Agents)
	if !ok {
		return errors.New("migrate builtin-names: this store keeps its agents elsewhere")
	}
	tenants, err := catalog.Tenants(ctx)
	if err != nil {
		return err
	}
	if tenant != "" {
		tenants = slices.DeleteFunc(tenants, func(t string) bool { return t != tenant })
	}
	if len(tenants) == 0 {
		where := "no tenant has an agent"
		if tenant != "" {
			where = "tenant " + tenant + " has no agent"
		}
		return fmt.Errorf("%w: %s on %s; check $%s and -tenant", errNothingToMigrate, where, store, postgresURLEnv)
	}
	mode := "dry run: nothing is written; run again with -apply to write"
	if apply {
		mode = "applied"
	}
	fmt.Fprintf(out, "humagenctl migrate builtin-names (%s)\nstore: %s\ntenants: %s\n", mode, store, strings.Join(tenants, ", "))
	total := 0
	for _, t := range tenants {
		rep, err := p.RenameBuiltins(ctx, t, apply)
		if err != nil {
			return fmt.Errorf("tenant %s: %w; run the same command again before starting a server", t, err)
		}
		printBuiltinNames(out, rep, apply)
		total += rep.Changes()
	}
	verb := "would write"
	if apply {
		verb = "wrote"
	}
	fmt.Fprintf(out, "\n%s %s in %s\n", verb, counted(total, "change"), counted(len(tenants), "tenant"))
	return nil
}

func counted(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func printBuiltinNames(out io.Writer, rep platform.BuiltinRenames, applied bool) {
	fmt.Fprintf(out, "\ntenant %s\n", rep.Tenant)
	becomes := "becomes"
	if applied {
		becomes = "is now"
	}
	for _, a := range rep.Agents {
		fmt.Fprintf(out, "  @%s %s @%s, with its %s\n", a.Former, becomes, a.Current, counted(a.Revisions, "revision"))
	}
	for _, s := range rep.Settings {
		fmt.Fprintf(out, "  %s: %d\n", s.What, s.Records)
	}
	for _, a := range rep.Left {
		fmt.Fprintf(out, "  LEFT @%s: %s\n", a.Former, a.Why)
	}
	if rep.Changes() == 0 && len(rep.Left) == 0 {
		fmt.Fprintln(out, "  nothing to rename")
	}
	if len(rep.Callers) > 0 {
		fmt.Fprintf(out, "  Still calling an agent by its former name, which works: @%s. Choose the new name when you next edit them.\n", strings.Join(rep.Callers, ", @"))
	}
}
