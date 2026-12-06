package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouteClassAndRequestIDValidation(t *testing.T) {
	cases := []struct {
		method, path, want string
	}{
		{"GET", "/health", "public"},
		{"GET", "/static/app.css", "public"},
		{"POST", "/account/login", "auth"},
		{"GET", "/games/1/publish", "draw"},
		{"POST", "/games/1", "write"},
		{"GET", "/api/games", "read"},
	}
	for _, tc := range cases {
		if got := routeClass(httptest.NewRequest(tc.method, tc.path, nil)); got != tc.want {
			t.Errorf("routeClass(%s %s)=%q, want %q", tc.method, tc.path, got, tc.want)
		}
	}
	for _, value := range []string{"abc-123_X.y", "", "bad id", string(make([]byte, 65))} {
		valid := safeRequestID(value)
		if valid != (value == "abc-123_X.y") {
			t.Errorf("safeRequestID(%q)=%v", value, valid)
		}
	}
}

func TestHealthReadyAndBodyLimit(t *testing.T) {
	s := &Server{Ready: func(context.Context) bool { return false }}
	w := httptest.NewRecorder()
	s.health(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("health status=%d", w.Code)
	}
	w = httptest.NewRecorder()
	s.ready(w, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready status=%d", w.Code)
	}
	w = httptest.NewRecorder()
	withBodyLimit(3)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.ReadAll(r.Body); w.WriteHeader(200) })).ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader("1234")))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body limit status=%d", w.Code)
	}
}

func TestStatusForAndSessionAnonymous(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{ErrUnauthorized, 401}, {ErrForbidden, 403}, {ErrNotFound, 404}, {ErrConflict, 409}, {ErrValidation, 422}, {errors.New("other"), 500},
	} {
		if got := statusFor(tc.err); got != tc.want {
			t.Errorf("statusFor(%v)=%d, want %d", tc.err, got, tc.want)
		}
	}
	server := &Server{}
	w := httptest.NewRecorder()
	server.session(w, httptest.NewRequest(http.MethodGet, "/api/session", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "authenticated") {
		t.Fatalf("anonymous session response: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestParseExclusions(t *testing.T) {
	pairs, err := parseExclusions(" Alice@example.com, BOB@example.com \n\n")
	if err != nil {
		t.Fatalf("parseExclusions() error = %v", err)
	}
	if len(pairs) != 1 || pairs[0].First != "alice@example.com" || pairs[0].Second != "bob@example.com" {
		t.Fatalf("pairs = %#v", pairs)
	}
}

func TestParseExclusionsRejectsMalformedLines(t *testing.T) {
	for _, input := range []string{"alice@example.com", "alice@example.com,bob@example.com,carol@example.com", ",bob@example.com", "alice@example.com,"} {
		if _, err := parseExclusions(input); err == nil || err.Error() != "invalid_exclusion" {
			t.Errorf("parseExclusions(%q) error = %v, want invalid_exclusion", input, err)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "https://santa.example/account/login", nil)
	if sameOrigin(r) {
		t.Fatal("missing Origin should not be accepted")
	}
	r.Header.Set("Origin", "https://santa.example")
	if !sameOrigin(r) {
		t.Fatal("same origin rejected")
	}
	r.Header.Set("Origin", "https://evil.example")
	if sameOrigin(r) {
		t.Fatal("cross origin accepted")
	}
}

func TestPreflightCSRF(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/register", nil)
	token := setPreflightCSRF(w, r, nil)
	cookie := w.Result().Cookies()[0]
	r = httptest.NewRequest(http.MethodPost, "/account/login", strings.NewReader("csrfToken="+token))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	if !validPreflightCSRF(r) {
		t.Fatal("matching preflight token rejected")
	}
	r = httptest.NewRequest(http.MethodPost, "/account/login", strings.NewReader("csrfToken=wrong"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(cookie)
	if validPreflightCSRF(r) {
		t.Fatal("wrong preflight token accepted")
	}
}

func TestPreflightCSRFReusesCookieAcrossPages(t *testing.T) {
	first := httptest.NewRecorder()
	firstRequest := httptest.NewRequest(http.MethodGet, "/register", nil)
	firstToken := setPreflightCSRF(first, firstRequest, nil)
	cookie := first.Result().Cookies()[0]

	second := httptest.NewRecorder()
	secondRequest := httptest.NewRequest(http.MethodGet, "/login", nil)
	secondRequest.AddCookie(cookie)
	secondToken := setPreflightCSRF(second, secondRequest, nil)
	if secondToken != firstToken {
		t.Fatalf("preflight token rotated across pages: first=%q second=%q", firstToken, secondToken)
	}
}

func TestTemplatesLoad(t *testing.T) {
	if _, err := LoadTemplates("../../templates"); err != nil {
		t.Fatal(err)
	}
}

func TestTemplatesEscapeGameFieldsAndKeepRequiredControls(t *testing.T) {
	templates, err := LoadTemplates("../../templates")
	if err != nil {
		t.Fatal(err)
	}
	data := struct {
		Page          string
		Title         string
		Authenticated bool
		CSRF          string
		Games         []Game
		Game          *Game
	}{Page: "home", Title: "Home", Authenticated: true, CSRF: "csrf", Games: []Game{{ID: "game", Title: `<script>alert(1)</script>`, State: "Draft"}}}
	var output strings.Builder
	if err := templates.T.ExecuteTemplate(&output, "layout", data); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "<script>alert") || !strings.Contains(output.String(), `name="csrfToken"`) {
		t.Fatal("template escaped content or required CSRF control incorrectly")
	}
}
