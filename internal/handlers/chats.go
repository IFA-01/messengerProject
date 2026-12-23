package handlers

import (
	"net/http"

	"github.com/IFA-01/messenger/internal/models"
)

// CreateChat responds 201 when it creates the chat and 200 when the two users
// already had one.
func (h *Handler) CreateChat(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r)
	if !ok {
		return
	}
	var params struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	}
	if !decodeBody(w, r, &params) {
		return
	}

	chat, created, err := h.chats.OpenDirectChat(r.Context(), userID, params.Username, params.Name)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	respondWithJSON(w, status, chat)
}

func (h *Handler) ListChats(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r)
	if !ok {
		return
	}

	chats, err := h.chats.ListForUser(r.Context(), userID)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string][]models.Chat{"chats": chats})
}
