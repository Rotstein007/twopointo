package edge

import (
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/twopointo/server/internal/shared"
)

// rateLimiter is a simple fixed-window in-memory rate limiter.
// Each unique key gets a counter that resets after `period`.
// It is safe for concurrent use.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rlBucket
}

type rlBucket struct {
	count   int
	resetAt time.Time
}

func newRateLimiter() *rateLimiter {
	rl := &rateLimiter{buckets: make(map[string]*rlBucket)}
	// Background goroutine cleans up expired buckets to prevent unbounded growth.
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for range t.C {
			rl.cleanup()
		}
	}()
	return rl
}

// allow returns true if the key is within the limit for the current window.
func (rl *rateLimiter) allow(key string, limit int, period time.Duration) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	b, ok := rl.buckets[key]
	if !ok || now.After(b.resetAt) {
		rl.buckets[key] = &rlBucket{count: 1, resetAt: now.Add(period)}
		return true
	}
	if b.count >= limit {
		return false
	}
	b.count++
	return true
}

func (rl *rateLimiter) cleanup() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	for k, b := range rl.buckets {
		if now.After(b.resetAt) {
			delete(rl.buckets, k)
		}
	}
}

// clientIP extracts the bare IP from r.RemoteAddr (strips port).
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// rateLimitMiddleware wraps next with a fixed-window rate limit keyed by
// `<bucket>:<ip>`. On exceeding the limit it returns 429 and sets Retry-After.
func (s *Server) rateLimitMiddleware(rl *rateLimiter, bucket string, limit int, period time.Duration, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		key := bucket + ":" + ip
		if !rl.allow(key, limit, period) {
			s.logger.Warn("rate limit exceeded", "bucket", bucket, "ip", ip)
			w.Header().Set("Retry-After", fmt.Sprintf("%.0f", period.Seconds()))
			shared.WriteError(w, http.StatusTooManyRequests, "rate_limit_exceeded",
				"too many requests — please try again later")
			return
		}
		next.ServeHTTP(w, r)
	})
}
