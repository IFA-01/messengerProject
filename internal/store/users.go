package store

import (
	"context"
	"fmt"

	"github.com/IFA-01/messenger/internal/models"
	"github.com/IFA-01/messenger/internal/repository/queries"
)

// toUser drops the password hash, so it cannot leave the store by accident.
func toUser(row queries.User) models.User {
	return models.User{
		ID:        row.ID,
		Username:  row.Username,
		Nickname:  row.Nickname,
		Email:     row.Email,
		LastSeen:  row.LastSeen.Time,
		CreatedAt: row.CreatedAt.Time,
		UpdatedAt: row.UpdatedAt.Time,
	}
}

// CreateUser returns models.ErrUserExists when the username or email is taken.
func (s *Store) CreateUser(ctx context.Context, user models.NewUser) (models.User, error) {
	row, err := s.q.CreateUser(ctx, queries.CreateUserParams{
		Username:     user.Username,
		Nickname:     user.Nickname,
		Email:        user.Email,
		PasswordHash: user.PasswordHash,
	})
	if isUniqueViolation(err) {
		return models.User{}, models.ErrUserExists
	}
	if err != nil {
		return models.User{}, fmt.Errorf("create user: %w", err)
	}
	return toUser(row), nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (models.User, error) {
	row, err := s.q.GetUserByID(ctx, id)
	if err != nil {
		return models.User{}, notFoundOr(models.ErrUserNotFound, "get user by id", err)
	}
	return toUser(row), nil
}

func (s *Store) GetUserByUsername(ctx context.Context, username string) (models.User, error) {
	row, err := s.q.GetUserByUsername(ctx, username)
	if err != nil {
		return models.User{}, notFoundOr(models.ErrUserNotFound, "get user by username", err)
	}
	return toUser(row), nil
}

// GetUserByEmail also returns the password hash, which login needs and
// models.User does not carry.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (user models.User, passwordHash string, err error) {
	row, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		return models.User{}, "", notFoundOr(models.ErrUserNotFound, "get user by email", err)
	}
	return toUser(row), row.PasswordHash, nil
}
