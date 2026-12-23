package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/IFA-01/messenger/internal/middleware"
	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/service"
)

// The unit tests here cover what the HTTP layer itself decides: decoding,
// authentication checks and the mapping of errors to responses. They stop
// before any data access, so the services can be nil or have no store.

func withUserID(r *http.Request, userID int64) *http.Request {
	return r.WithContext(middleware.WithUserID(r.Context(), userID))
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	return body.Error
}

func TestRespondWithJSON(t *testing.T) {
	rec := httptest.NewRecorder()

	respondWithJSON(rec, http.StatusCreated, map[string]string{"status": "ok"})

	if rec.Code != http.StatusCreated {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusCreated)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("got Content-Type %q, want application/json", ct)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"status":"ok"}` {
		t.Errorf("got body %s", body)
	}
}

func TestRespondWithError(t *testing.T) {
	rec := httptest.NewRecorder()

	respondWithError(rec, http.StatusBadRequest, "boom")

	if rec.Code != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if msg := decodeError(t, rec); msg != "boom" {
		t.Errorf("got error %q, want %q", msg, "boom")
	}
}

func TestRespondWithServiceErrorMapsDomainErrors(t *testing.T) {
	tests := []struct {
		err        error
		wantStatus int
	}{
		{models.ErrMissingRegistrationFields, http.StatusBadRequest},
		{models.ErrEmptyMessage, http.StatusBadRequest},
		{models.ErrChatWithYourself, http.StatusBadRequest},
		{models.ErrInvalidCredentials, http.StatusUnauthorized},
		{models.ErrNotChatMember, http.StatusForbidden},
		{models.ErrUserNotFound, http.StatusNotFound},
		{models.ErrChatNotFound, http.StatusNotFound},
		{models.ErrUserExists, http.StatusConflict},
		{fmt.Errorf("open chat: %w", models.ErrUserNotFound), http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.err.Error(), func(t *testing.T) {
			rec := httptest.NewRecorder()

			respondWithServiceError(rec, tt.err)

			if rec.Code != tt.wantStatus {
				t.Errorf("got status %d, want %d", rec.Code, tt.wantStatus)
			}
			var domainErr *models.Error
			errors.As(tt.err, &domainErr)
			if msg := decodeError(t, rec); msg != domainErr.Message {
				t.Errorf("got error %q, want %q", msg, domainErr.Message)
			}
		})
	}
}

func TestRespondWithServiceErrorHidesInternalErrors(t *testing.T) {
	rec := httptest.NewRecorder()

	respondWithServiceError(rec, errors.New(`pq: relation "users" does not exist`))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if msg := decodeError(t, rec); msg != "internal server error" {
		t.Errorf("got error %q, want a generic message", msg)
	}
	if strings.Contains(rec.Body.String(), "users") {
		t.Errorf("response leaks the internal error: %s", rec.Body.String())
	}
}

func TestHandlersRejectInvalidJSON(t *testing.T) {
	h := New(nil, nil, nil)
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"create user", h.CreateUser},
		{"login", h.Login},
		{"create chat", h.CreateChat},
		{"create message", h.CreateMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := withUserID(httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{not json")), 1)
			rec := httptest.NewRecorder()

			tt.handler(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if msg := decodeError(t, rec); msg != "invalid request body" {
				t.Errorf("got error %q", msg)
			}
		})
	}
}

func TestProtectedHandlersRequireUserID(t *testing.T) {
	h := New(nil, nil, nil)
	tests := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"get me", h.GetMe},
		{"create chat", h.CreateChat},
		{"list chats", h.ListChats},
		{"create message", h.CreateMessage},
		{"list messages", h.ListMessages},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// No auth middleware ran, so the context has no user ID.
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader("{}"))
			rec := httptest.NewRecorder()

			tt.handler(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusUnauthorized)
			}
		})
	}
}

func TestListMessagesRejectsInvalidChatID(t *testing.T) {
	h := New(nil, nil, nil)
	r := chi.NewRouter()
	r.Get("/v1/messages/{chatID}", func(w http.ResponseWriter, req *http.Request) {
		h.ListMessages(w, withUserID(req, 1))
	})
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/messages/abc", nil))

	if rec.Code != http.StatusBadRequest {
		t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if msg := decodeError(t, rec); msg != "invalid chat id" {
		t.Errorf("got error %q", msg)
	}
}

// The services validate input before they touch the store, so these requests
// are rejected without one.
func TestValidationErrorsFromServicesBecome400(t *testing.T) {
	h := New(service.NewUserService(nil, "secret"), nil, service.NewMessageService(nil))
	tests := []struct {
		name    string
		handler http.HandlerFunc
		body    string
		want    string
	}{
		{"registration without username", h.CreateUser, `{"username": "", "email": "a@b.c", "password": "secret"}`, "username, email and password are required"},
		{"message without content", h.CreateMessage, `{"chat_id": 1, "content": ""}`, "content is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := withUserID(httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tt.body)), 1)
			rec := httptest.NewRecorder()

			tt.handler(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("got status %d, want %d", rec.Code, http.StatusBadRequest)
			}
			if msg := decodeError(t, rec); msg != tt.want {
				t.Errorf("got error %q, want %q", msg, tt.want)
			}
		})
	}
}
