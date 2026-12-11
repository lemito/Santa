package migrations

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestUpgradeGiftGraphFrom0002(t *testing.T) {
	ctx := context.Background()
	db := isolatedMigrationDB(t, ctx)

	dir := t.TempDir()
	for _, name := range []string{"0000_core.sql", "0001_go_sessions.sql", "0002_budget_draw_audit.sql"} {
		data, err := os.ReadFile(filepath.Join("../../migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Run(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO "AspNetUsers" ("Id","DisplayName","Email") VALUES
			('00000000-0000-0000-0000-000000000001','One','one@example.test'),
			('00000000-0000-0000-0000-000000000002','Two','two@example.test');
		INSERT INTO "Games" ("Id","OwnerId","Title","State","Version","BudgetMinor") VALUES
			('00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000001','Existing','Published',2,100);
		INSERT INTO "Participants" ("GameId","AccountId","SantaMessage")
			SELECT '00000000-0000-0000-0000-000000000003',"Id",'message' FROM "AspNetUsers";
		INSERT INTO "Draws" ("GameId","Version","RequestKey","EngineVersion","ParticipantCount") VALUES
			('00000000-0000-0000-0000-000000000003',2,'00000000-0000-0000-0000-000000000004','previous',2);
		INSERT INTO "Assignments" ("GameId","GiverId","ReceiverId","RecipientMessage")
			SELECT a."GameId",a."AccountId",b."AccountId",'reply' FROM "Participants" a
			JOIN "Participants" b ON b."AccountId"<>a."AccountId";`); err != nil {
		t.Fatal(err)
	}

	tables := []string{"AspNetUsers", "Games", "Participants", "Exclusions", "Draws", "Assignments", "SantaGoSessions"}
	rows := func(table string) string {
		t.Helper()
		var result string
		if err := db.QueryRowContext(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(t) ORDER BY to_jsonb(t)),'[]'::jsonb) FROM "`+table+`" t`).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := make(map[string]string, len(tables))
	for _, table := range tables {
		before[table] = rows(table)
	}
	start := make(chan struct{})
	done := make(chan error, 2)
	for range 2 {
		go func() {
			<-start
			done <- Run(ctx, db, "../../migrations")
		}()
	}
	close(start)
	for range 2 {
		if err := <-done; err != nil {
			t.Errorf("concurrent migration: %v", err)
		}
	}
	if t.Failed() {
		return
	}
	if err := Run(ctx, db, "../../migrations"); err != nil {
		t.Fatalf("repeat migration: %v", err)
	}
	for _, table := range tables {
		if rows(table) != before[table] {
			t.Errorf("migration changed existing rows in %s", table)
		}
	}
	if got := rows("GameGiftGraphs"); got != "[]" {
		t.Fatalf("migration added graph rows: %s", got)
	}
}
