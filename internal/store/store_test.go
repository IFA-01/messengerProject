package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/repository/queries"
)

func TestIsUniqueViolation(t *testing.T) {
	unique := &pgconn.PgError{Code: "23505"}
	foreignKey := &pgconn.PgError{Code: "23503"}

	if !isUniqueViolation(unique) {
		t.Error("expected 23505 to be a unique violation")
	}
	if !isUniqueViolation(fmt.Errorf("create user: %w", unique)) {
		t.Error("expected wrapped 23505 to be a unique violation")
	}
	if isUniqueViolation(foreignKey) {
		t.Error("23503 must not be a unique violation")
	}
	if isUniqueViolation(nil) {
		t.Error("nil must not be a unique violation")
	}
}

func TestNotFoundOr(t *testing.T) {
	if err := notFoundOr(models.ErrUserNotFound, "get user", pgx.ErrNoRows); err != models.ErrUserNotFound {
		t.Errorf("no rows: got %v, want ErrUserNotFound", err)
	}

	connectionLost := errors.New("connection lost")
	err := notFoundOr(models.ErrUserNotFound, "get user", connectionLost)
	if errors.Is(err, models.ErrUserNotFound) {
		t.Error("a database failure was reported as not found")
	}
	if !errors.Is(err, connectionLost) || !strings.Contains(err.Error(), "get user") {
		t.Errorf("got %v, want the original error wrapped with the operation", err)
	}
}

func TestToUserDropsThePasswordHash(t *testing.T) {
	user := toUser(queries.User{
		ID:           1,
		Username:     "ifa",
		Email:        "ifa@example.com",
		PasswordHash: "$2a$10$secret",
	})

	data, err := json.Marshal(user)
	if err != nil {
		t.Fatalf("marshal user: %v", err)
	}
	if body := string(data); strings.Contains(body, "password") || strings.Contains(body, "$2a$") {
		t.Errorf("user JSON leaks the password hash: %s", body)
	}
	if user.ID != 1 || user.Username != "ifa" || user.Email != "ifa@example.com" {
		t.Errorf("got user %+v", user)
	}
}

func TestOrderedPair(t *testing.T) {
	for _, pair := range [][2]int64{{3, 7}, {7, 3}} {
		low, high := orderedPair(pair[0], pair[1])
		if low != 3 || high != 7 {
			t.Errorf("orderedPair(%d, %d) = %d, %d, want 3, 7", pair[0], pair[1], low, high)
		}
	}
}
