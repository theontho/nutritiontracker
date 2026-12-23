package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/theontho/nutritiontracker/internal/config"
	"github.com/theontho/nutritiontracker/internal/db"
)

func TestAuthMiddleware(t *testing.T) {
	ctx := context.Background()
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := db.InitSchema(ctx, conn, 1); err != nil {
		t.Fatal(err)
	}
	_, err = conn.ExecContext(ctx, "INSERT INTO users (id, name, token_hash) VALUES (2, 'Alice', ?)", TokenHash("alice-token"))
	if err != nil {
		t.Fatal(err)
	}

	s := config.DefaultSettings()
	s.BearerToken = "admin-token"
	s.LocalBearerToken = "local-token"
	s.MultiUserEnabled = true

	a := &Authenticator{Settings: s, DB: conn, TrustProxies: true}
	var gotUser int64
	var gotAdmin bool
	handler := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = UserID(r.Context())
		gotAdmin = IsAdmin(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Missing token -> 401
	req := httptest.NewRequest(http.MethodGet, "/foods", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	// 2. Admin token -> user 1, admin true
	req = httptest.NewRequest(http.MethodGet, "/foods", nil)
	req.RemoteAddr = "100.64.0.1:1234"
	req.Header.Set("Authorization", "Bearer admin-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotUser != 1 || !gotAdmin {
		t.Fatalf("admin auth failed: code=%d user=%d admin=%v", rec.Code, gotUser, gotAdmin)
	}

	// 3. Local token from loopback -> user 1, admin false
	req = httptest.NewRequest(http.MethodGet, "/foods", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("Authorization", "Bearer local-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotUser != 1 || gotAdmin {
		t.Fatalf("local loopback auth failed: code=%d user=%d admin=%v", rec.Code, gotUser, gotAdmin)
	}

	// 4. Local token via proxied remote IP -> 401
	req = httptest.NewRequest(http.MethodGet, "/foods", nil)
	req.RemoteAddr = "127.0.0.1:1234"
	req.Header.Set("X-Forwarded-For", "100.64.0.9")
	req.Header.Set("Authorization", "Bearer local-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for proxied local token, got %d", rec.Code)
	}

	// 5. User token -> user 2, admin false
	req = httptest.NewRequest(http.MethodGet, "/foods", nil)
	req.RemoteAddr = "100.64.0.9:4321"
	req.Header.Set("Authorization", "Bearer alice-token")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || gotUser != 2 || gotAdmin {
		t.Fatalf("user token auth failed: code=%d user=%d admin=%v", rec.Code, gotUser, gotAdmin)
	}
}
