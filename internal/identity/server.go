package identity

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"
)

// Server wires all identity dependencies and exposes an HTTP server.
type Server struct {
	cfg     Config
	handler *Handler
	store   *Store
	rdb     *RDB
	logger  *slog.Logger
}

// NewServer initialises the identity server from the given Config.
// Connects to Postgres and Redis, loads/generates RSA keys.
func NewServer(cfg Config) (*Server, error) {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	ctx := context.Background()

	store, err := NewStore(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}

	rdb, err := NewRDB(cfg.RedisURL)
	if err != nil {
		store.Close()
		return nil, fmt.Errorf("redis: %w", err)
	}

	keys, err := LoadOrGenerateKeys(cfg.RSAPrivateKeyFile)
	if err != nil {
		store.Close()
		_ = rdb.Close()
		return nil, fmt.Errorf("RSA keys: %w", err)
	}

	if cfg.RSAPrivateKeyFile == "" {
		logger.Warn("using ephemeral RSA key — all JWTs are invalidated on restart; NOT suitable for production")
	}
	logger.Info("identity service ready", "kid", keys.KID)

	h := newHandler(cfg, store, rdb, keys)
	return &Server{cfg: cfg, handler: h, store: store, rdb: rdb, logger: logger}, nil
}

// Close releases database and Redis connections.
func (s *Server) Close() {
	s.store.Close()
	_ = s.rdb.Close()
}

// Run starts the HTTP server and blocks until ctx is cancelled or a fatal error occurs.
func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()

	// Auth endpoints
	mux.HandleFunc("GET /health", s.handler.Health)
	mux.HandleFunc("GET /auth/jwks", s.handler.JWKS)
	mux.HandleFunc("POST /auth/register", s.handler.Register)
	mux.HandleFunc("POST /auth/login", s.handler.Login)
	mux.HandleFunc("POST /auth/2fa/setup", s.handler.Setup2FA)
	mux.HandleFunc("POST /auth/2fa/verify", s.handler.Verify2FA)
	mux.HandleFunc("POST /auth/2fa/recovery/confirm", s.handler.ConfirmRecovery)
	mux.HandleFunc("POST /auth/token/refresh", s.handler.RefreshToken)
	mux.HandleFunc("POST /auth/logout", s.handler.Logout)

	srv := &http.Server{
		Addr:         s.cfg.Addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	s.logger.Info("identity service listening", "addr", s.cfg.Addr)

	// Graceful shutdown on context cancellation.
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			s.logger.Error("graceful shutdown error", "error", err)
		}
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
