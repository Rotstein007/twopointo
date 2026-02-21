package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/twopointo/server/internal/identity"
)

func main() {
	cfg := identity.ConfigFromEnv()

	srv, err := identity.NewServer(cfg)
	if err != nil {
		slog.Error("failed to initialise identity server", "error", err)
		os.Exit(1)
	}
	defer srv.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := srv.Run(ctx); err != nil {
		slog.Error("identity server exited with error", "error", err)
		os.Exit(1)
	}
}
