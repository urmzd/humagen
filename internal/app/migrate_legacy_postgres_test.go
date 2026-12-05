package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/urmzd/humagen/pkg/state/statetest"
)

func TestLegacyPostgresTablesPreserveRelationsAndRows(t *testing.T) {
	ctx := t.Context()
	pool := statetest.Pool(t)
	oids := make(map[string]uint32, len(legacyPostgresTables))
	for _, table := range legacyPostgresTables {
		old := pgx.Identifier{table.from}.Sanitize()
		if _, err := pool.Exec(ctx, "CREATE TABLE "+old+" (id integer PRIMARY KEY); INSERT INTO "+old+" VALUES (1)"); err != nil {
			t.Fatal(err)
		}
		var oid uint32
		if err := pool.QueryRow(ctx, "SELECT to_regclass($1)::oid", table.from).Scan(&oid); err != nil {
			t.Fatal(err)
		}
		oids[table.from] = oid
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE fiber_run_records ADD FOREIGN KEY (id) REFERENCES fiber_runs (id)"); err != nil {
		t.Fatal(err)
	}
	preview, err := renameLegacyPostgresTables(ctx, pool, false)
	if err != nil || !slices.Equal(preview, legacyPostgresTables) {
		t.Fatalf("preview = %v, %v", preview, err)
	}
	applied, err := renameLegacyPostgresTables(ctx, pool, true)
	if err != nil || !slices.Equal(applied, preview) {
		t.Fatalf("apply = %v, %v", applied, err)
	}
	for _, table := range applied {
		var oid uint32
		var id int
		query := "SELECT to_regclass($1)::oid, id FROM " + pgx.Identifier{table.to}.Sanitize()
		if err := pool.QueryRow(ctx, query, table.to).Scan(&oid, &id); err != nil {
			t.Fatal(err)
		}
		if id != 1 || oid != oids[table.from] {
			t.Fatalf("%s lost its original relation or row", table.to)
		}
	}
	if _, err := pool.Exec(ctx, "INSERT INTO orchestration_run_records VALUES (2)"); err == nil {
		t.Fatal("rename lost the run record foreign key")
	}
	again, err := renameLegacyPostgresTables(ctx, pool, true)
	if err != nil || len(again) != 0 {
		t.Fatalf("repeat apply = %v, %v", again, err)
	}
}

func TestLegacyPostgresTablesRefuseCollisionWithoutRenamingState(t *testing.T) {
	ctx := t.Context()
	pool := statetest.Pool(t)
	if _, err := pool.Exec(ctx, `
		CREATE TABLE warp_state (id integer);
		CREATE TABLE fiber_sink_state (id integer);
		CREATE TABLE orchestration_sink_state (id integer);
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := renameLegacyPostgresTables(ctx, pool, true); err == nil || !strings.Contains(err.Error(), "both fiber_sink_state and orchestration_sink_state exist") {
		t.Fatalf("apply with collision = %v", err)
	}
	var before, after bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('warp_state') IS NOT NULL, to_regclass('humagen_state') IS NOT NULL").Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	if !before || after {
		t.Fatal("the failed migration changed the state table")
	}
}
