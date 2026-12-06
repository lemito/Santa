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
