package handlers

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/IFA-01/messenger/internal/models"
)

func (h *Handler) CreateMessage(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r)
	if !ok {
		return
	}
	var params struct {
		ChatID  int64  `json:"chat_id"`
		Content string `json:"content"`
	}
	if !decodeBody(w, r, &params) {
		return
	}

	message, err := h.messages.Send(r.Context(), userID, params.ChatID, params.Content)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, message)
}

func (h *Handler) ListMessages(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r)
	if !ok {
		return
	}
	chatID, err := strconv.ParseInt(chi.URLParam(r, "chatID"), 10, 64)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid chat id")
		return
	}

	messages, err := h.messages.List(r.Context(), userID, chatID)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string][]models.Message{"messages": messages})
}
