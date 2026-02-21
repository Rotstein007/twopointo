package edge

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	natsgo "github.com/nats-io/nats.go"

	"github.com/twopointo/server/internal/hub"
	"github.com/twopointo/server/internal/natsclient"
	"github.com/twopointo/server/internal/shared"
)

// userExistsFn checks whether a user ID is present and not deleted in the database.
// Returns (false, nil) for a deleted or unknown user.
// A nil value means the check is disabled (no DB configured at startup).
type userExistsFn func(ctx context.Context, userID string) (bool, error)

// Server is the Edge gateway: routes /id/* to the identity service (no auth),
// /api/* to the official service (JWT validated, X-User-ID injected), /assets/*
// to the official service (public, no auth), and /ws to the WebSocket realtime hub.
type Server struct {
	cfg                Config
	jwks               *JWKSCache
	identityProxy      http.Handler // /id/* → identity (auth header forwarded unchanged)
	officialProxy      http.Handler // /api/* → official (auth validated, X-User-ID injected)
	officialAssetProxy http.Handler // /assets/* → official (public, no auth, no prefix strip)
	hub                *hub.Hub     // may be nil if NATS/DB are unavailable
	nc                 *natsgo.Conn // may be nil
	userDB             *pgxpool.Pool // held for Close(); logic lives in checkUserExists
	checkUserExists    userExistsFn  // nil = disabled; set when DatabaseURL is configured
	logger             *slog.Logger
}

// NewServer initialises the Edge server from Config.
func NewServer(cfg Config) (*Server, error) {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	identityURL, err := url.Parse(cfg.IdentityURL)
	if err != nil {
		return nil, fmt.Errorf("parsing identity URL %q: %w", cfg.IdentityURL, err)
	}
	officialURL, err := url.Parse(cfg.OfficialURL)
	if err != nil {
		return nil, fmt.Errorf("parsing official URL %q: %w", cfg.OfficialURL, err)
	}

	// /id/* → identity: pass Authorization through (needed for refresh, logout, etc.).
	// http.StripPrefix strips "/id" so the identity service sees the bare path.
	identityProxy := http.StripPrefix("/id", makeReverseProxy(identityURL, true))

	// /api/* → official: Authorization is removed; authMiddleware injects X-User-ID.
	officialProxy := http.StripPrefix("/api", makeReverseProxy(officialURL, false))

	// /assets/* → official: public, no auth, no prefix stripping.
	// The path /assets/{token} is passed through as-is to Official.
	officialAssetProxy := makeReverseProxy(officialURL, false)

	jwks := NewJWKSCache(cfg.IdentityURL)
	if _, err := jwks.GetKey(); err != nil {
		// Non-fatal: identity may not be up yet; cache will be populated on first request.
		logger.Warn("JWKS pre-warm failed (identity not up yet?)", "error", err)
	}

	// NATS + Hub for WebSocket realtime (non-fatal if unavailable).
	var h *hub.Hub
	var nc *natsgo.Conn
	if cfg.NATSURL != "" && cfg.DatabaseURL != "" {
		var natsErr error
		nc, natsErr = natsclient.Connect(cfg.NATSURL)
		if natsErr != nil {
			logger.Warn("NATS unavailable; /ws disabled", "error", natsErr)
		} else {
			js, streamErr := natsclient.SetupStream(nc)
			if streamErr != nil {
				logger.Warn("NATS stream setup failed; /ws disabled", "error", streamErr)
				nc.Close()
				nc = nil
			} else {
				db, dbErr := pgxpool.New(context.Background(), cfg.DatabaseURL)
				if dbErr != nil {
					logger.Warn("DB connect for hub failed; /ws disabled", "error", dbErr)
					nc.Close()
					nc = nil
				} else {
					h = hub.New(nc, js, db, logger)
				}
			}
		}
	}

	// User-existence check: after JWT validation, confirm the subject still exists in
	// the DB. This makes deleted accounts receive 401 immediately rather than passing
	// through to Official with a valid-but-stale token.
	// Non-fatal: if the DB is unreachable at startup, the check is skipped.
	var userDB *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		pool, dbErr := pgxpool.New(context.Background(), cfg.DatabaseURL)
		if dbErr != nil {
			logger.Warn("user-existence DB pool failed; deleted accounts may pass JWT auth", "error", dbErr)
		} else {
			userDB = pool
			logger.Info("user-existence check enabled")
		}
	}

	return &Server{
		cfg:                cfg,
		jwks:               jwks,
		identityProxy:      identityProxy,
		officialProxy:      officialProxy,
		officialAssetProxy: officialAssetProxy,
		hub:                h,
		nc:                 nc,
		userDB:             userDB,
		checkUserExists:    makeUserExistsFn(userDB),
		logger:             logger,
	}, nil
}

// makeUserExistsFn returns a userExistsFn backed by pool, or nil if pool is nil.
func makeUserExistsFn(pool *pgxpool.Pool) userExistsFn {
	if pool == nil {
		return nil
	}
	return func(ctx context.Context, userID string) (bool, error) {
		var exists bool
		err := pool.QueryRow(ctx,
			"SELECT EXISTS(SELECT 1 FROM users WHERE id = $1 AND deleted_at IS NULL)",
			userID,
		).Scan(&exists)
		return exists, err
	}
}

// buildHandler constructs the root http.Handler. Extracted from Run so tests
// can exercise routing logic without starting a real TCP listener.
func (s *Server) buildHandler() http.Handler {
	mux := http.NewServeMux()

	// Local endpoints (no proxying).
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /ws", s.handleWS)

	// Rate limiter (in-memory fixed window; shared across all limited routes).
	// Defaults: auth endpoints — 10 req/min per IP; invite/join — 10/min; uploads — 30/min.
	rl := newRateLimiter()
	const min = time.Minute

	// Specific rate-limited identity endpoints (more specific than the /id/ catch-all).
	mux.Handle("POST /id/auth/login",
		s.rateLimitMiddleware(rl, "login", 10, min, s.identityProxy))
	mux.Handle("POST /id/auth/2fa/verify",
		s.rateLimitMiddleware(rl, "2fa_verify", 10, min, s.identityProxy))

	// /id/* → identity service (unauthenticated; register, login, JWKS, etc.)
	mux.Handle("/id/", s.identityProxy)

	// Specific rate-limited API endpoints (more specific than the /api/ catch-all).
	mux.Handle("POST /api/servers/{id}/invites",
		s.rateLimitMiddleware(rl, "invite_create", 10, min, s.authMiddleware(s.officialProxy)))
	mux.Handle("POST /api/invites/{code}/join",
		s.rateLimitMiddleware(rl, "invite_join", 10, min, s.authMiddleware(s.officialProxy)))
	mux.Handle("POST /api/assets/upload",
		s.rateLimitMiddleware(rl, "asset_upload", 30, min, s.authMiddleware(s.officialProxy)))

	// /api/* → official service (requires full-scope JWT).
	mux.Handle("/api/", s.authMiddleware(s.officialProxy))

	// /assets/* → official service (public asset resolver, no auth required).
	mux.Handle("/assets/", s.officialAssetProxy)

	return corsMiddleware(s.cfg.AllowedOrigins, mux)
}

// Run starts the Edge HTTP server and blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	srv := &http.Server{
		Addr:         s.cfg.Addr,
		Handler:      s.buildHandler(),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	s.logger.Info("edge service listening", "addr", s.cfg.Addr)

	if s.hub != nil {
		go func() {
			if err := s.hub.Run(ctx); err != nil {
				s.logger.Error("hub error", "error", err)
			}
		}()
		s.logger.Info("realtime hub enabled")
	}

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
		if s.nc != nil {
			s.nc.Drain() //nolint:errcheck
		}
		if s.userDB != nil {
			s.userDB.Close()
		}
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	shared.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "edge"})
}

// authMiddleware validates the Bearer token and injects X-User-ID before forwarding.
func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "Bearer ") {
			shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "missing Bearer token")
			return
		}
		tok := strings.TrimPrefix(auth, "Bearer ")
		userID, err := s.jwks.ValidateToken(tok)
		if err != nil {
			s.logger.Debug("JWT validation failed", "error", err)
			shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "invalid or expired token")
			return
		}

		// Verify the account still exists in the DB (catches deleted-user tokens).
		// Fail open on DB errors — a transient DB outage must not break all auth.
		if s.checkUserExists != nil {
			exists, checkErr := s.checkUserExists(r.Context(), userID)
			if checkErr != nil {
				s.logger.Warn("user-existence check failed", "user_id", userID, "error", checkErr)
				// fall through: allow request to proceed
			} else if !exists {
				shared.WriteError(w, http.StatusUnauthorized, "unauthorized", "account not found")
				return
			}
		}

		// Clone request so we don't mutate the original.
		r2 := r.Clone(r.Context())
		r2.Header.Del("X-User-ID")
		r2.Header.Set("X-User-ID", userID)
		next.ServeHTTP(w, r2)
	})
}
