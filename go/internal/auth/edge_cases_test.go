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

type recordingSessionStore struct {
	created   Session
	getErr    error
	createErr error
}

func (s *recordingSessionStore) CreateSession(_ context.Context, v Session) error {
	s.created = v
	return s.createErr
}
func (s *recordingSessionStore) GetSession(context.Context, string) (Session, error) {
	return s.created, s.getErr
}
func (s *recordingSessionStore) DeleteSession(context.Context, string) error         { return nil }
func (s *recordingSessionStore) DeleteUserSessions(context.Context, uuid.UUID) error { return nil }

func TestManagerNewPersistsHashedSessionAndReturnsTokens(t *testing.T) {
	store := &recordingSessionStore{}
	manager := Manager{Store: store, TTL: 10 * time.Minute}
	userID := uuid.New()
	session, token, csrf, err := manager.New(context.Background(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if session.UserID != userID || store.created.ID != session.ID {
		t.Fatalf("stored session mismatch: %#v", store.created)
	}
	if len(token) != 64 || len(csrf) != 64 || session.TokenHash != HashToken(mustDecode(t, token)) || session.CSRFHash != HashToken(mustDecode(t, csrf)) {
		t.Fatal("returned tokens were not hashed consistently")
	}
	if session.ExpiresAt.Before(time.Now().UTC().Add(9 * time.Minute)) {
		t.Fatalf("session expiry too early: %v", session.ExpiresAt)
	}
}

func TestManagerNewPropagatesStoreError(t *testing.T) {
	want := errors.New("insert failed")
	_, _, _, err := (Manager{Store: &recordingSessionStore{createErr: want}}).New(context.Background(), uuid.New())
	if !errors.Is(err, want) {
		t.Fatalf("error=%v, want %v", err, want)
	}
}

func TestCurrentCookieAndStoreErrorPaths(t *testing.T) {
	manager := Manager{Store: &recordingSessionStore{getErr: errors.New("lookup failed")}}
	withoutCookie := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, err := manager.Current(context.Background(), withoutCookie); err == nil {
		t.Fatal("missing cookie unexpectedly authenticated")
	}
	bad := httptest.NewRequest(http.MethodGet, "/", nil)
	bad.AddCookie(&http.Cookie{Name: "santa_go_session", Value: hex.EncodeToString([]byte("short"))})
	if _, err := manager.Current(context.Background(), bad); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("bad cookie error=%v", err)
	}
	validLengthButMalformed := httptest.NewRequest(http.MethodGet, "/", nil)
	validLengthButMalformed.AddCookie(&http.Cookie{Name: "santa_go_session", Value: "zz" + string(make([]byte, 62))})
	if _, err := manager.Current(context.Background(), validLengthButMalformed); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("malformed cookie error=%v", err)
	}
}

func TestCurrentPropagatesLookupErrorAndCheckCSRF(t *testing.T) {
	token := make([]byte, 32)
	for i := range token {
		token[i] = byte(i + 1)
	}
	store := &recordingSessionStore{created: Session{CSRFHash: HashToken(token)}, getErr: errors.New("database unavailable")}
	manager := Manager{Store: store}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "santa_go_session", Value: hex.EncodeToString(token)})
	if _, err := manager.Current(context.Background(), req); !errors.Is(err, store.getErr) {
		t.Fatalf("lookup error=%v", err)
	}
	if !manager.CheckCSRF(store.created, hex.EncodeToString(token)) || manager.CheckCSRF(store.created, "bad") || manager.CheckCSRF(store.created, hex.EncodeToString([]byte("wrong"))) {
		t.Fatal("CSRF validation accepted an invalid token")
	}
}

func TestSetCookieHonorsSecurityAndTTL(t *testing.T) {
	rr := httptest.NewRecorder()
	(Manager{Secure: true, TTL: 15 * time.Minute}).SetCookie(rr, "token")
	cookies := rr.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "santa_go_session" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].MaxAge != 900 {
		t.Fatalf("cookie=%#v", cookies)
	}
}

func TestUserStoreCreateValidation(t *testing.T) {
	store := UserStore{}
	cases := []struct{ name, email, display, password string }{
		{"short password", "a@example.test", "A", "short"},
		{"long password", "a@example.test", "A", string(make([]byte, 257))},
		{"empty name", "a@example.test", "", "long enough password"},
		{"long name", "a@example.test", string(make([]byte, 101)), "long enough password"},
		{"empty email", "", "A", "long enough password"},
		{"long email", string(make([]byte, 257)), "A", "long enough password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := store.Create(context.Background(), tc.email, tc.display, tc.password); err == nil {
				t.Fatal("invalid user input was accepted")
			}
		})
	}
}

func TestVerifyIdentityRejectsMalformedEncodings(t *testing.T) {
	for _, encoded := range []string{"", "not base64", "AQ==", "AAAAAAAAAAAAAAAAAAAAAA=="} {
		if VerifyIdentityV3(encoded, "password") {
			t.Errorf("accepted malformed hash %q", encoded)
		}
	}
}

func mustDecode(t *testing.T, value string) []byte {
	t.Helper()
	decoded, err := hex.DecodeString(value)
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}
