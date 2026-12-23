package middleware

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLimitBody(t *testing.T) {
	const limit = 16
	tests := []struct {
		name         string
		bodySize     int
		wantTooLarge bool
	}{
		{"within the limit", limit, false},
		{"over the limit", limit + 1, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var read int
			var readErr error
			handler := LimitBody(limit)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				read, readErr = len(data), err
			}))
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("a", tt.bodySize)))

			handler.ServeHTTP(httptest.NewRecorder(), req)

			var tooLarge *http.MaxBytesError
			if got := errors.As(readErr, &tooLarge); got != tt.wantTooLarge {
				t.Errorf("read error %v, want too large: %v", readErr, tt.wantTooLarge)
			}
			if read > limit {
				t.Errorf("handler read %d bytes, more than the limit of %d", read, limit)
			}
		})
	}
}
