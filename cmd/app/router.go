package main

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/cors"

	"github.com/IFA-01/messenger/internal/handlers"
	"github.com/IFA-01/messenger/internal/middleware"
)

// maxRequestBodyBytes is far above any legitimate request: the API only
// accepts small JSON documents.
const maxRequestBodyBytes = 1 << 20 // 1 MiB

func newRouter(h *handlers.Handler, db handlers.Pinger, jwtSecret string, allowedOrigins []string) http.Handler {
	r := chi.NewRouter()

	// Order matters: the request ID must exist before it is logged, and
	// Recover sits inside RequestLogger so that a panic is logged as a 500.
	r.Use(middleware.RequestID)
	r.Use(middleware.RequestLogger)
	r.Use(middleware.Recover)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: allowedOrigins,
		AllowedMethods: []string{http.MethodGet, http.MethodPost, http.MethodOptions},
		AllowedHeaders: []string{"Accept", "Authorization", "Content-Type"},
		MaxAge:         300,
	}))
	r.Use(middleware.LimitBody(maxRequestBodyBytes))

	r.NotFound(handlers.NotFound)
	r.MethodNotAllowed(handlers.MethodNotAllowed)

	r.Get("/healthz", handlers.Healthz)
	r.Get("/readyz", handlers.Readyz(db))

	r.Route("/v1", func(r chi.Router) {
		r.Post("/users", h.CreateUser)
		r.Post("/login", h.Login)

		r.Group(func(r chi.Router) {
			r.Use(middleware.RequireAuth(jwtSecret))

			r.Get("/users/me", h.GetMe)
			r.Post("/chats", h.CreateChat)
			r.Get("/chats", h.ListChats)

			r.Post("/messages", h.CreateMessage)
			r.Get("/messages/{chatID}", h.ListMessages)
		})
	})

	return r
}
