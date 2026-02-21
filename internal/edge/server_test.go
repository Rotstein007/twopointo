package edge

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	gojwt "github.com/golang-jwt/jwt/v5"
)

// newTestEdgeServer creates an Edge Server wired to the given upstream URLs.
// The returned RSA private key can be used to mint valid test JWTs.
// No real NATS/DB/network connections are made.
func newTestEdgeServer(t *testing.T, identityURL, officialURL string, allowedOrigins []string) (*Server, *rsa.PrivateKey) {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}

	identityTarget, _ := url.Parse(identityURL)
	officialTarget, _ := url.Parse(officialURL)

	// Pre-seed the JWKS cache so tests don't need a live identity service.
	cache := &JWKSCache{ttl: time.Hour}
	cache.key = &key.PublicKey
	cache.fetchedAt = time.Now()

	s := &Server{
		cfg:                Config{AllowedOrigins: allowedOrigins},
		jwks:               cache,
		identityProxy:      http.StripPrefix("/id", makeReverseProxy(identityTarget, true)),
		officialProxy:      http.StripPrefix("/api", makeReverseProxy(officialTarget, false)),
		officialAssetProxy: makeReverseProxy(officialTarget, false),
		logger:             slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	return s, key
}

// makeTestJWT signs a full-scope access token for the given subject.
func makeTestJWT(t *testing.T, key *rsa.PrivateKey, subject string) string {
	t.Helper()
	cl := claims{
		Scope: "api",
		RegisteredClaims: gojwt.RegisteredClaims{
			Subject:   subject,
			ExpiresAt: gojwt.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  gojwt.NewNumericDate(time.Now()),
		},
	}
	tok, err := gojwt.NewWithClaims(gojwt.SigningMethodRS256, cl).SignedString(key)
	if err != nil {
		t.Fatalf("sign test JWT: %v", err)
	}
	return tok
}

// ---- tests ----

func TestProxy_IdentityPathStripping(t *testing.T) {
	var gotPath string
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, _ := newTestEdgeServer(t, identity.URL, official.URL, nil)
	h := s.buildHandler()

	req := httptest.NewRequest(http.MethodGet, "/id/auth/jwks", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if gotPath != "/auth/jwks" {
		t.Errorf("identity upstream: expected path /auth/jwks, got %q", gotPath)
	}
}

func TestProxy_OfficialPathStripping(t *testing.T) {
	var gotPath string
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, key := newTestEdgeServer(t, identity.URL, official.URL, nil)
	h := s.buildHandler()

	tok := makeTestJWT(t, key, "user42")
	req := httptest.NewRequest(http.MethodGet, "/api/me/servers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code == http.StatusUnauthorized {
		t.Fatalf("unexpected 401 — JWT validation failed")
	}
	if gotPath != "/me/servers" {
		t.Errorf("official upstream: expected path /me/servers, got %q", gotPath)
	}
}

func TestProxy_AuthHeaderForwardedToIdentity(t *testing.T) {
	var gotAuth string
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, _ := newTestEdgeServer(t, identity.URL, official.URL, nil)
	h := s.buildHandler()

	req := httptest.NewRequest(http.MethodPost, "/id/auth/token/refresh", nil)
	req.Header.Set("Authorization", "Bearer some-refresh-token")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if gotAuth != "Bearer some-refresh-token" {
		t.Errorf("identity upstream: expected Authorization forwarded, got %q", gotAuth)
	}
}

func TestProxy_AuthHeaderStrippedFromOfficial(t *testing.T) {
	var gotAuth string
	var gotUserID string
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotUserID = r.Header.Get("X-User-ID")
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, key := newTestEdgeServer(t, identity.URL, official.URL, nil)
	h := s.buildHandler()

	tok := makeTestJWT(t, key, "user99")
	req := httptest.NewRequest(http.MethodGet, "/api/me/servers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if gotAuth != "" {
		t.Errorf("official upstream: Authorization should be stripped, got %q", gotAuth)
	}
	if gotUserID != "user99" {
		t.Errorf("official upstream: expected X-User-ID=user99, got %q", gotUserID)
	}
}

func TestCORS_PreflightAllowedOrigin(t *testing.T) {
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, _ := newTestEdgeServer(t, identity.URL, official.URL, []string{"http://localhost:5173"})
	h := s.buildHandler()

	req := httptest.NewRequest(http.MethodOptions, "/api/me/servers", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Errorf("expected 204, got %d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("expected ACAO header 'http://localhost:5173', got %q", got)
	}
	if got := rec.Header().Get("Access-Control-Allow-Methods"); got == "" {
		t.Error("expected Access-Control-Allow-Methods header to be set")
	}
}

// TestAuthMiddleware_DeletedUser_Returns401 verifies that a valid JWT whose
// subject no longer exists in the database is rejected with 401.
func TestAuthMiddleware_DeletedUser_Returns401(t *testing.T) {
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	s, key := newTestEdgeServer(t, identity.URL, official.URL, nil)
	// Inject stub: user does not exist (simulates a deleted account).
	s.checkUserExists = func(_ context.Context, _ string) (bool, error) {
		return false, nil
	}
	h := s.buildHandler()

	tok := makeTestJWT(t, key, "deleted-user-id")
	req := httptest.NewRequest(http.MethodGet, "/api/me/servers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for deleted user, got %d", rec.Code)
	}
}

// TestAuthMiddleware_DBError_FailsOpen verifies that a DB error during the
// user-existence check does not block a valid JWT — it fails open with a warning.
func TestAuthMiddleware_DBError_FailsOpen(t *testing.T) {
	var gotPath string
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()

	s, key := newTestEdgeServer(t, identity.URL, official.URL, nil)
	// Inject stub: DB error (connection lost, etc.).
	s.checkUserExists = func(_ context.Context, _ string) (bool, error) {
		return false, errors.New("connection refused")
	}
	h := s.buildHandler()

	tok := makeTestJWT(t, key, "user42")
	req := httptest.NewRequest(http.MethodGet, "/api/me/servers", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code == http.StatusUnauthorized {
		t.Error("expected request to pass through on DB error (fail-open), got 401")
	}
	if gotPath != "/me/servers" {
		t.Errorf("expected request forwarded to official, got path %q", gotPath)
	}
}

func TestCORS_PreflightDisallowedOrigin(t *testing.T) {
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer identity.Close()
	official := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer official.Close()

	s, _ := newTestEdgeServer(t, identity.URL, official.URL, []string{"http://localhost:5173"})
	h := s.buildHandler()

	req := httptest.NewRequest(http.MethodOptions, "/api/me/servers", nil)
	req.Header.Set("Origin", "http://evil.example.com")
	req.Header.Set("Access-Control-Request-Method", "GET")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("disallowed origin: ACAO header should be absent, got %q", got)
	}
}
