package middleware

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IFA-01/messenger/internal/testlog"
)

// lastLogEntry decodes the last JSON line written to the captured log.
func lastLogEntry(t *testing.T, logs string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(logs), "\n")
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v\n%s", err, logs)
	}
	return entry
}

func TestRequestLoggerLogsTheRequestAndReturnsItsID(t *testing.T) {
	logs := testlog.Capture(t)
	handler := RequestID(RequestLogger(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte("hello"))
	})))
	req := httptest.NewRequest(http.MethodPost, "/v1/messages?token=secret", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	requestID := rec.Header().Get("X-Request-Id")
	if requestID == "" {
		t.Error("response has no X-Request-Id header")
	}
	entry := lastLogEntry(t, logs.String())
	want := map[string]any{
		"msg":        "request",
		"method":     "POST",
		"path":       "/v1/messages",
		"status":     float64(http.StatusCreated),
		"bytes":      float64(len("hello")),
		"request_id": requestID,
	}
	for key, value := range want {
		if entry[key] != value {
			t.Errorf("log field %s = %v, want %v", key, entry[key], value)
		}
	}
	if _, ok := entry["duration_ms"].(float64); !ok {
		t.Errorf("log field duration_ms = %v, want a number", entry["duration_ms"])
	}
	if strings.Contains(logs.String(), "secret") {
		t.Errorf("log contains a secret from the query string or headers: %s", logs.String())
	}
}

func TestRequestLoggerReports200WhenTheHandlerWritesNothing(t *testing.T) {
	logs := testlog.Capture(t)
	handler := RequestLogger(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	if status := lastLogEntry(t, logs.String())["status"]; status != float64(http.StatusOK) {
		t.Errorf("logged status %v, want 200", status)
	}
}
