package official

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	natsgo "github.com/nats-io/nats.go"

	"github.com/twopointo/server/internal/natsclient"
	"github.com/twopointo/server/internal/storage"
)

// Server wires dependencies and exposes the official API HTTP server.
type Server struct {
	cfg     Config
	handler *Handler
	store   *Store
	nc      *natsgo.Conn // may be nil if NATS is unavailable
	logger  *slog.Logger
}

// NewServer initialises the official API server from Config.
func NewServer(cfg Config) (*Server, error) {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	store, err := NewStore(context.Background(), cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}

	// NATS (non-fatal: REST still works without it; events just aren't published).
	var nc *natsgo.Conn
	var js natsgo.JetStreamContext
	if cfg.NATSURL != "" {
		var natsErr error
		nc, natsErr = natsclient.Connect(cfg.NATSURL)
		if natsErr != nil {
			logger.Warn("NATS unavailable; realtime events disabled", "error", natsErr)
		} else {
			js, natsErr = natsclient.SetupStream(nc)
			if natsErr != nil {
				logger.Warn("NATS stream setup failed; realtime events disabled", "error", natsErr)
				nc.Close()
				nc = nil
			}
		}
	}

	// Storage provider (S3-compatible via pure-Go presigning; non-fatal if misconfigured).
	var stProvider storage.Provider
	if cfg.StorageBucket != "" && cfg.StorageAccessKey != "" {
		stProvider = storage.NewS3Provider(
			cfg.StorageEndpoint,
			cfg.StoragePublicBaseURL,
			cfg.StorageBucket,
			cfg.StorageAccessKey,
			cfg.StorageSecretKey,
			cfg.StorageRegion,
		)
		logger.Info("storage provider configured",
			"endpoint", cfg.StorageEndpoint,
			"public_base", cfg.StoragePublicBaseURL,
			"bucket", cfg.StorageBucket,
		)
	} else {
		logger.Warn("storage not configured; asset endpoints return 503")
	}

	return &Server{
		cfg:     cfg,
		handler: newHandler(store, js, stProvider),
		store:   store,
		nc:      nc,
		logger:  logger,
	}, nil
}

// Close releases database and NATS resources.
func (s *Server) Close() {
	if s.nc != nil {
		s.nc.Drain() //nolint:errcheck
	}
	s.store.Close()
}

// Run starts the HTTP server and blocks until ctx is cancelled.
func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", s.handler.Health)
	mux.HandleFunc("GET /me/servers", s.handler.ListMyServers)
	mux.HandleFunc("GET /servers/{id}", s.handler.GetServerDetail)
	mux.HandleFunc("POST /servers", s.handler.CreateServer)
	mux.HandleFunc("GET /servers/{id}/members", s.handler.ListMembers)
	mux.HandleFunc("GET /servers/{id}/channels", s.handler.ListChannels)
	mux.HandleFunc("POST /servers/{id}/channels", s.handler.CreateChannel)
	mux.HandleFunc("GET /channels/{id}/messages", s.handler.ListMessages)
	mux.HandleFunc("POST /channels/{id}/messages", s.handler.CreateMessage)
	mux.HandleFunc("DELETE /messages/{id}", s.handler.DeleteMessage)
	mux.HandleFunc("PUT /messages/{id}", s.handler.EditMessage)
	mux.HandleFunc("POST /channels/{id}/typing", s.handler.StartTyping)
	mux.HandleFunc("POST /servers/{id}/invites", s.handler.CreateInvite)
	mux.HandleFunc("GET /invites/{code}/resolve", s.handler.ResolveInvite)
	mux.HandleFunc("POST /invites/{code}/join", s.handler.JoinInvite)
	// Search
	mux.HandleFunc("GET /servers/{id}/search/messages", s.handler.SearchMessages)
	// Asset plane: upload init (auth required via Edge); resolver is public (no auth).
	mux.HandleFunc("POST /assets/upload", s.handler.UploadInit)
	mux.HandleFunc("GET /assets/{token}", s.handler.AssetResolver)

	srv := &http.Server{
		Addr:         s.cfg.Addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	s.logger.Info("official service listening", "addr", s.cfg.Addr)

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
