package app

import (
	"context"
	"net/http"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/auth"
	"github.com/Himanxu05/changeboard/server/internal/changes"
	"github.com/Himanxu05/changeboard/server/internal/config"
	"github.com/Himanxu05/changeboard/server/internal/httpx"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"github.com/Himanxu05/changeboard/server/internal/web"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// New builds the full HTTP handler with security headers, rate limiting, and all API routes.
func New(client *mongo.Client, db *mongo.Database, cfg config.Config) http.Handler {
	mux := http.NewServeMux()
	tokens := auth.NewTokenManager(cfg.JWTSecret, cfg.JWTTTLSeconds)
	loginLimiter := httpx.NewRateLimiter(20, 15*time.Minute)

	usersCol := db.Collection("users")
	changesCol := db.Collection("changes")
	svc := changes.NewService(changesCol)

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := client.Ping(ctx, nil); err != nil {
			httpx.WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "db_unavailable"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	auth.RegisterRoutes(mux, usersCol, tokens, loginLimiter)
	users.RegisterRoutes(mux, usersCol, tokens.RequireRole(users.RoleAdmin))
	changes.RegisterRoutes(mux, svc, tokens.RequireAuth)
	web.RegisterRoutes(mux, usersCol, svc, tokens)

	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusNotFound, map[string]string{"error": "Not found"})
	})

	return httpx.SecurityHeaders(mux)
}
