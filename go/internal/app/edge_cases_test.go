package app

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lemito/Santa/go/internal/engine"
)

type delegationStore struct {
	fakeStore
	calls []string
	err   error
}

func (s *delegationStore) record(name string) { s.calls = append(s.calls, name) }
func (s *delegationStore) Create(context.Context, uuid.UUID, string) (uuid.UUID, error) {
	s.record("Create")
	return uuid.Nil, s.err
}
func (s *delegationStore) List(context.Context, uuid.UUID) ([]GameView, error) {
	s.record("List")
	return nil, s.err
}
func (s *delegationStore) Get(context.Context, uuid.UUID, uuid.UUID) (GameView, error) {
	s.record("Get")
	return GameView{}, s.err
}
func (s *delegationStore) Configuration(context.Context, uuid.UUID, uuid.UUID) (ConfigurationView, error) {
	s.record("Configuration")
	return ConfigurationView{}, s.err
}
func (s *delegationStore) Configure(context.Context, uuid.UUID, uuid.UUID, ConfigurationInput) error {
	s.record("Configure")
	return s.err
}
func (s *delegationStore) GiftGraph(context.Context, uuid.UUID, uuid.UUID) (GiftCycles, error) {
	return nil, nil
}
func (s *delegationStore) Close(context.Context, uuid.UUID, uuid.UUID, GiftGraphVisibility) error {
	s.record("Close")
	return s.err
}
func (s *delegationStore) MyAssignment(context.Context, uuid.UUID, uuid.UUID) (RecipientView, error) {
	s.record("MyAssignment")
	return RecipientView{}, s.err
}
func (s *delegationStore) MyMessage(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	s.record("MyMessage")
	return MessageView{}, s.err
}
func (s *delegationStore) SetMessage(context.Context, uuid.UUID, uuid.UUID, string) error {
	s.record("SetMessage")
	return s.err
}
func (s *delegationStore) MyRecipientMessage(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	s.record("MyRecipientMessage")
	return MessageView{}, s.err
}
func (s *delegationStore) SetRecipientMessage(context.Context, uuid.UUID, uuid.UUID, string) error {
	s.record("SetRecipientMessage")
	return s.err
}
func (s *delegationStore) MessageFromSanta(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	s.record("MessageFromSanta")
	return MessageView{}, s.err
}

func TestServiceDelegatesAllStoreOperations(t *testing.T) {
	want := errors.New("store failure")
	store := &delegationStore{err: want}
	svc := Service{Store: store}
	ctx, actor, game := context.Background(), uuid.New(), uuid.New()
	if _, err := svc.Create(ctx, actor, "title"); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.List(ctx, actor); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.Configuration(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := svc.Configure(ctx, actor, game, ConfigurationInput{Version: 4}); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := svc.Close(ctx, actor, game, ""); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.MyAssignment(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.MyMessage(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := svc.SetMessage(ctx, actor, game, "hello"); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.MyRecipientMessage(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err := svc.SetRecipientMessage(ctx, actor, game, "hello"); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if _, err := svc.MessageFromSanta(ctx, actor, game); !errors.Is(err, want) {
		t.Fatal(err)
	}
	wantCalls := []string{"Create", "List", "Get", "Configuration", "Configure", "Close", "MyAssignment", "MyMessage", "SetMessage", "MyRecipientMessage", "SetRecipientMessage", "MessageFromSanta"}
	if len(store.calls) != len(wantCalls) {
		t.Fatalf("calls=%v", store.calls)
	}
	for i := range wantCalls {
		if store.calls[i] != wantCalls[i] {
			t.Fatalf("calls=%v", store.calls)
		}
	}
}

func TestPublishRejectsMissingRequestKeyBeforeDependencies(t *testing.T) {
	store := &fakeStore{snap: &Snapshot{Input: engine.Input{Participants: []uuid.UUID{uuid.New(), uuid.New()}}}}
	if err := (Service{Store: store}).Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{}); err == nil {
		t.Fatal("missing request key was accepted")
	}
}

func TestPublishPropagatesCaptureAndEngineErrors(t *testing.T) {
	captureErr := errors.New("capture failed")
	store := &errorStore{fakeStore: fakeStore{snap: nil}, captureErr: captureErr}
	if err := (Service{Store: store, Engine: fakeEngine{}}).Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{RequestKey: uuid.New()}); !errors.Is(err, captureErr) {
		t.Fatalf("capture error=%v", err)
	}

	engineErr := errors.New("engine failed")
	store = &errorStore{fakeStore: fakeStore{snap: &Snapshot{Input: engine.Input{Participants: []uuid.UUID{uuid.New(), uuid.New()}}}}, captureErr: nil}
	if err := (Service{Store: store, Engine: errorEngine{err: engineErr}}).Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{RequestKey: uuid.New()}); !errors.Is(err, engineErr) {
		t.Fatalf("engine error=%v", err)
	}
}

type errorStore struct {
	fakeStore
	captureErr error
}

func (s *errorStore) Capture(context.Context, uuid.UUID, uuid.UUID, PublishInput) (*Snapshot, error) {
	return s.snap, s.captureErr
}

type errorEngine struct{ err error }

func (e errorEngine) Draw(context.Context, engine.Input) (engine.Result, error) {
	return engine.Result{}, e.err
}

func TestPublishCoordinatorCancellationCleansUpLock(t *testing.T) {
	c := &PublishCoordinator{}
	game := uuid.New()
	release, err := c.Acquire(context.Background(), game)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Acquire(ctx, game); !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v", err)
	}
	release()
	if _, err := c.Acquire(context.Background(), game); err != nil {
		t.Fatal(err)
	}
}

func TestStatusErrorMapping(t *testing.T) {
	cases := []struct {
		status engine.Status
		want   error
	}{
		{engine.Unsatisfiable, ErrUnsatisfiable}, {engine.SearchLimitExceeded, ErrSearchLimit},
		{engine.ResourceLimitExceeded, ErrResourceLimit}, {engine.InvalidInput, ErrValidation},
		{engine.Cancelled, ErrCancelled}, {engine.InternalError, ErrInternal},
	}
	for _, tc := range cases {
		got := statusError(tc.status)
		if !errors.Is(got, tc.want) {
			t.Errorf("status %v error=%v, want %v", tc.status, got, tc.want)
		}
	}
}
