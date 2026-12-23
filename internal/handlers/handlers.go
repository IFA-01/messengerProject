// Package handlers is the HTTP layer: it decodes requests, calls the services
// and encodes their results. It contains no business rules.
package handlers

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/IFA-01/messenger/internal/middleware"
	"github.com/IFA-01/messenger/internal/service"
)

type Handler struct {
	users    *service.UserService
	chats    *service.ChatService
	messages *service.MessageService
}

func New(users *service.UserService, chats *service.ChatService, messages *service.MessageService) *Handler {
	return &Handler{users: users, chats: chats, messages: messages}
}

// decodeBody reads the JSON request body into dst. On failure it writes the
// error response and returns false: 413 when the body exceeds the limit set
// by the LimitBody middleware, 400 otherwise.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := json.NewDecoder(r.Body).Decode(dst)
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		respondWithError(w, http.StatusRequestEntityTooLarge, "request body too large")
		return false
	}
	respondWithError(w, http.StatusBadRequest, "invalid request body")
	return false
}

// authenticatedUserID returns the ID stored by the auth middleware. If it is
// missing it writes a 401 response and returns false.
func authenticatedUserID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		respondWithError(w, http.StatusUnauthorized, "Unauthorized")
		return 0, false
	}
	return userID, true
}
