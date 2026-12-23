// Package service holds the business rules. Services depend on small store
// interfaces rather than on the database, so the rules can be tested without one.
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/IFA-01/messenger/internal/auth"
	"github.com/IFA-01/messenger/internal/models"
)

type UserStore interface {
	CreateUser(ctx context.Context, user models.NewUser) (models.User, error)
	GetUserByID(ctx context.Context, id int64) (models.User, error)
	GetUserByEmail(ctx context.Context, email string) (user models.User, passwordHash string, err error)
}

type UserService struct {
	store     UserStore
	jwtSecret string
}

func NewUserService(store UserStore, jwtSecret string) *UserService {
	return &UserService{store: store, jwtSecret: jwtSecret}
}

type Registration struct {
	Username string
	Nickname string
	Email    string
	Password string
}

// Register creates an account. It returns models.ErrUserExists when the
// username or email is already taken.
func (s *UserService) Register(ctx context.Context, registration Registration) (models.User, error) {
	if registration.Username == "" || registration.Email == "" || registration.Password == "" {
		return models.User{}, models.ErrMissingRegistrationFields
	}

	passwordHash, err := auth.HashPassword(registration.Password)
	if err != nil {
		return models.User{}, fmt.Errorf("hash password: %w", err)
	}

	return s.store.CreateUser(ctx, models.NewUser{
		Username:     registration.Username,
		Nickname:     registration.Nickname,
		Email:        registration.Email,
		PasswordHash: passwordHash,
	})
}

// Login returns the user and a signed token. An unknown email and a wrong
// password both produce models.ErrInvalidCredentials.
func (s *UserService) Login(ctx context.Context, email, password string) (models.User, string, error) {
	user, passwordHash, err := s.store.GetUserByEmail(ctx, email)
	if errors.Is(err, models.ErrUserNotFound) {
		return models.User{}, "", models.ErrInvalidCredentials
	}
	if err != nil {
		return models.User{}, "", err
	}

	if err := auth.CheckPassword(password, passwordHash); err != nil {
		return models.User{}, "", models.ErrInvalidCredentials
	}

	token, err := auth.GenerateToken(user.ID, s.jwtSecret)
	if err != nil {
		return models.User{}, "", fmt.Errorf("generate token: %w", err)
	}
	return user, token, nil
}

func (s *UserService) GetByID(ctx context.Context, id int64) (models.User, error) {
	return s.store.GetUserByID(ctx, id)
}
