package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/IFA-01/messenger/internal/config"
	"github.com/IFA-01/messenger/internal/handlers"
	"github.com/IFA-01/messenger/internal/middleware"
	"github.com/IFA-01/messenger/internal/service"
	"github.com/IFA-01/messenger/internal/store"
)

const (
	dbPingTimeout   = 5 * time.Second
	shutdownTimeout = 10 * time.Second
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

// run starts the server and blocks until it fails or ctx is cancelled, then
// shuts down gracefully. Errors are returned instead of calling log.Fatal so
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

	r := chi.NewRouter()

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: []string{"https://*"},
		AllowedMethods: []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders: []string{"*"},
		ExposedHeaders: []string{"Link"},
	}))

	r.Get("/ping", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("pong"))
	})

	//routes
	r.Route("/v1", func(r chi.Router) {
		r.Post("/users", h.CreateUser)
		r.Post("/login", h.Login)

		r.Group(func(r chi.Router) {
			r.Use(middleware.AuthMiddleWare(cfg.JWTSecret))

			r.Get("/users/me", h.GetMe)
			r.Post("/chats", h.CreateChat)
			r.Get("/chats", h.ListChats)

			r.Post("/messages", h.CreateMessage)
			r.Get("/messages/{chatID}", h.ListMessages)
		})
	})

	srv := &http.Server{
		Addr:              ":" + cfg.ServerPort,
		Handler:           r,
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
	log.Printf("server listening on %s", srv.Addr)

	serverErr := make(chan error, 1)
	go func() {
		serverErr <- srv.Serve(listener)
	}()

	select {
	case err := <-serverErr:
		return fmt.Errorf("server: %w", err)
	case <-ctx.Done():
	}

	log.Println("shutting down")

	// ctx is already cancelled here, so the shutdown deadline needs a fresh context.
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancelShutdown()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	return nil
}
