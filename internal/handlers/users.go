package handlers

import (
	"net/http"

	"github.com/IFA-01/messenger/internal/service"
)

func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	var params struct {
		Username string `json:"username"`
		Nickname string `json:"nickname"`
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &params) {
		return
	}

	user, err := h.users.Register(r.Context(), service.Registration{
		Username: params.Username,
		Nickname: params.Nickname,
		Email:    params.Email,
		Password: params.Password,
	})
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, user)
}

func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	userID, ok := authenticatedUserID(w, r)
	if !ok {
		return
	}

	user, err := h.users.GetByID(r.Context(), userID)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, user)
}
