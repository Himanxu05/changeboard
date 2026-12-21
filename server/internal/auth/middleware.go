package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/Himanxu05/changeboard/server/internal/httpx"
	"github.com/Himanxu05/changeboard/server/internal/users"
)

type ctxKey struct{}

// CurrentUser extracts the authenticated user from the request context.
func CurrentUser(r *http.Request) (AuthUser, bool) {
	u, ok := r.Context().Value(ctxKey{}).(AuthUser)
	return u, ok
}

// RequireAuth verifies the Bearer JWT and attaches the AuthUser to the context.
func (m *TokenManager) RequireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		parts := strings.SplitN(header, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" || parts[1] == "" {
			httpx.WriteErr(w, httpx.Err(http.StatusUnauthorized, "Missing bearer token"))
			return
		}
		u, err := m.Verify(parts[1])
		if err != nil {
			httpx.WriteErr(w, httpx.Err(http.StatusUnauthorized, "Invalid or expired token"))
			return
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, u)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRole wraps RequireAuth and enforces membership in one of roles.
func (m *TokenManager) RequireRole(roles ...users.Role) func(http.HandlerFunc) http.Handler {
	return func(next http.HandlerFunc) http.Handler {
		return m.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
			u, ok := CurrentUser(r)
			if !ok || !slices.Contains(roles, u.Role) {
				httpx.WriteErr(w, httpx.Err(http.StatusForbidden, "Insufficient role"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
