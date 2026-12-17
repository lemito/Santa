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
		name := fmt.Sprintf("Guest %d", i)
		if i == 1 {
			name = "My private email: secret-name@example.test"
		}
		registerE2E(t, clients[i], httpServer.URL, emails[i], name, password)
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
	page := httpServer.URL + "/games/" + created.ID
	checkGiftPage(t, owner, page, http.StatusOK, false)
	checkGiftPage(t, clients[1], page, http.StatusOK, false)

	// A failed close must neither disclose results nor create a snapshot.
	// Store.Close intentionally returns the same conflict for a non-owner,
	// nonexistent game, or wrong state; the denial must leave storage untouched.
	for _, attempt := range []struct {
		name   string
		client *http.Client
		csrf   string
		want   int
	}{
		{"participant", clients[1], sessionCSRF(t, clients[1], httpServer.URL), http.StatusConflict},
		{"outsider", clients[3], sessionCSRF(t, clients[3], httpServer.URL), http.StatusConflict},
		{"anonymous", anonymous, "", http.StatusUnauthorized},
		{"owner without csrf", owner, "", http.StatusForbidden},
	} {
		status, _ := jsonRequest(t, attempt.client, path+"/close", http.MethodPost, attempt.csrf, map[string]string{"visibility": "participants"})
		if status != attempt.want {
			t.Fatalf("%s close status=%d, want %d", attempt.name, status, attempt.want)
		}
		var state string
		var snapshots int
		if err := db.QueryRowContext(ctx, `SELECT "State", (SELECT count(*) FROM "GameGiftGraphs" WHERE "GameId"=$1) FROM "Games" WHERE "Id"=$1`, created.ID).Scan(&state, &snapshots); err != nil {
			t.Fatal(err)
		}
		if state != "Published" || snapshots != 0 {
			t.Fatalf("%s changed state=%s snapshots=%d", attempt.name, state, snapshots)
		}
		checkGiftPage(t, owner, page, http.StatusOK, false)
	}
	csrf = sessionCSRF(t, owner, httpServer.URL)
	status, body = jsonRequest(t, owner, path+"/close", http.MethodPost, csrf, map[string]string{"visibility": "public"})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid visibility status=%d body=%s", status, body)
	}
	status, body = jsonRequest(t, owner, path+"/close", http.MethodPost, csrf, nil)
	if status != http.StatusOK {
		t.Fatalf("close status=%d body=%s", status, body)
	}
	status, _ = jsonRequest(t, clients[1], path+"/my-assignment", http.MethodGet, "", nil)
	if status != http.StatusNotFound {
		t.Fatalf("closed assignment status=%d, want 404", status)
	}
	checkGiftPage(t, owner, page, http.StatusOK, true)
	checkGiftPage(t, clients[1], page, http.StatusOK, false)
	checkGiftPage(t, clients[3], page, http.StatusNotFound, false)
	checkGiftPage(t, anonymous, page, http.StatusSeeOther, false)
	status, body = jsonRequest(t, owner, path, http.MethodGet, "", nil)
	if status != http.StatusOK || strings.Contains(body, "Guest") || strings.Contains(body, "cycles") {
		t.Fatalf("game JSON unexpectedly contains graph data: status=%d body=%s", status, body)
	}

	// Simulate a closed game carried over from before migration 0003.
	legacy := uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO "Games" ("Id","OwnerId","Title","State","Version")
		SELECT $1,"OwnerId",'Legacy','Closed',1 FROM "Games" WHERE "Id"=$2`, legacy, created.ID); err != nil {
		t.Fatal(err)
	}
	checkGiftPage(t, owner, httpServer.URL+"/games/"+legacy, http.StatusOK, false)

	status, body = jsonRequest(t, owner, httpServer.URL+"/api/games", http.MethodPost, csrf, map[string]string{"title": "Shared game"})
	if status != http.StatusCreated {
		t.Fatalf("create shared status=%d body=%s", status, body)
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatal(err)
	}
	path = httpServer.URL + "/api/games/" + created.ID
	status, body = jsonRequest(t, owner, path+"/configuration", http.MethodPut, csrf, map[string]any{"version": 1, "emails": emails[1:3]})
	if status != http.StatusOK {
		t.Fatalf("configure shared status=%d body=%s", status, body)
	}
	status, body = jsonRequest(t, owner, path+"/publish", http.MethodPost, csrf, map[string]any{"version": 2, "requestKey": uuid.NewString()})
	if status != http.StatusOK {
		t.Fatalf("publish shared status=%d body=%s", status, body)
	}
	status, body = jsonRequest(t, clients[1], path+"/close", http.MethodPost, sessionCSRF(t, clients[1], httpServer.URL), map[string]string{"visibility": "participants"})
	if status != http.StatusConflict {
		t.Fatalf("participant close status=%d body=%s", status, body)
	}
	closeAction := httpServer.URL + "/actions/" + created.ID + "/close"
	form := url.Values{"csrfToken": {csrf}, "visibility": {"participants"}}
	t.Run("failed close form", func(t *testing.T) {
		_, err := db.ExecContext(ctx, `
			CREATE FUNCTION fail_close_form() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'private-label@example.test'; END; $$;
			CREATE TRIGGER fail_close_form BEFORE INSERT ON "GameGiftGraphs"
			FOR EACH ROW EXECUTE FUNCTION fail_close_form()`)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := db.ExecContext(ctx, `DROP TRIGGER fail_close_form ON "GameGiftGraphs"; DROP FUNCTION fail_close_form()`); err != nil {
				t.Error(err)
			}
		})
		res, err := owner.PostForm(closeAction, form)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		html, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || res.Request.URL.Path != "/games/"+created.ID ||
			res.Request.URL.RawQuery != "close=failed" || !strings.Contains(string(html), "Завершить игру не удалось") ||
			strings.Contains(string(html), "private-label@example.test") {
			t.Fatal("failed close should reload the game with a generic error and no database detail")
		}
	})
	res, err := owner.PostForm(closeAction, form)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	page = httpServer.URL + "/games/" + created.ID
	for _, viewer := range []struct {
		client  *http.Client
		status  int
		visible bool
	}{
		{owner, http.StatusOK, true},
		{clients[1], http.StatusOK, true},
		{clients[3], http.StatusNotFound, false},
		{anonymous, http.StatusSeeOther, false},
	} {
		checkGiftPage(t, viewer.client, page, viewer.status, viewer.visible)
	}
	for _, snapshot := range []string{
		`{"version":99,"cycles":[]}`,
		`{"version":1,"cycles":[[{"id":1,"label":"One"},{"id":1,"label":"Two"}]]}`,
		`{"version":1,"cycles":[[{"id":1,"label":"leak@example.test"},{"id":2,"label":"Two"}]]}`,
	} {
		if _, err := db.ExecContext(ctx, `UPDATE "GameGiftGraphs" SET "Snapshot"=$1 WHERE "GameId"=$2`, snapshot, created.ID); err != nil {
			t.Fatal(err)
		}
		status, body := jsonRequest(t, owner, page, http.MethodGet, "", nil)
		if status != http.StatusOK || !strings.Contains(body, "Схема подарков недоступна.") ||
			!strings.Contains(body, "Shared game") || strings.Contains(body, "data-gift-cycle") || strings.Contains(body, "leak@example.test") {
			t.Fatal("invalid snapshot should leave the closed game page available without graph data")
		}
	}
}

func checkGiftPage(t *testing.T, client *http.Client, url string, wantStatus int, visible bool) {
	t.Helper()
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := noRedirect.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	html := string(body)
	if res.StatusCode != wantStatus || strings.Contains(html, "data-gift-cycle") != visible {
		t.Fatalf("game HTML status=%d (want %d), expected graph=%v", res.StatusCode, wantStatus, visible)
	}
	if visible && (res.Header.Get("Cache-Control") != "no-store" || strings.Contains(html, "@example.test") ||
		strings.Contains(html, "My private email") || !strings.Contains(html, "Участник · ")) {
		t.Fatal("graph HTML contains an unsafe label or has an invalid cache policy")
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
