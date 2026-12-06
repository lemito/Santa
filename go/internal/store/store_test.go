package store

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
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
}
