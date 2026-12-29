package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"gateway/internal/config"
	"gateway/internal/provider"
	"gateway/internal/routing"
)

type Server struct {
	http            *http.Server
	logger          *slog.Logger
	providers       map[string]provider.Provider
	routes          *routing.Store
	maxRequestBytes int64
	ready           atomic.Bool
	drainDelay      time.Duration
	shutdownTimeout time.Duration
}

func New(cfg config.Config, logger *slog.Logger, providers map[string]provider.Provider, routes *routing.Store) *Server {
	s := &Server{
		logger:          logger,
		providers:       providers,
		routes:          routes,
		maxRequestBytes: cfg.MaxRequestBytes,
		drainDelay:      cfg.DrainDelay,
		shutdownTimeout: cfg.ShutdownTimeout,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)
	mux.Handle("POST /v1/chat/completions",
		s.logRequests(handleCrashes(http.HandlerFunc(s.chat))))

	// No WriteTimeout: it would cut off long streamed answers.
	s.http = &http.Server{
		Addr:              cfg.Address,
		Handler:           mux,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	return s
}

func (server *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", server.http.Addr)
	if err != nil {
		return fmt.Errorf("open address: %w", err)
	}

	return server.serve(ctx, listener)
}

func (server *Server) serve(ctx context.Context, listener net.Listener) error {
	failed := make(chan error, 1)
	go func() { failed <- server.http.Serve(listener) }()

	server.ready.Store(true)
	server.logger.Info("gateway started", "address", listener.Addr().String())

	select {
	case err := <-failed:
		return fmt.Errorf("serve requests: %w", err)
	case <-ctx.Done():
		return server.shutdown()
	}
}

func (server *Server) shutdown() error {
	server.ready.Store(false)
	server.logger.Info("shutting down", "drain_delay", server.drainDelay.String(), "timeout", server.shutdownTimeout.String())

	// The load balancer needs time to see /readyz fail and stop sending requests.
	time.Sleep(server.drainDelay)

	ctx, cancel := context.WithTimeout(context.Background(), server.shutdownTimeout)
	defer cancel()

	if err := server.http.Shutdown(ctx); err != nil {
		return fmt.Errorf("finish running requests: %w", errors.Join(err, server.http.Close()))
	}
	server.logger.Info("gateway stopped")
	return nil
}

func (server *Server) getProvider(providerName string) (provider.Provider, error) {
	if providerName == "" {
		return nil, fmt.Errorf("provider name is empty")
	}

	result, ok := server.providers[providerName]
	if !ok {
		return nil, fmt.Errorf("provider %s not found", providerName)
	}

	return result, nil
}

func (server *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
}

func (server *Server) readyz(w http.ResponseWriter, _ *http.Request) {
	if !server.ready.Load() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}
