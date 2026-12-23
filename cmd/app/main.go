package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IFA-01/messenger/internal/config"
	"github.com/IFA-01/messenger/internal/handlers"
	"github.com/IFA-01/messenger/internal/service"
	"github.com/IFA-01/messenger/internal/store"
)

const (
	dbPingTimeout   = 5 * time.Second
	shutdownTimeout = 10 * time.Second
)

func main() {
	// Structured JSON logs on stdout, one object per line.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx)
	stop()

	if err != nil {
		slog.Error("server stopped", slog.Any("error", err))
		os.Exit(1)
	}
}

// run starts the server and blocks until it fails or ctx is cancelled, then
// shuts down gracefully. Errors are returned instead of exiting here, so
// that deferred cleanup always runs.
func run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	dbpool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("create DB pool: %w", err)
	}
	defer dbpool.Close()

	// pgxpool.New does not connect, so check the database is reachable now
	// rather than on the first request.
	pingCtx, cancelPing := context.WithTimeout(ctx, dbPingTimeout)
	defer cancelPing()
	if err := dbpool.Ping(pingCtx); err != nil {
		return fmt.Errorf("connect to DB: %w", err)
	}

	// Wire the layers: HTTP handlers -> services -> PostgreSQL store.
	st := store.New(dbpool)
	h := handlers.New(
		service.NewUserService(st, cfg.JWTSecret),
		service.NewChatService(st),
		service.NewMessageService(st),
	)

	srv := &http.Server{
		Addr:              ":" + cfg.ServerPort,
		Handler:           newRouter(h, dbpool, cfg.JWTSecret, cfg.CORSAllowedOrigins),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	// Bind before logging, so a busy port is reported as an error and never as "listening".
	listener, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	slog.Info("server listening", slog.String("addr", srv.Addr))

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- srv.Serve(listener)
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")

	// ctx is already cancelled here, so the shutdown deadline needs a fresh context.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}
