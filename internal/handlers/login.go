package handlers

import (
	"net/http"

	"github.com/IFA-01/messenger/internal/models"
)

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var params struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &params) {
		return
	}

	user, token, err := h.users.Login(r.Context(), params.Email, params.Password)
	if err != nil {
		respondWithServiceError(w, r, err)
		return
	}

	type loginResponse struct {
		Token string      `json:"token"`
		User  models.User `json:"user"`
	}
	respondWithJSON(w, http.StatusOK, loginResponse{Token: token, User: user})
}
