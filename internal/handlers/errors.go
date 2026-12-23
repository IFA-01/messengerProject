package handlers

import (
	"errors"
	"net/http"

	"github.com/IFA-01/messenger/internal/models"
)

func statusForKind(kind models.ErrorKind) int {
	switch kind {
	case models.KindInvalid:
		return http.StatusBadRequest
	case models.KindUnauthorized:
		return http.StatusUnauthorized
	case models.KindForbidden:
		return http.StatusForbidden
	case models.KindNotFound:
		return http.StatusNotFound
	case models.KindConflict:
		return http.StatusConflict
	default:
		return http.StatusInternalServerError
	}
}

// respondWithServiceError is the single place where errors become HTTP
// responses. Domain errors are sent with their own message and status;
// anything else is logged and reported as a generic 500.
func respondWithServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var domainErr *models.Error
	if errors.As(err, &domainErr) {
		respondWithError(w, statusForKind(domainErr.Kind), domainErr.Message)
		return
	}
	respondWithInternalError(w, r, err)
}
