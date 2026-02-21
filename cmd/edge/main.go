package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/twopointo/server/internal/edge"
)

func main() {
	cfg := edge.ConfigFromEnv()

	srv, err := edge.NewServer(cfg)
	if err != nil {
		slog.Error("failed to initialise edge server", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx); err != nil {
		slog.Error("edge server error", "error", err)
		os.Exit(1)
	}
}
