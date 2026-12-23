package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IFA-01/messenger/internal/testlog"
)

func TestRecoverTurnsAPanicIntoA500(t *testing.T) {
	logs := testlog.Capture(t)
	// RequestLogger is outside Recover, as in the real router, so the panic
	// must also show up in the request log as a 500.
	handler := RequestLogger(Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("database handle is nil")
	})))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/chats", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if body := rec.Body.String(); body != `{"error":"internal server error"}` {
		t.Errorf("got body %s", body)
	}
	if strings.Contains(rec.Body.String(), "database handle") {
		t.Error("response leaks the panic value")
	}
	for _, want := range []string{`"msg":"panic in handler"`, "database handle is nil", `"stack":`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log does not contain %s:\n%s", want, logs.String())
		}
	}
	if status := lastLogEntry(t, logs.String())["status"]; status != float64(http.StatusInternalServerError) {
		t.Errorf("request log has status %v, want 500", status)
	}
}

func TestRecoverPassesNormalRequestsThrough(t *testing.T) {
	handler := Recover(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusNoContent {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestRecoverDoesNotSwallowAbortHandler(t *testing.T) {
	handler := Recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))

	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler to propagate", recovered)
		}
	}()
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
}
