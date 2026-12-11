package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/lemito/Santa/go/internal/app"
	"github.com/lemito/Santa/go/internal/migrations"
)

func TestCreateGameValidatesTitleBeforeDatabase(t *testing.T) {
	s := &Store{}
	for _, title := range []string{"", "   ", string(make([]byte, 151))} {
		if _, err := s.CreateGame(context.Background(), uuid.New(), title); err == nil {
			t.Errorf("title %q was accepted", title)
		}
	}
}

func TestInputValidationErrorsAreTyped(t *testing.T) {
	s := &Store{}
	if _, err := s.CreateGame(context.Background(), uuid.New(), ""); !errors.Is(err, ErrValidation) {
		t.Fatalf("CreateGame error=%v, want ErrValidation", err)
	}
	if err := s.Configure(context.Background(), uuid.New(), uuid.New(), 1, []string{"one@example.test"}, nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("Configure error=%v, want ErrValidation", err)
	}
	longMessage := strings.Repeat("x", 5001)
	if err := s.SetMessage(context.Background(), uuid.New(), uuid.New(), longMessage); !errors.Is(err, ErrValidation) {
		t.Fatalf("SetMessage error=%v, want ErrValidation", err)
	}
	if err := s.SetRecipientMessage(context.Background(), uuid.New(), uuid.New(), longMessage); !errors.Is(err, ErrValidation) {
		t.Fatalf("SetRecipientMessage error=%v, want ErrValidation", err)
	}
}

func TestPostgresConstraintsAndLifecycle(t *testing.T) {
	connection := os.Getenv("SANTA_TEST_DB")
	if connection == "" {
		t.Skip("SANTA_TEST_DB is not set")
	}
	db, err := sql.Open("pgx", connection)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Run(ctx, db, "../../migrations"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `TRUNCATE TABLE "Assignments", "Draws", "Exclusions", "Participants", "Games", "AspNetUsers" CASCADE`); err != nil {
		t.Fatal(err)
	}
	owner, receiver := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{owner, receiver} {
		email := id.String() + "@example.test"
		if _, err := db.ExecContext(ctx, `INSERT INTO "AspNetUsers" ("Id","Email","NormalizedEmail","DisplayName","EmailConfirmed","PhoneNumberConfirmed","TwoFactorEnabled","LockoutEnabled","AccessFailedCount") VALUES ($1,$2,$3,$4,false,false,false,true,0)`, id, email, strings.ToUpper(email), id.String()); err != nil {
			t.Fatal(err)
		}
	}
	s := &Store{DB: db}
	game, err := s.CreateGame(ctx, owner, "constraints")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Configure(ctx, owner, game, 1, []string{owner.String() + "@example.test", receiver.String() + "@example.test"}, nil); err != nil {
		t.Fatal(err)
	}
	snapshot, err := s.Capture(ctx, owner, game, 2, uuid.New())
	if err != nil || snapshot == nil {
		t.Fatalf("capture: %v", err)
	}
	assignments := map[uuid.UUID]uuid.UUID{owner: receiver, receiver: owner}
	if err := s.Commit(ctx, owner, snapshot, 2, uuid.New(), assignments); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Capture(ctx, owner, game, 2, uuid.New()); !errors.Is(err, ErrConflict) {
		t.Fatalf("second request error=%v, want conflict", err)
	}
	firstRelease, err := s.AcquirePublishLock(ctx, game)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	go func() {
		close(started)
		secondRelease, lockErr := s.AcquirePublishLock(ctx, game)
		if lockErr == nil {
			secondRelease()
		}
		once.Do(func() { close(finished) })
	}()
	<-started
	select {
	case <-finished:
		t.Fatal("distributed publish lock did not block the second holder")
	case <-time.After(20 * time.Millisecond):
	}
	firstRelease()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("distributed publish lock did not release")
	}
	testGiftGraphClose(t, ctx, s, game, owner, receiver)
}

func testGiftGraphClose(t *testing.T, ctx context.Context, s *Store, game, owner, receiver uuid.UUID) {
	t.Helper()
	for _, fault := range []struct {
		name, table, event, effect, want string
	}{
		{"insert fails", "GameGiftGraphs", "BEFORE INSERT", "RAISE EXCEPTION 'injected failure';", "injected failure"},
		{"insert is skipped", "GameGiftGraphs", "BEFORE INSERT", "RETURN NULL;", sql.ErrNoRows.Error()},
		{"update fails", "Games", "BEFORE UPDATE", "RAISE EXCEPTION 'injected failure';", "injected failure"},
		{"update is skipped", "Games", "BEFORE UPDATE", "RETURN NULL;", sql.ErrNoRows.Error()},
		{"commit fails", "Games", "AFTER UPDATE", "RAISE EXCEPTION 'injected failure';", "injected failure"},
	} {
		t.Run(fault.name, func(t *testing.T) {
			trigger := "CREATE TRIGGER"
			deferral := ""
			if fault.event == "AFTER UPDATE" {
				trigger = "CREATE CONSTRAINT TRIGGER"
				deferral = "DEFERRABLE INITIALLY DEFERRED"
			}
			_, err := s.DB.ExecContext(ctx, fmt.Sprintf(`
				CREATE FUNCTION fail_close() RETURNS trigger LANGUAGE plpgsql
				AS $$ BEGIN %s END; $$;
				%s fail_close %s ON "%s" %s
				FOR EACH ROW EXECUTE FUNCTION fail_close()`, fault.effect, trigger, fault.event, fault.table, deferral))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if _, err := s.DB.ExecContext(ctx, fmt.Sprintf(`DROP TRIGGER fail_close ON "%s"; DROP FUNCTION fail_close()`, fault.table)); err != nil {
					t.Error(err)
				}
			})
			if err := s.Close(ctx, owner, game, app.GiftGraphParticipants); err == nil || !strings.Contains(err.Error(), fault.want) {
				t.Fatalf("close error = %v, want %s", err, fault.want)
			}
			view, err := s.GetGame(ctx, owner, game)
			if err != nil || view.State != string(app.Published) {
				t.Fatalf("after rollback, game=%+v err=%v", view, err)
			}
			var count int
			if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM "GameGiftGraphs" WHERE "GameId"=$1`, game).Scan(&count); err != nil || count != 0 {
				t.Fatalf("after rollback, graphs=%d err=%v", count, err)
			}
		})
	}

	type result struct {
		visibility app.GiftGraphVisibility
		err        error
	}
	started := make(chan struct{})
	results := make(chan result, 2)
	for _, visibility := range []app.GiftGraphVisibility{app.GiftGraphOwner, app.GiftGraphParticipants} {
		go func(visibility app.GiftGraphVisibility) {
			<-started
			results <- result{visibility, s.Close(ctx, owner, game, visibility)}
		}(visibility)
	}
	close(started)
	var winner app.GiftGraphVisibility
	for range 2 {
		res := <-results
		if res.err == nil && winner == "" {
			winner = res.visibility
		} else if !errors.Is(res.err, ErrConflict) {
			t.Fatalf("unexpected concurrent result: %+v", res)
		}
	}
	var visibility app.GiftGraphVisibility
	var snapshot string
	if err := s.DB.QueryRowContext(ctx, `SELECT "Visibility","Snapshot" FROM "GameGiftGraphs" WHERE "GameId"=$1`, game).Scan(&visibility, &snapshot); err != nil ||
		winner == "" || visibility != winner {
		t.Fatalf("stored visibility=%s winner=%s err=%v", visibility, winner, err)
	}
	if graph, err := s.GiftGraph(ctx, owner, game); err != nil || len(graph) != 1 || len(graph[0]) != 2 {
		t.Fatalf("owner graph=%+v err=%v", graph, err)
	}
	if graph, err := s.GiftGraph(ctx, receiver, game); err != nil || (len(graph) != 0) != (winner == app.GiftGraphParticipants) {
		t.Fatalf("participant graph=%+v err=%v for visibility=%s", graph, err, winner)
	}
	var after string
	if err := s.Close(ctx, owner, game, app.GiftGraphOwner); !errors.Is(err, ErrConflict) {
		t.Fatalf("repeat close error = %v, want conflict", err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT "Snapshot" FROM "GameGiftGraphs" WHERE "GameId"=$1`, game).Scan(&after); err != nil || after != snapshot {
		t.Fatalf("snapshot changed on repeat close: %v", err)
	}
}
