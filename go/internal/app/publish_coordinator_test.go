package app

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPublishCoordinatorSerializesSameGame(t *testing.T) {
	coordinator := &PublishCoordinator{}
	gameID := uuid.New()
	first, err := coordinator.Acquire(context.Background(), gameID)
	if err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		close(started)
		release, acquireErr := coordinator.Acquire(context.Background(), gameID)
		if acquireErr != nil {
			return
		}
		release()
		close(finished)
	}()
	<-started
	select {
	case <-finished:
		t.Fatal("same-game publish was not serialized")
	case <-time.After(20 * time.Millisecond):
	}
	first()
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("waiting publish did not proceed after release")
	}
}

func TestPublishCoordinatorAllowsDifferentGames(t *testing.T) {
	coordinator := &PublishCoordinator{}
	first, err := coordinator.Acquire(context.Background(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	defer first()
	second, err := coordinator.Acquire(context.Background(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	second()
}
