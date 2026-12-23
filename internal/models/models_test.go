package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestUserJSONHasNoPasswordField(t *testing.T) {
	data, err := json.Marshal(User{ID: 1, Username: "ifa", Email: "ifa@example.com"})
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	if body := string(data); strings.Contains(body, "password") {
		t.Errorf("user JSON has a password field: %s", body)
	}
}

func TestErrorsAreMatchedThroughWrapping(t *testing.T) {
	wrapped := fmt.Errorf("open chat: %w", ErrUserNotFound)

	if !errors.Is(wrapped, ErrUserNotFound) {
		t.Error("errors.Is did not find ErrUserNotFound in a wrapped error")
	}
	if errors.Is(wrapped, ErrChatNotFound) {
		t.Error("ErrUserNotFound matched ErrChatNotFound, although both are not-found errors")
	}

	var domainErr *Error
	if !errors.As(wrapped, &domainErr) || domainErr.Kind != KindNotFound {
		t.Errorf("errors.As got %+v, want an Error of kind not found", domainErr)
	}
}
