package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

func TestRequestIDIsGeneratedPerRequest(t *testing.T) {
	var seenInHandler string
	handler := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenInHandler = RequestIDFromContext(r.Context())
	}))
	format := regexp.MustCompile(`^[0-9a-f]{16}$`)
	hostname, _ := os.Hostname()

	ids := map[string]bool{}
	for range 3 {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		// A client must not be able to choose the ID that appears in the logs.
		req.Header.Set("X-Request-Id", "chosen-by-client")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		id := rec.Header().Get("X-Request-Id")
		if !format.MatchString(id) {
			t.Errorf("request ID %q is not 16 hex characters", id)
		}
		if id != seenInHandler {
			t.Errorf("header has ID %q, the handler saw %q", id, seenInHandler)
		}
		if hostname != "" && strings.Contains(id, hostname) {
			t.Errorf("request ID %q contains the hostname", id)
		}
		ids[id] = true
	}
	if len(ids) != 3 {
		t.Errorf("got %d distinct IDs for 3 requests", len(ids))
	}
}

func TestRequestIDFromContextOutsideARequest(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	if id := RequestIDFromContext(req.Context()); id != "" {
		t.Errorf("got ID %q without the middleware, want empty", id)
	}
}
