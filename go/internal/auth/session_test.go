package auth

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

type testSessionStore struct {
	session Session
	err     error
}

func (s *testSessionStore) CreateSession(context.Context, Session) error { return nil }
func (s *testSessionStore) GetSession(context.Context, string) (Session, error) {
	return s.session, s.err
}
func (s *testSessionStore) DeleteSession(context.Context, string) error         { return nil }
func (s *testSessionStore) DeleteUserSessions(context.Context, uuid.UUID) error { return nil }

func TestCurrentRejectsMalformedCookieAsAnonymousInput(t *testing.T) {
	manager := Manager{Store: &testSessionStore{}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "santa_go_session", Value: "not-a-token"})
	_, err := manager.Current(context.Background(), req)
	if !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("error=%v, want ErrInvalidSession", err)
	}
}

func TestCurrentRejectsExpiredSession(t *testing.T) {
	token := make([]byte, 32)
	for i := range token {
		token[i] = byte(i + 1)
	}
	store := &testSessionStore{session: Session{ID: uuid.New(), UserID: uuid.New(), TokenHash: HashToken(token), ExpiresAt: time.Now().UTC().Add(-time.Minute)}}
	manager := Manager{Store: store}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "santa_go_session", Value: hex.EncodeToString(token)})
	_, err := manager.Current(context.Background(), req)
	if !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("error=%v, want ErrSessionExpired", err)
	}
}

func TestManagerCreatesAndValidatesSession(t *testing.T) {
	store := &testSessionStore{}
	manager := Manager{Store: store, TTL: time.Hour}
	created, token, csrf, err := manager.New(context.Background(), uuid.New())
	if err != nil || created.TokenHash == "" || token == "" || csrf == "" {
		t.Fatalf("new session: session=%+v token=%q csrf=%q err=%v", created, token, csrf, err)
	}
	store.session = created
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "santa_go_session", Value: token})
	current, err := manager.Current(context.Background(), req)
	if err != nil || current.ID != created.ID {
		t.Fatalf("current=%+v err=%v", current, err)
	}
	if !manager.CheckCSRF(created, csrf) || manager.CheckCSRF(created, "wrong") {
		t.Fatal("CSRF validation mismatch")
	}
	w := httptest.NewRecorder()
	manager.SetCookie(w, token)
	if len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].HttpOnly != true {
		t.Fatal("session cookie was not HttpOnly")
	}
}
