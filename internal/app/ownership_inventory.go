package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/urmzd/humagen/internal/runschema"
	"github.com/urmzd/humagen/pkg/state"
)

type ownershipCount struct {
	store   string
	records int64
	matches int64
}

func inventoryOwnership(ctx context.Context, args []string, out io.Writer, getenv func(string) string) error {
	fs := flag.NewFlagSet("migrate ownership-inventory", flag.ContinueOnError)
	fs.SetOutput(out)
	tenant := fs.String("tenant", "", "the tenant to inventory on the restored database")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(*tenant) == "" || fs.NArg() != 0 {
		return errors.New("ownership inventory requires -tenant NAME")
	}
	dsn := strings.TrimSpace(getenv(postgresURLEnv))
	if dsn == "" {
		return fmt.Errorf("ownership inventory requires $%s", postgresURLEnv)
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// Connection parser errors may include the credential-bearing URL.
		return fmt.Errorf("ownership inventory: invalid $%s", postgresURLEnv)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return fmt.Errorf("ownership inventory: open database: %w", err)
	}
	defer pool.Close()
	counts, err := countOwnershipReferences(ctx, pool, *tenant)
	if err != nil {
		return err
	}
	table := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "STORE\tRECORDS\tTAILSCALE REFERENCES")
	for _, count := range counts {
		fmt.Fprintf(table, "%s\t%d\t%d\n", count.store, count.records, count.matches)
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Candidate references include historical text. Encoded keys and encrypted values may require store-specific inspection.")
	return err
}

func countOwnershipReferences(ctx context.Context, pool *pgxpool.Pool, tenant string) ([]ownershipCount, error) {
	const legacy = "tailscale:"
	var counts []ownershipCount
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	}, func(tx pgx.Tx) error {
		for _, source := range []struct{ table, prefix string }{
			{"warp_state", "legacy-state/"},
			{state.TableName, "state/"},
		} {
			installed, err := ownershipTablePresent(ctx, tx, source.table)
			if err != nil {
				return err
			}
			if !installed {
				continue
			}
			table := pgx.Identifier{source.table}.Sanitize()
			rows, err := tx.Query(ctx, `SELECT $3::text || namespace, count(*), count(*) FILTER (
				WHERE strpos(key, $2) > 0 OR position(convert_to($2, 'UTF8') IN value) > 0
			) FROM `+table+` WHERE tenant = $1 GROUP BY namespace ORDER BY namespace`, tenant, legacy, source.prefix)
			if err != nil {
				return fmt.Errorf("inventory %s: %w", source.table, err)
			}
			batch, err := pgx.CollectRows(rows, scanOwnershipCount)
			if err != nil {
				return err
			}
			counts = append(counts, batch...)
		}
		if len(counts) == 0 {
			return errors.New("ownership inventory found no state for this tenant")
		}

		// A restore can precede the orchestration table rename. Read both
		// eras when present and scope records through their accepted run.
		for _, tables := range [][2]string{
			{"fiber_runs", "fiber_run_records"},
			{runschema.RunsTable, runschema.RecordsTable},
		} {
			installed, err := ownershipTablePresent(ctx, tx, tables[0])
			if err != nil {
				return err
			}
			if !installed {
				continue
			}
			runTable := pgx.Identifier{tables[0]}.Sanitize()
			recordTable := pgx.Identifier{tables[1]}.Sanitize()
			// The Humagen SDK stores Input and Output as JSON-encoded byte slices.
			// The accepted trigger in Input is the tenant authority for both rows.
			sql := `WITH inputs AS (
				SELECT run_id, envelope, decode(envelope->>'Input', 'base64') AS input
				FROM ` + runTable + `
			), tenant_runs AS (
				SELECT run_id, envelope, input FROM inputs
				WHERE convert_from(input, 'UTF8')::jsonb #>> '{trigger,tenant}' = $1
			), marker AS (
				SELECT convert_to($2, 'UTF8') AS bytes
			)
			SELECT $3::text, count(*), count(*) FILTER (
				WHERE strpos(envelope::text, $2) > 0 OR position(bytes IN input) > 0
					OR position(bytes IN decode(envelope->>'Output', 'base64')) > 0
			) FROM tenant_runs CROSS JOIN marker
			UNION ALL
			SELECT $4::text, count(*), count(*) FILTER (
				WHERE strpos(record.envelope::text, $2) > 0
					OR position(bytes IN decode(record.envelope->>'Output', 'base64')) > 0
			) FROM ` + recordTable + ` record JOIN tenant_runs USING (run_id) CROSS JOIN marker`
			rows, err := tx.Query(ctx, sql, tenant, legacy, tables[0], tables[1])
			if err != nil {
				return fmt.Errorf("inventory %s: %w", tables[0], err)
			}
			ledger, err := pgx.CollectRows(rows, scanOwnershipCount)
			if err != nil {
				return err
			}
			counts = append(counts, ledger...)
		}
		return nil
	})
	return counts, err
}

func ownershipTablePresent(ctx context.Context, tx pgx.Tx, table string) (bool, error) {
	var installed bool
	err := tx.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", table).Scan(&installed)
	return installed, err
}

func scanOwnershipCount(row pgx.CollectableRow) (ownershipCount, error) {
	var count ownershipCount
	err := row.Scan(&count.store, &count.records, &count.matches)
	return count, err
}
