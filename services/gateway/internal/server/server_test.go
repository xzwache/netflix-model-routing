package server

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateway/internal/config"
)

func status(s *Server, path string) int {
	recorder := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
	return recorder.Code
}

func TestReadyzFailsDuringShutdownButHealthzDoesNot(t *testing.T) {
	s := newTestServer(t, config.Config{}, slog.New(slog.DiscardHandler), nil)

	s.ready.Store(true)
	if got := status(s, "/readyz"); got != http.StatusOK {
		t.Errorf("running: /readyz got %d", got)
	}
	s.ready.Store(false)
	if got := status(s, "/readyz"); got != http.StatusServiceUnavailable {
		t.Errorf("shutting down: /readyz got %d", got)
	}
	if got := status(s, "/healthz"); got != http.StatusOK {
		t.Errorf("shutting down: /healthz got %d", got)
	}
}

// slowServer runs a server with one request that is still waiting for finish.
type slowServer struct {
	finish  chan struct{}
	answer  chan error
	stop    context.CancelFunc
	stopped chan error
}

func startWithSlowRequest(t *testing.T, shutdownTimeout time.Duration) slowServer {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	slow := slowServer{
		finish:  make(chan struct{}),
		answer:  make(chan error, 1),
		stop:    cancel,
		stopped: make(chan error, 1),
	}

	arrived := make(chan struct{})
	s := newTestServer(t, config.Config{ShutdownTimeout: shutdownTimeout}, slog.New(slog.DiscardHandler), nil)
	s.http.Handler = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(arrived)
		<-slow.finish
	})
	go func() { slow.stopped <- s.serve(ctx, listener) }()
	go func() {
		response, err := http.Get("http://" + listener.Addr().String())
		if err == nil {
			response.Body.Close()
		}
		slow.answer <- err
	}()
	<-arrived
	return slow
}

func TestShutdownLetsRunningRequestFinish(t *testing.T) {
	slow := startWithSlowRequest(t, 5*time.Second)

	slow.stop()
	select {
	case err := <-slow.stopped:
		t.Fatalf("stopped before the request finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(slow.finish)

	if err := <-slow.answer; err != nil {
		t.Errorf("request was cut off: %v", err)
	}
	if err := <-slow.stopped; err != nil {
		t.Errorf("got shutdown error: %v", err)
	}
}

func TestShutdownGivesUpAfterTimeout(t *testing.T) {
	slow := startWithSlowRequest(t, 10*time.Millisecond)
	defer close(slow.finish)

	slow.stop()
	if err := <-slow.stopped; err == nil {
		t.Error("got no error, want one about the unfinished request")
	}
}
