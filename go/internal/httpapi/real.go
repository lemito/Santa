package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/lemito/Santa/go/internal/auth"
)

// SQLAuth bridges the PostgreSQL Identity/session ports to the HTTP contract.
type SQLAuth struct {
	Users    auth.UserStore
	Sessions auth.Manager
}

func (a SQLAuth) SecureCookies() bool { return a.Sessions.Secure }

func (a SQLAuth) Session(r *http.Request) (*Session, error) {
	s, err := a.Sessions.Current(r.Context(), r)
	if err != nil {
		if errors.Is(err, http.ErrNoCookie) || errors.Is(err, auth.ErrSessionExpired) || errors.Is(err, auth.ErrInvalidSession) || errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, ErrAuthUnavailable
	}
	u, err := a.Users.ByID(r.Context(), s.UserID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, ErrAuthUnavailable
	}
	csrf := ""
	if c, e := r.Cookie("santa_go_csrf"); e == nil {
		csrf = c.Value
	}
	return &Session{User: &User{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName}, CSRF: csrf}, nil
}
func (a SQLAuth) Register(ctx context.Context, email, password, display string) error {
	_, err := a.Users.Create(ctx, email, display, password)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrConflict
		}
	}
	return err
}
func (a SQLAuth) Login(ctx context.Context, email, password string) (*User, error) {
	u, err := a.Users.ByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			_ = dummyPasswordCheck(password)
			return nil, ErrUnauthorized
		}
		return nil, ErrAuthUnavailable
	}
	ok, err := a.Users.CheckPassword(ctx, u, password)
	if err != nil {
		if errors.Is(err, auth.ErrLockedOut) {
			return nil, ErrUnauthorized
		}
		return nil, ErrAuthUnavailable
	}
	if !ok {
		return nil, ErrUnauthorized
	}
	return &User{ID: u.ID.String(), Email: u.Email, DisplayName: u.DisplayName}, nil
}

var dummyHash struct {
	sync.Once
	value string
}

func dummyPasswordCheck(password string) bool {
	dummyHash.Do(func() { dummyHash.value, _ = auth.HashIdentityV3("santa-dummy-password") })
	return auth.VerifyIdentityV3(dummyHash.value, password)
}
func (a SQLAuth) Logout(ctx context.Context, r *http.Request) error {
	s, err := a.Sessions.Current(ctx, r)
	if err != nil {
		return nil
	}
	return a.Sessions.Store.DeleteSession(ctx, s.TokenHash)
}
func (a SQLAuth) ValidateCSRF(r *http.Request) error {
	s, err := a.Sessions.Current(r.Context(), r)
	if err != nil {
		return err
	}
	token := r.Header.Get("X-CSRF-Token")
	if token == "" {
		token = r.FormValue("csrfToken")
	}
	if !a.Sessions.CheckCSRF(s, token) {
		return ErrForbidden
	}
	return nil
}

func (a SQLAuth) StartSession(ctx context.Context, w http.ResponseWriter, u *User) error {
	id, err := uuid.Parse(u.ID)
	if err != nil {
		return err
	}
	_, token, csrf, err := a.Sessions.New(ctx, id)
	if err != nil {
		return err
	}
	a.Sessions.SetCookie(w, token)
	http.SetCookie(w, &http.Cookie{Name: "santa_go_csrf", Value: csrf, Path: "/", Secure: a.Sessions.Secure, SameSite: http.SameSiteStrictMode, MaxAge: int(a.Sessions.TTL.Seconds())})
	return nil
}

func (a SQLAuth) RotateSession(ctx context.Context, w http.ResponseWriter, _ *http.Request, u *User) error {
	id, err := uuid.Parse(u.ID)
	if err != nil {
		return err
	}
	if err := a.Sessions.Store.DeleteUserSessions(ctx, id); err != nil {
		return err
	}
	return a.StartSession(ctx, w, u)
}
