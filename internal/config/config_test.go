package config

import (
	"errors"
	"slices"
	"testing"
)

const validSecret = "0123456789abcdef0123456789abcdef"

func TestLoad(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr error
	}{
		{
			name: "valid config",
			env:  map[string]string{"DATABASE_URL": "testdb", "JWT_SECRET": validSecret},
		},
		{
			name:    "missing DATABASE_URL",
			env:     map[string]string{"DATABASE_URL": "", "JWT_SECRET": validSecret},
			wantErr: ErrMissingDatabaseURL,
		},
		{
			name:    "missing JWT_SECRET",
			env:     map[string]string{"DATABASE_URL": "testdb", "JWT_SECRET": ""},
			wantErr: ErrWeakJWTSecret,
		},
		{
			name:    "short JWT_SECRET",
			env:     map[string]string{"DATABASE_URL": "testdb", "JWT_SECRET": "testsecret"},
			wantErr: ErrWeakJWTSecret,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SERVER_PORT", "")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			cfg, err := Load()

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("got error %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if cfg.DatabaseURL != "testdb" {
				t.Errorf("got DATABASE_URL %q, want testdb", cfg.DatabaseURL)
			}
			if cfg.JWTSecret != validSecret {
				t.Errorf("got JWT_SECRET %q, want %q", cfg.JWTSecret, validSecret)
			}
			if cfg.ServerPort != "8080" {
				t.Errorf("got SERVER_PORT %q, want 8080", cfg.ServerPort)
			}
		})
	}
}

func TestLoadCORSAllowedOrigins(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  []string
	}{
		{"default is the Vite dev server", "", []string{"http://localhost:5173"}},
		{"only separators falls back to the default", " , ", []string{"http://localhost:5173"}},
		{"single origin", "https://chat.example.com", []string{"https://chat.example.com"}},
		{"list with spaces and empty items", " https://a.example.com , ,https://b.example.com,", []string{"https://a.example.com", "https://b.example.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "testdb")
			t.Setenv("JWT_SECRET", validSecret)
			t.Setenv("CORS_ALLOWED_ORIGINS", tt.value)

			cfg, err := Load()

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !slices.Equal(cfg.CORSAllowedOrigins, tt.want) {
				t.Errorf("got origins %q, want %q", cfg.CORSAllowedOrigins, tt.want)
			}
		})
	}
}
