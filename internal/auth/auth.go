package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strings"

	"github.com/theontho/nutritiontracker/internal/config"
)

type ctxKey int

const (
	ctxKeyUserID ctxKey = iota + 1
	ctxKeyIsAdmin
)

// Authenticator enforces bearer token and multi-user rules on HTTP requests.
type Authenticator struct {
	Settings     config.Settings
	DB           *sql.DB
	TrustProxies bool
}

// TokenHash returns the lowercase hex SHA-256 digest stored in users.token_hash.
func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// UserID returns the authenticated user's ID from the request context.
func UserID(ctx context.Context) int64 {
	if v, ok := ctx.Value(ctxKeyUserID).(int64); ok {
		return v
	}
	return 1
}

// IsAdmin returns whether the authenticated caller has admin privileges.
func IsAdmin(ctx context.Context) bool {
	if v, ok := ctx.Value(ctxKeyIsAdmin).(bool); ok {
		return v
	}
	return false
}

// WithIdentity attaches user ID and admin flag to a context (useful in tests).
func WithIdentity(ctx context.Context, userID int64, isAdmin bool) context.Context {
	ctx = context.WithValue(ctx, ctxKeyUserID, userID)
	return context.WithValue(ctx, ctxKeyIsAdmin, isAdmin)
}

// Middleware authenticates incoming requests and populates UserID and IsAdmin on the context.
func (a *Authenticator) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, hasBearer := extractBearerToken(r.Header.Get("Authorization"))

		if hasBearer && a.Settings.LocalBearerToken != "" && constantTimeEqual(token, a.Settings.LocalBearerToken) {
			if !a.isLoopbackRequest(r) {
				writeAuthError(w, http.StatusUnauthorized, "Invalid or missing bearer token")
				return
			}
			ctx := WithIdentity(r.Context(), a.Settings.DefaultUserID, false)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		if a.Settings.BearerToken == "" {
			ctx := WithIdentity(r.Context(), a.Settings.DefaultUserID, false)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		if !hasBearer {
			writeAuthError(w, http.StatusUnauthorized, "Invalid or missing bearer token")
			return
		}

		if constantTimeEqual(token, a.Settings.BearerToken) {
			ctx := WithIdentity(r.Context(), a.Settings.DefaultUserID, a.Settings.MultiUserEnabled)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		if !a.Settings.MultiUserEnabled {
			writeAuthError(w, http.StatusUnauthorized, "Invalid or missing bearer token")
			return
		}

		var uid int64
		err := a.DB.QueryRowContext(
			r.Context(),
			"SELECT id FROM users WHERE token_hash = ?",
			TokenHash(token),
		).Scan(&uid)
		if err != nil {
			writeAuthError(w, http.StatusUnauthorized, "Invalid or missing bearer token")
			return
		}

		ctx := WithIdentity(r.Context(), uid, false)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireMultiUser rejects requests with 404 when multi-user mode is disabled.
func (a *Authenticator) RequireMultiUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Settings.MultiUserEnabled {
			writeAuthError(w, http.StatusNotFound, "Multi-user mode is disabled")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireAdmin rejects non-admin callers with 403.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsAdmin(r.Context()) {
			writeAuthError(w, http.StatusForbidden, "Admin access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func extractBearerToken(header string) (string, bool) {
	if header == "" {
		return "", false
	}
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (a *Authenticator) isLoopbackRequest(r *http.Request) bool {
	peerHost := extractHost(r.RemoteAddr)
	peerAddr, err := netip.ParseAddr(peerHost)
	if err != nil || !peerAddr.IsLoopback() {
		return false
	}
	// When behind a loopback reverse proxy (like Tailscale Serve with --proxy-headers),
	// check X-Forwarded-For so proxied non-loopback requests cannot use the local token.
	if a.TrustProxies {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			clientIP := strings.TrimSpace(parts[len(parts)-1])
			addr, err := netip.ParseAddr(clientIP)
			if err != nil || !addr.IsLoopback() {
				return false
			}
		}
	}
	return true
}

func extractHost(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err == nil {
		return host
	}
	return remoteAddr
}

func writeAuthError(w http.ResponseWriter, status int, detail string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}
