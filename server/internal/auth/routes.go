package auth

import (
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/Himanxu05/changeboard/server/internal/httpx"
	"github.com/Himanxu05/changeboard/server/internal/users"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"golang.org/x/crypto/bcrypt"
)

// RegisterRoutes mounts /api/auth endpoints.
func RegisterRoutes(mux *http.ServeMux, col *mongo.Collection, tokens *TokenManager, loginLimiter *httpx.RateLimiter) {
	mux.HandleFunc("POST /api/auth/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
			Name     string `json:"name"`
		}
		if err := httpx.DecodeJSON(w, r, &body, 100*1024); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		name := strings.TrimSpace(body.Name)
		if _, err := mail.ParseAddress(email); err != nil || len(body.Password) < 8 || len(body.Password) > 128 || len(name) < 1 || len(name) > 100 {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid request"))
			return
		}
		count, err := col.CountDocuments(r.Context(), bson.D{{Key: "email", Value: email}})
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		if count > 0 {
			httpx.WriteErr(w, httpx.Err(http.StatusConflict, "Email already registered"))
			return
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), 10)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		now := time.Now().UTC()
		doc := users.User{
			ID:           bson.NewObjectID(),
			Email:        email,
			Name:         name,
			PasswordHash: string(hash),
			Role:         users.RoleRequester,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if _, err := col.InsertOne(r.Context(), doc); err != nil {
			if mongo.IsDuplicateKeyError(err) {
				httpx.WriteErr(w, httpx.Err(http.StatusConflict, "Email already registered"))
				return
			}
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, doc.ToView())
	})

	loginHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := httpx.DecodeJSON(w, r, &body, 100*1024); err != nil {
			httpx.WriteErr(w, err)
			return
		}
		email := strings.ToLower(strings.TrimSpace(body.Email))
		if _, err := mail.ParseAddress(email); err != nil || len(body.Password) < 8 || len(body.Password) > 128 {
			httpx.WriteErr(w, httpx.Err(http.StatusBadRequest, "Invalid request"))
			return
		}
		var u users.User
		err := col.FindOne(r.Context(), bson.D{{Key: "email", Value: email}}).Decode(&u)
		if err != nil || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(body.Password)) != nil {
			httpx.WriteErr(w, httpx.Err(http.StatusUnauthorized, "Invalid email or password"))
			return
		}
		authUser := AuthUser{ID: u.ID.Hex(), Role: u.Role, Name: u.Name}
		tok, err := tokens.Sign(authUser)
		if err != nil {
			httpx.WriteErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"token": tok, "user": authUser})
	})
	mux.Handle("POST /api/auth/login", loginLimiter.Middleware(loginHandler))

	mux.Handle("GET /api/auth/me", tokens.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, _ := CurrentUser(r)
		httpx.WriteJSON(w, http.StatusOK, u)
	}))
}
