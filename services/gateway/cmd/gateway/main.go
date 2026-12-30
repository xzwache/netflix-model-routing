package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"gateway/internal/config"
	"gateway/internal/logging"
	"gateway/internal/provider"
	"gateway/internal/provider/anthropic"
	"gateway/internal/provider/openai"
	"gateway/internal/routing"
	"gateway/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gateway failed:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("read settings:\n%w", err)
	}
	logger, err := logging.New(os.Stdout, cfg.LogFormat, cfg.LogLevel)
	if err != nil {
		return fmt.Errorf("create logger: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// After the first signal, a second Ctrl+C kills the process at once.
	context.AfterFunc(ctx, stop)

	providers := map[string]provider.Provider{
		"openai": openai.New(cfg.Provider),
	}
	if cfg.Anthropic.Enabled() {
		providers["anthropic"] = anthropic.New(cfg.Anthropic)
	}
	names := make(map[string]struct{}, len(providers))
	for name := range providers {
		names[name] = struct{}{}
	}
	routes, err := routing.Open(cfg.RoutesFilePath, names)
	if err != nil {
		return err
	}

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)
	go reloadRoutes(ctx, reload, routes, logger)

	serv := server.New(cfg, logger, providers, routes)
	return serv.Run(ctx)
}

// reloadRoutes reads the routes file again after each "kill -HUP".
func reloadRoutes(ctx context.Context, reload <-chan os.Signal, routes *routing.Store, logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-reload:
			if err := routes.Reload(); err != nil {
				logger.Error("could not reload routes, keeping the old ones", "error", err)
				continue
			}
			logger.Info("routes reloaded")
		}
	}
}
