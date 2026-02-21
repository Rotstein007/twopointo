package identity

import (
	"os"
	"strconv"
	"time"
)

// Config holds all configuration for the identity service.
type Config struct {
	Addr        string
	DatabaseURL string
	RedisURL    string

	// JWT
	JWTIssuer       string
	AccessTokenTTL  time.Duration
	PartialTokenTTL time.Duration
	RefreshTokenTTL time.Duration

	// RSA private key PEM file path.
	// If empty, an ephemeral key is generated at startup (dev only).
	RSAPrivateKeyFile string

	// TOTP lockout (D-02, Option A: 5 attempts / 10-min window / 15-min lockout)
	TOTPMaxAttempts     int
	TOTPAttemptWindow   time.Duration
	TOTPLockoutDuration time.Duration
}

// ConfigFromEnv loads Config from environment variables.
func ConfigFromEnv() Config {
	return Config{
		Addr:              envStr("IDENTITY_ADDR", ":8081"),
		DatabaseURL:       envStr("DATABASE_URL", "postgres://twopointo:devpassword@localhost:5432/twopointo?sslmode=disable"),
		RedisURL:          envStr("REDIS_URL", "redis://localhost:6379/0"),
		JWTIssuer:         envStr("JWT_ISSUER", "https://id.twopointo.app"),
		AccessTokenTTL:    envDuration("JWT_ACCESS_TTL", 900),
		PartialTokenTTL:   envDuration("JWT_PARTIAL_TTL", 300),
		RefreshTokenTTL:   envDuration("JWT_REFRESH_TTL", 2592000),
		RSAPrivateKeyFile: os.Getenv("IDENTITY_RSA_PRIVATE_KEY_FILE"),
		TOTPMaxAttempts:   envInt("TOTP_MAX_ATTEMPTS", 5),
		TOTPAttemptWindow:   envDuration("TOTP_ATTEMPT_WINDOW", 600),
		TOTPLockoutDuration: envDuration("TOTP_LOCKOUT_DURATION", 900),
	}
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

func envDuration(key string, defSecs int) time.Duration {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return time.Duration(n) * time.Second
		}
	}
	return time.Duration(defSecs) * time.Second
}
