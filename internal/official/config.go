package official

import (
	"os"
	"strconv"
)

// Config holds all configuration for the official API service.
type Config struct {
	Addr        string
	DatabaseURL string
	NATSURL     string

	// Storage (S3-compatible: MinIO for dev, AWS S3 / R2 / B2 for production).
	StorageEndpoint      string // internal endpoint for server-side ops (DELETE)
	StoragePublicBaseURL string // public endpoint used in presigned URLs returned to clients
	StorageBucket        string
	StorageAccessKey     string
	StorageSecretKey     string
	StorageRegion        string // "us-east-1" works for MinIO (region-agnostic)
}

// ConfigFromEnv loads Config from environment variables.
func ConfigFromEnv() Config {
	return Config{
		Addr:        envStr("OFFICIAL_ADDR", ":8080"),
		DatabaseURL: envStr("DATABASE_URL", "postgres://twopointo:devpassword@localhost:5432/twopointo?sslmode=disable"),
		NATSURL:     envStr("NATS_URL", "nats://localhost:4222"),

		StorageEndpoint:      envStr("STORAGE_ENDPOINT", "http://localhost:9000"),
		StoragePublicBaseURL: envStr("STORAGE_PUBLIC_BASE_URL", "http://localhost:9000"),
		StorageBucket:        envStr("STORAGE_BUCKET", "twopointo"),
		StorageAccessKey:     envStr("STORAGE_ACCESS_KEY", "twopointo"),
		StorageSecretKey:     envStr("STORAGE_SECRET_KEY", "devpassword"),
		StorageRegion:        envStr("STORAGE_REGION", "us-east-1"),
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
