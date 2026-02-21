package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RDB wraps a Redis client with identity-specific operations (rate limiting / lockout).
type RDB struct {
	c *redis.Client
}

// NewRDB parses the Redis URL and returns a connected client.
func NewRDB(url string) (*RDB, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("parsing Redis URL: %w", err)
	}
	return &RDB{c: redis.NewClient(opts)}, nil
}

// Close closes the Redis connection.
func (r *RDB) Close() error {
	return r.c.Close()
}

func totpAttemptsKey(userID string) string { return "identity:totp_attempts:" + userID }
func totpLockedKey(userID string) string   { return "identity:totp_locked:" + userID }

// IsLocked returns true if the user's TOTP is currently locked out.
func (r *RDB) IsLocked(ctx context.Context, userID string) (bool, error) {
	n, err := r.c.Exists(ctx, totpLockedKey(userID)).Result()
	return n > 0, err
}

// IncrAttempts records a failed TOTP attempt.
// If the attempt count reaches maxAttempts, the account is locked for lockoutDuration.
func (r *RDB) IncrAttempts(ctx context.Context, userID string,
	window time.Duration, maxAttempts int, lockoutDuration time.Duration,
) error {
	key := totpAttemptsKey(userID)
	count, err := r.c.Incr(ctx, key).Result()
	if err != nil {
		return err
	}
	// Set sliding expiry on first increment.
	if count == 1 {
		r.c.Expire(ctx, key, window) //nolint:errcheck
	}
	// Trigger lockout when threshold is reached.
	if int(count) >= maxAttempts {
		r.c.Set(ctx, totpLockedKey(userID), 1, lockoutDuration) //nolint:errcheck
	}
	return nil
}

// ClearAttempts deletes the attempt counter and lockout key (called on successful auth).
func (r *RDB) ClearAttempts(ctx context.Context, userID string) error {
	return r.c.Del(ctx, totpAttemptsKey(userID), totpLockedKey(userID)).Err()
}
