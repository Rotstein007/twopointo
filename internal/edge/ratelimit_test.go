package edge

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testLogger(t *testing.T) *slog.Logger {
	t.Helper()
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestRateLimiter_AllowsWithinLimit(t *testing.T) {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)} // no background goroutine in test
	limit := 5
	for i := 0; i < limit; i++ {
		if !rl.allow("key", limit, time.Minute) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
}

func TestRateLimiter_BlocksOverLimit(t *testing.T) {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)}
	limit := 3
	for i := 0; i < limit; i++ {
		rl.allow("key", limit, time.Minute) //nolint:errcheck
	}
	if rl.allow("key", limit, time.Minute) {
		t.Fatal("request over limit should be blocked")
	}
}

func TestRateLimiter_ResetsAfterWindow(t *testing.T) {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)}
	// Exhaust the bucket with a 1 ms window.
	rl.allow("key", 1, time.Millisecond) //nolint:errcheck
	rl.allow("key", 1, time.Millisecond) // over limit with 1 ms window

	time.Sleep(5 * time.Millisecond) // window expires

	if !rl.allow("key", 1, time.Millisecond) {
		t.Fatal("request should be allowed after window resets")
	}
}

func TestRateLimiter_IndependentKeys(t *testing.T) {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)}
	// Exhaust key A.
	rl.allow("A", 1, time.Minute) //nolint:errcheck
	if rl.allow("A", 1, time.Minute) {
		t.Fatal("A should be blocked")
	}
	// Key B is unaffected.
	if !rl.allow("B", 1, time.Minute) {
		t.Fatal("B should still be allowed")
	}
}

func TestRateLimitMiddleware_Returns429(t *testing.T) {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)}

	var called bool
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})

	s := &Server{logger: testLogger(t)}
	handler := s.rateLimitMiddleware(rl, "test", 1, time.Minute, next)

	// First request: allowed.
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/test", nil)
	r.RemoteAddr = "127.0.0.1:12345"
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("first request: expected 200, got %d", w.Code)
	}
	if !called {
		t.Fatal("next handler should have been called on first request")
	}

	// Second request: over limit → 429.
	called = false
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, r)
	if w2.Code != http.StatusTooManyRequests {
		t.Fatalf("second request: expected 429, got %d", w2.Code)
	}
	if called {
		t.Fatal("next handler must NOT be called on rate-limited request")
	}
	if w2.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header should be set on 429")
	}
}
