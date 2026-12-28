package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"gateway/internal/config"
	"gateway/internal/logging"
	"gateway/internal/provider"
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

	openAI := provider.NewOpenAI(cfg.ProviderURL, cfg.ProviderKey, cfg.ProviderTimeout)
	serv := server.New(cfg, logger, openAI)
	return serv.Run(ctx)
}
