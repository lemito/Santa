package app

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/lemito/Santa/go/internal/engine"
	"testing"
)

type fakeStore struct {
	snap      *Snapshot
	committed map[uuid.UUID]uuid.UUID
	err       error
}

func (f *fakeStore) Create(context.Context, uuid.UUID, string) (uuid.UUID, error) {
	return uuid.New(), f.err
}
func (f *fakeStore) List(context.Context, uuid.UUID) ([]GameView, error) { return nil, f.err }
func (f *fakeStore) Get(context.Context, uuid.UUID, uuid.UUID) (GameView, error) {
	return GameView{}, f.err
}
func (f *fakeStore) Configuration(context.Context, uuid.UUID, uuid.UUID) (ConfigurationView, error) {
	return ConfigurationView{}, f.err
}
func (f *fakeStore) Configure(context.Context, uuid.UUID, uuid.UUID, ConfigurationInput) error {
	return f.err
}
func (f *fakeStore) Capture(context.Context, uuid.UUID, uuid.UUID, PublishInput) (*Snapshot, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.snap, nil
}
func (f *fakeStore) Commit(_ context.Context, _ uuid.UUID, _ PublishInput, _ Snapshot, assignments map[uuid.UUID]uuid.UUID) error {
	if f.err != nil {
		return f.err
	}
	f.committed = assignments
	return nil
}
func (f *fakeStore) GiftGraph(context.Context, uuid.UUID, uuid.UUID) (GiftCycles, error) {
	return nil, nil
}
func (f *fakeStore) Close(context.Context, uuid.UUID, uuid.UUID, GiftGraphVisibility) error {
	return f.err
}
func (f *fakeStore) MyAssignment(context.Context, uuid.UUID, uuid.UUID) (RecipientView, error) {
	return RecipientView{}, f.err
}
func (f *fakeStore) MyMessage(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	return MessageView{}, f.err
}
func (f *fakeStore) SetMessage(context.Context, uuid.UUID, uuid.UUID, string) error { return f.err }
func (f *fakeStore) MyRecipientMessage(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	return MessageView{}, f.err
}
func (f *fakeStore) SetRecipientMessage(context.Context, uuid.UUID, uuid.UUID, string) error {
	return f.err
}
func (f *fakeStore) MessageFromSanta(context.Context, uuid.UUID, uuid.UUID) (MessageView, error) {
	return MessageView{}, f.err
}

type fakeEngine struct{ result engine.Result }

func (f fakeEngine) Draw(context.Context, engine.Input) (engine.Result, error) { return f.result, nil }

func TestPublishRejectsInvalidEngineResult(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	in := engine.Input{Participants: []uuid.UUID{a, b, c}}
	st := &fakeStore{snap: &Snapshot{GameID: uuid.New(), Version: 1, Input: in}}
	svc := Service{Store: st, Engine: fakeEngine{result: engine.Result{Status: engine.Success, Assignments: map[uuid.UUID]uuid.UUID{a: b, b: a, c: c}}}}
	if err := svc.Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{Version: 1, RequestKey: uuid.New()}); err != ErrInvalidEngineResult {
		t.Fatalf("got %v", err)
	}
}

func TestPublishCommitsValidResult(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	in := engine.Input{Participants: []uuid.UUID{a, b, c}}
	st := &fakeStore{snap: &Snapshot{GameID: uuid.New(), Version: 1, Input: in}}
	result := map[uuid.UUID]uuid.UUID{a: b, b: c, c: a}
	svc := Service{Store: st, Engine: fakeEngine{result: engine.Result{Status: engine.Success, Assignments: result}}}
	if err := svc.Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{Version: 1, RequestKey: uuid.New()}); err != nil {
		t.Fatal(err)
	}
}

func TestPublishMapsEngineStatuses(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	input := engine.Input{Participants: []uuid.UUID{a, b}}
	for _, status := range []engine.Status{engine.Unsatisfiable, engine.SearchLimitExceeded, engine.ResourceLimitExceeded, engine.InvalidInput, engine.Cancelled, engine.InternalError} {
		st := &fakeStore{snap: &Snapshot{GameID: uuid.New(), Version: 1, Input: input}}
		err := (Service{Store: st, Engine: fakeEngine{result: engine.Result{Status: status}}}).Publish(context.Background(), uuid.New(), uuid.New(), PublishInput{Version: 1, RequestKey: uuid.New()})
		if err == nil {
			t.Errorf("status %v returned nil", status)
		}
		if st.committed != nil {
			t.Errorf("status %v committed an assignment", status)
		}
	}
}

func TestServiceDelegatesStoreOperations(t *testing.T) {
	errWant := errors.New("store failure")
	st := &fakeStore{err: errWant}
	svc := Service{Store: st}
	ctx, actor, game := context.Background(), uuid.New(), uuid.New()
	if _, err := svc.Create(ctx, actor, "title"); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.List(ctx, actor); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.Configuration(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
	if err := svc.Configure(ctx, actor, game, ConfigurationInput{}); err != errWant {
		t.Fatal(err)
	}
	if err := svc.Close(ctx, actor, game, ""); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.MyAssignment(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.MyMessage(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
	if err := svc.SetMessage(ctx, actor, game, "x"); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.MyRecipientMessage(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
	if err := svc.SetRecipientMessage(ctx, actor, game, "x"); err != errWant {
		t.Fatal(err)
	}
	if _, err := svc.MessageFromSanta(ctx, actor, game); err != errWant {
		t.Fatal(err)
	}
}
