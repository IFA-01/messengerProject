package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/joho/godotenv"
)

// defaultCORSOrigin is the Vite dev server, so local development works
// without extra configuration.
const defaultCORSOrigin = "http://localhost:5173"

type Config struct {
	ServerPort  string
	DatabaseURL string
	JWTSecret   string
	// CORSAllowedOrigins lists the frontend origins that may call the API
	// from a browser.
	CORSAllowedOrigins []string
}

var (
	ErrMissingDatabaseURL = errors.New("DATABASE_URL is not set")
	ErrWeakJWTSecret      = errors.New("JWT_SECRET is required and must be at least 32 characters")
)

func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("load .env: %w", err)
	}
	cfg := &Config{
		ServerPort:         getEnv("SERVER_PORT", "8080"),
		DatabaseURL:        os.Getenv("DATABASE_URL"),
		JWTSecret:          os.Getenv("JWT_SECRET"),
		CORSAllowedOrigins: splitList(getEnv("CORS_ALLOWED_ORIGINS", defaultCORSOrigin)),
	}
	if len(cfg.CORSAllowedOrigins) == 0 {
		// An empty list would make the CORS middleware allow every origin.
		cfg.CORSAllowedOrigins = []string{defaultCORSOrigin}
	}
	if cfg.DatabaseURL == "" {
		return nil, ErrMissingDatabaseURL
	}
	if len(cfg.JWTSecret) < 32 {
		return nil, ErrWeakJWTSecret
	}
	return cfg, nil
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

// splitList parses a comma-separated value, ignoring spaces and empty items.
func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
