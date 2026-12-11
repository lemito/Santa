package migrations

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func isolatedMigrationDB(t *testing.T, ctx context.Context) *sql.DB {
	t.Helper()
	connection := os.Getenv("SANTA_TEST_DB")
	if connection == "" {
		t.Skip("SANTA_TEST_DB is not set")
	}
	cfg, err := pgx.ParseConfig(connection)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { admin.Close() })
	schema := "gift_graph_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestRunIsRepeatableAndDetectsChecksumDrift(t *testing.T) {
	ctx := context.Background()
	db := isolatedMigrationDB(t, ctx)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "0000_probe.sql"), []byte(`CREATE TABLE "SantaGoMigrationProbe" ("Id" integer PRIMARY KEY);`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001_probe_row.sql"), []byte(`INSERT INTO "SantaGoMigrationProbe" ("Id") VALUES (1);`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, db, dir); err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "SantaGoMigrationProbe"`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("probe rows=%d, want 1", count)
	}
	if err := os.WriteFile(filepath.Join(dir, "0001_probe_row.sql"), []byte(`INSERT INTO "SantaGoMigrationProbe" ("Id") VALUES (2);`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Run(ctx, db, dir); err == nil {
		t.Fatal("checksum drift was accepted")
	}
}
