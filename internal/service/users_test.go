package service

import (
	"context"
	"errors"
	"testing"

	"github.com/IFA-01/messenger/internal/auth"
	"github.com/IFA-01/messenger/internal/models"
)

const testSecret = "0123456789abcdef0123456789abcdef"

var validRegistration = Registration{
	Username: "ifa",
	Nickname: "IFA",
	Email:    "ifa@example.com",
	Password: "correct-horse-battery",
}

func TestRegisterRequiresUsernameEmailAndPassword(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Registration)
	}{
		{"no username", func(r *Registration) { r.Username = "" }},
		{"no email", func(r *Registration) { r.Email = "" }},
		{"no password", func(r *Registration) { r.Password = "" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newFakeStore()
			registration := validRegistration
			tt.change(&registration)

			_, err := NewUserService(store, testSecret).Register(context.Background(), registration)

			if !errors.Is(err, models.ErrMissingRegistrationFields) {
				t.Errorf("got error %v, want ErrMissingRegistrationFields", err)
			}
			if len(store.users) != 0 {
				t.Errorf("stored %d users, want 0", len(store.users))
			}
		})
	}
}

func TestRegisterAllowsEmptyNickname(t *testing.T) {
	registration := validRegistration
	registration.Nickname = ""

	_, err := NewUserService(newFakeStore(), testSecret).Register(context.Background(), registration)

	if err != nil {
		t.Errorf("got error %v, want nil", err)
	}
}

func TestRegisterStoresOnlyAPasswordHash(t *testing.T) {
	store := newFakeStore()

	user, err := NewUserService(store, testSecret).Register(context.Background(), validRegistration)

	if err != nil {
		t.Fatalf("Register returned error: %v", err)
	}
	if user.ID == 0 || user.Username != "ifa" || user.Nickname != "IFA" || user.Email != "ifa@example.com" {
		t.Errorf("got user %+v", user)
	}
	stored := store.passwordHashes[user.ID]
	if stored == validRegistration.Password {
		t.Fatal("the password was stored in plain text")
	}
	if err := auth.CheckPassword(validRegistration.Password, stored); err != nil {
		t.Errorf("stored hash does not match the password: %v", err)
	}
}

func TestRegisterReportsTakenUsernameOrEmail(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Registration)
	}{
		{"same username", func(r *Registration) { r.Email = "other@example.com" }},
		{"same email", func(r *Registration) { r.Username = "other" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewUserService(newFakeStore(), testSecret)
			if _, err := service.Register(context.Background(), validRegistration); err != nil {
				t.Fatalf("first registration: %v", err)
			}
			second := validRegistration
			tt.change(&second)

			_, err := service.Register(context.Background(), second)

			if !errors.Is(err, models.ErrUserExists) {
				t.Errorf("got error %v, want ErrUserExists", err)
			}
		})
	}
}

func TestLoginRejectsBadCredentialsWithTheSameError(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		password string
	}{
		{"unknown email", "nobody@example.com", validRegistration.Password},
		{"wrong password", validRegistration.Email, "wrong-password"},
		{"empty password", validRegistration.Email, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewUserService(newFakeStore(), testSecret)
			if _, err := service.Register(context.Background(), validRegistration); err != nil {
				t.Fatalf("register: %v", err)
			}

			_, token, err := service.Login(context.Background(), tt.email, tt.password)

			if !errors.Is(err, models.ErrInvalidCredentials) {
				t.Errorf("got error %v, want ErrInvalidCredentials", err)
			}
			if token != "" {
				t.Error("a token was issued for bad credentials")
			}
		})
	}
}

func TestLoginIssuesATokenForTheUser(t *testing.T) {
	service := NewUserService(newFakeStore(), testSecret)
	registered, err := service.Register(context.Background(), validRegistration)
	if err != nil {
		t.Fatalf("register: %v", err)
	}

	user, token, err := service.Login(context.Background(), validRegistration.Email, validRegistration.Password)

	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}
	if user.ID != registered.ID {
		t.Errorf("got user %d, want %d", user.ID, registered.ID)
	}
	tokenUserID, err := auth.ValidateToken(token, testSecret)
	if err != nil {
		t.Fatalf("token is not valid: %v", err)
	}
	if tokenUserID != registered.ID {
		t.Errorf("token is for user %d, want %d", tokenUserID, registered.ID)
	}
}

func TestLoginDoesNotReportAStoreFailureAsBadCredentials(t *testing.T) {
	store := newFakeStore()
	store.failure = errStoreDown

	_, _, err := NewUserService(store, testSecret).Login(context.Background(), "ifa@example.com", "password")

	if !errors.Is(err, errStoreDown) {
		t.Errorf("got error %v, want the store failure", err)
	}
	if errors.Is(err, models.ErrInvalidCredentials) {
		t.Error("a store failure was reported as invalid credentials")
	}
}

func TestGetByID(t *testing.T) {
	store := newFakeStore()
	existing := store.addUser("ifa")
	service := NewUserService(store, testSecret)

	user, err := service.GetByID(context.Background(), existing.ID)
	if err != nil || user.Username != "ifa" {
		t.Errorf("got user %+v and error %v, want ifa", user, err)
	}

	_, err = service.GetByID(context.Background(), existing.ID+1)
	if !errors.Is(err, models.ErrUserNotFound) {
		t.Errorf("got error %v for a missing user, want ErrUserNotFound", err)
	}
}
