package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/twopointo/server/internal/official"
)

func main() {
	cfg := official.ConfigFromEnv()

	srv, err := official.NewServer(cfg)
	if err != nil {
		slog.Error("failed to initialise official server", "error", err)
		os.Exit(1)
	}
	defer srv.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx); err != nil {
		slog.Error("official server error", "error", err)
		os.Exit(1)
	}
}
