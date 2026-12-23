package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IFA-01/messenger/internal/auth"
	"github.com/IFA-01/messenger/internal/handlers"
	"github.com/IFA-01/messenger/internal/testlog"
)

const allowedOrigin = "https://chat.example.com"

type fakeDB struct{ err error }

func (db fakeDB) Ping(context.Context) error { return db.err }

// newTestRouter builds the real router without services. That is enough for
// everything the router itself decides: routing, middleware and auth. A
// request that reaches a service panics, which the Recover test relies on.
func newTestRouter(t *testing.T, db fakeDB) http.Handler {
	t.Helper()
	testlog.Capture(t) // keep request logs out of the test output
	return newRouter(handlers.New(nil, nil, nil), db, testJWTSecret, []string{allowedOrigin})
}

func serve(router http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestRouterHealthProbes(t *testing.T) {
	tests := []struct {
		name       string
		db         fakeDB
		path       string
		wantStatus int
	}{
		{"healthz", fakeDB{}, "/healthz", http.StatusOK},
		{"healthz ignores the database", fakeDB{err: errors.New("down")}, "/healthz", http.StatusOK},
		{"readyz", fakeDB{}, "/readyz", http.StatusOK},
		{"readyz with the database down", fakeDB{err: errors.New("down")}, "/readyz", http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(newTestRouter(t, tt.db), http.MethodGet, tt.path, "", nil)

			if rec.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}

func TestRouterProtectsPrivateRoutes(t *testing.T) {
	router := newTestRouter(t, fakeDB{})
	tests := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/users/me"},
		{http.MethodPost, "/v1/chats"},
		{http.MethodGet, "/v1/chats"},
		{http.MethodPost, "/v1/messages"},
		{http.MethodGet, "/v1/messages/1"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := serve(router, tt.method, tt.path, "{}", nil)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestRouterLetsRequestsThroughToHandlers(t *testing.T) {
	router := newTestRouter(t, fakeDB{})
	token, err := auth.GenerateToken(1, testJWTSecret)
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	// Invalid JSON is rejected by the handler itself, so a 400 shows the
	// request got past routing and authentication.
	tests := []struct {
		name    string
		path    string
		headers map[string]string
	}{
		{"public route without a token", "/v1/users", nil},
		{"public login without a token", "/v1/login", nil},
		{"private route with a valid token", "/v1/chats", map[string]string{"Authorization": "Bearer " + token}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(router, http.MethodPost, tt.path, "{not json", tt.headers)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if rec.Header().Get("X-Request-Id") == "" {
				t.Error("response has no X-Request-Id header")
			}
		})
	}
}

func TestRouterReturnsJSONForUnknownRoutes(t *testing.T) {
	router := newTestRouter(t, fakeDB{})
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string
	}{
		{"unknown path", http.MethodGet, "/v1/nothing", http.StatusNotFound, `{"error":"not found"}`},
		{"wrong method", http.MethodGet, "/v1/login", http.StatusMethodNotAllowed, `{"error":"method not allowed"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(router, tt.method, tt.path, "", nil)

			if rec.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d", rec.Code, tt.wantStatus)
			}
			if body := strings.TrimSpace(rec.Body.String()); body != tt.wantBody {
				t.Errorf("got body %s, want %s", body, tt.wantBody)
			}
		})
	}
}

func TestRouterAllowsOnlyConfiguredOrigins(t *testing.T) {
	router := newTestRouter(t, fakeDB{})
	tests := []struct {
		name        string
		origin      string
		wantAllowed bool
	}{
		{"configured origin", allowedOrigin, true},
		{"another origin", "https://evil.example.com", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// A browser sends this preflight before a cross-origin POST with JSON.
			rec := serve(router, http.MethodOptions, "/v1/login", "", map[string]string{
				"Origin":                         tt.origin,
				"Access-Control-Request-Method":  http.MethodPost,
				"Access-Control-Request-Headers": "content-type",
			})

			allowed := rec.Header().Get("Access-Control-Allow-Origin")
			if tt.wantAllowed && allowed != tt.origin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", allowed, tt.origin)
			}
			if !tt.wantAllowed && allowed != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, want it absent", allowed)
			}
		})
	}
}

func TestRouterRejectsOversizedBodies(t *testing.T) {
	router := newTestRouter(t, fakeDB{})
	body := `{"username": "` + strings.Repeat("a", maxRequestBodyBytes) + `"}`

	rec := serve(router, http.MethodPost, "/v1/users", body, nil)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
	}
}

func TestRouterRecoversFromPanics(t *testing.T) {
	router := newTestRouter(t, fakeDB{})

	// Valid JSON reaches the nil user service, which panics.
	rec := serve(router, http.MethodPost, "/v1/users", `{"username": "ifa", "email": "ifa@example.com", "password": "secret"}`, nil)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"error":"internal server error"}` {
		t.Errorf("got body %s", body)
	}
}
