package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/lemito/Santa/go/internal/app"
	"github.com/lemito/Santa/go/internal/auth"
	"github.com/lemito/Santa/go/internal/engine"
	"github.com/lemito/Santa/go/internal/migrations"
	"github.com/lemito/Santa/go/internal/store"
)

func TestProductionHTTPPath(t *testing.T) {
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
	if _, err := db.ExecContext(ctx, `TRUNCATE TABLE "SantaGoSessions", "Assignments", "Draws", "Exclusions", "Participants", "Games", "AspNetUsers" CASCADE`); err != nil {
		t.Fatal(err)
	}

	sqlStore := &store.Store{DB: db}
	service := app.Service{
		Store:       store.AppStore{Store: sqlStore},
		Engine:      engine.Native{},
		Coordinator: &app.PublishCoordinator{},
	}
	templates, err := LoadTemplates("../../templates")
	if err != nil {
		t.Fatal(err)
	}
	authProvider := SQLAuth{
		Users: auth.UserStore{DB: db},
		Sessions: auth.Manager{
			Store:  auth.SQLSessionStore{DB: db},
			TTL:    8 * time.Hour,
			Secure: false,
		},
	}
	srv := &Server{
		Auth:         authProvider,
		Games:        AppAdapter{Service: service},
		Templates:    templates,
		Rate:         NewRateLimiter(1000, time.Minute),
		RatePolicy:   RatePolicy{Limit: 1000, Window: time.Minute},
		BodyLimit:    1 << 20,
		MaxInFlight:  32,
		PublicOrigin: "",
		DrawGate:     make(chan struct{}, 2),
	}
	httpServer := httptest.NewServer(srv.Handler())
	defer httpServer.Close()

	clients := make([]*http.Client, 4)
	emails := make([]string, 4)
	password := "Production-Test-Password42!"
	for i := range clients {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		clients[i] = &http.Client{Jar: jar}
		emails[i] = fmt.Sprintf("e2e-%s-%d@example.test", uuid.NewString(), i)
		registerE2E(t, clients[i], httpServer.URL, emails[i], fmt.Sprintf("Guest %d", i), password)
	}

	owner := clients[0]
	csrf := sessionCSRF(t, owner, httpServer.URL)
	status, body := jsonRequest(t, owner, httpServer.URL+"/api/games", http.MethodPost, csrf, map[string]string{"title": "E2E game"})
	if status != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", status, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	path := httpServer.URL + "/api/games/" + created.ID
	anonymousJar, _ := cookiejar.New(nil)
	anonymous := &http.Client{Jar: anonymousJar}
	status, _ = jsonRequest(t, anonymous, path, http.MethodGet, "", nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("anonymous game status=%d, want 401", status)
	}
	status, _ = jsonRequest(t, clients[3], path, http.MethodGet, "", nil)
	if status != http.StatusNotFound {
		t.Fatalf("outsider game status=%d, want 404", status)
	}
	status, _ = jsonRequest(t, owner, httpServer.URL+"/api/games", http.MethodPost, "wrong", map[string]string{"title": "bad"})
	if status != http.StatusForbidden {
		t.Fatalf("wrong csrf create status=%d, want 403", status)
	}
	csrf = sessionCSRF(t, owner, httpServer.URL)
	status, body = jsonRequest(t, owner, path+"/configuration", http.MethodPut, csrf, map[string]any{
		"version": 1, "emails": emails[:3], "exclusions": []any{},
	})
	if status != http.StatusOK {
		t.Fatalf("configure status=%d body=%s", status, body)
	}
	status, body = jsonRequest(t, owner, path+"/configuration", http.MethodGet, "", nil)
	if status != http.StatusOK || !strings.Contains(body, emails[0]) {
		t.Fatalf("configuration get status=%d body=%s", status, body)
	}
	status, _ = jsonRequest(t, clients[3], path+"/configuration", http.MethodGet, "", nil)
	if status != http.StatusForbidden {
		t.Fatalf("outsider configuration status=%d, want 403", status)
	}
	csrf = sessionCSRF(t, clients[1], httpServer.URL)
	status, _ = jsonRequest(t, clients[1], path+"/my-message", http.MethodPut, csrf, map[string]string{"message": "wish"})
	if status != http.StatusNoContent {
		t.Fatalf("my message status=%d", status)
	}
	status, body = jsonRequest(t, clients[1], path+"/my-message", http.MethodGet, "", nil)
	if status != http.StatusOK || !strings.Contains(body, "wish") {
		t.Fatalf("my message get status=%d body=%s", status, body)
	}
	csrf = sessionCSRF(t, owner, httpServer.URL)
	status, body = jsonRequest(t, owner, path+"/publish", http.MethodPost, csrf, map[string]any{
		"version": 2, "requestKey": uuid.NewString(),
	})
	if status != http.StatusOK {
		t.Fatalf("publish status=%d body=%s", status, body)
	}
	for i, client := range clients[:3] {
		status, body = jsonRequest(t, client, path+"/my-assignment", http.MethodGet, "", nil)
		if status != http.StatusOK {
			t.Fatalf("assignment[%d] status=%d body=%s", i, status, body)
		}
		var recipient Recipient
		if err := json.Unmarshal([]byte(body), &recipient); err != nil {
			t.Fatal(err)
		}
		if recipient.Email == emails[i] || recipient.Email == "" {
			t.Fatalf("invalid recipient[%d]=%q", i, recipient.Email)
		}
		csrf = sessionCSRF(t, client, httpServer.URL)
		status, body = jsonRequest(t, client, path+"/my-recipient-message", http.MethodPut, csrf, map[string]string{"message": "reply"})
		if status != http.StatusNoContent {
			t.Fatalf("recipient message[%d] status=%d body=%s", i, status, body)
		}
	}
	csrf = sessionCSRF(t, owner, httpServer.URL)
	status, body = jsonRequest(t, owner, path+"/close", http.MethodPost, csrf, nil)
	if status != http.StatusOK {
		t.Fatalf("close status=%d body=%s", status, body)
	}
	status, _ = jsonRequest(t, clients[1], path+"/my-assignment", http.MethodGet, "", nil)
	if status != http.StatusNotFound {
		t.Fatalf("closed assignment status=%d, want 404", status)
	}
}

func registerE2E(t *testing.T, client *http.Client, base, email, name, password string) {
	t.Helper()
	response, err := client.Get(base + "/register")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	form := url.Values{"email": {email}, "displayName": {name}, "password": {password}, "csrfToken": {preflightCookie(client, base)}}
	request, err := http.NewRequest(http.MethodPost, base+"/account/register", strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	result, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer result.Body.Close()
	if result.StatusCode != http.StatusSeeOther && result.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(result.Body)
		t.Fatalf("register status=%d body=%s", result.StatusCode, body)
	}
}

func sessionCSRF(t *testing.T, client *http.Client, base string) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, base+"/api/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var value struct {
		CSRF string `json:"csrfToken"`
	}
	if err := json.NewDecoder(response.Body).Decode(&value); err != nil {
		t.Fatal(err)
	}
	if value.CSRF == "" {
		t.Fatal("empty session csrf")
	}
	return value.CSRF
}

func preflightCookie(client *http.Client, base string) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return ""
	}
	for _, cookie := range client.Jar.Cookies(parsed) {
		if cookie.Name == preflightCSRFName {
			return cookie.Value
		}
	}
	return ""
}

func jsonRequest(t *testing.T, client *http.Client, target, method, csrf string, payload any) (int, string) {
	t.Helper()
	var body *strings.Reader
	if payload == nil {
		body = strings.NewReader("")
	} else {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(encoded))
	}
	request, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if csrf != "" {
		request.Header.Set("X-CSRF-Token", csrf)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(data)
}
