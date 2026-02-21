package edge

import (
	"os"
	"strings"
)

// Config holds all configuration for the Edge proxy service.
type Config struct {
	Addr           string   // listening address, e.g. ":60420"
	IdentityURL    string   // identity service base URL
	OfficialURL    string   // official API base URL
	NATSURL        string   // NATS server URL for WS hub event subscription
	DatabaseURL    string   // PostgreSQL DSN for hub membership checks
	AllowedOrigins []string // CORS allowed origins (DEV_ALLOWED_ORIGINS CSV)
}

// ConfigFromEnv loads Config from environment variables.
func ConfigFromEnv() Config {
	return Config{
		Addr:           envStr("EDGE_ADDR", ":60420"),
		IdentityURL:    envStr("IDENTITY_URL", "http://localhost:8081"),
		OfficialURL:    envStr("OFFICIAL_URL", "http://localhost:8080"),
		NATSURL:        envStr("NATS_URL", "nats://localhost:4222"),
		DatabaseURL:    envStr("DATABASE_URL", ""),
		AllowedOrigins: envCSV("DEV_ALLOWED_ORIGINS", "http://localhost:5173"),
	}
}

func envStr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envCSV(key, def string) []string {
	v := os.Getenv(key)
	if v == "" {
		v = def
	}
	var out []string
	for _, s := range strings.Split(v, ",") {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}
