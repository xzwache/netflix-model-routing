package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"gateway/internal/config"
	"gateway/internal/logging"
	"gateway/internal/models"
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

	metadataFile, err := models.OpenFileSource(cfg.ModelsFilePath)
	if err != nil {
		return err
	}
	var metadataSources []models.MetadataSource
	if cfg.Anthropic.Enabled() {
		metadataSources = append(metadataSources, models.NewProviderAPISource("anthropic", anthropic.NewMetadataAPI(cfg.Anthropic)))
	}
	// The file is last, so we can correct what a provider says.
	metadataCache := models.NewMetadataCache(append(metadataSources, metadataFile)...)

	providers := map[string]provider.Provider{
		"openai": openai.New(cfg.Provider),
	}
	if cfg.Anthropic.Enabled() {
		providers["anthropic"] = anthropic.New(cfg.Anthropic, func(model string) models.Metadata {
			return metadataCache.Find(routing.Target{Provider: "anthropic", Model: model})
		})
	}
	names := make(map[string]struct{}, len(providers))
	for name := range providers {
		names[name] = struct{}{}
	}
	routes, err := routing.Open(cfg.RoutesFilePath, names)
	if err != nil {
		return err
	}

	refreshMetadata := func() {
		ctx, cancel := context.WithTimeout(ctx, cfg.ModelsRefreshTimeout)
		defer cancel()
		if err := metadataCache.Refresh(ctx, routes.Models()); err != nil {
			logger.Warn("could not refresh all model metadata, keeping the old one", "error", err)
		}
	}
	refreshMetadata()

	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)
	defer signal.Stop(reload)
	timer := time.NewTicker(cfg.ModelsRefreshInterval)
	defer timer.Stop()
	go keepUpdated(ctx, reload, timer.C, routes, refreshMetadata, logger)

	serv := server.New(cfg, logger, providers, routes)
	return serv.Run(ctx)
}

// keepUpdated reads the routes again after each "kill -HUP". The model metadata is
// also refreshed on a timer, because providers can change it.
func keepUpdated(ctx context.Context, reload <-chan os.Signal, timer <-chan time.Time, routes *routing.Store, refreshMetadata func(), logger *slog.Logger) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer:
			refreshMetadata()
		case <-reload:
			if err := routes.Reload(); err != nil {
				logger.Error("could not reload routes, keeping the old ones", "error", err)
			} else {
				logger.Info("routes reloaded")
			}
			refreshMetadata()
		}
	}
}
