package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateway/internal/config"
	"gateway/internal/provider"
)

// liveProvider writes its answer piece by piece, while the test controls it.
type liveProvider struct {
	answer  *io.PipeWriter
	body    *io.PipeReader
	stopped chan struct{}
}

func (live *liveProvider) Chat(ctx context.Context, _ []byte) (*provider.Answer, error) {
	context.AfterFunc(ctx, func() {
		live.answer.CloseWithError(ctx.Err())
		close(live.stopped)
	})
	return &provider.Answer{Status: http.StatusOK, ContentType: "text/event-stream", Body: live.body}, nil
}

func startStream(t *testing.T) (*liveProvider, *http.Response) {
	t.Helper()
	body, answer := io.Pipe()
	live := &liveProvider{answer: answer, body: body, stopped: make(chan struct{})}
	s := newTestServer(t, config.Config{MaxRequestBytes: 100}, slog.New(slog.DiscardHandler), live)
	gateway := httptest.NewServer(s.http.Handler)
	t.Cleanup(gateway.Close)

	go io.WriteString(answer, "Hel")
	client := http.Client{Timeout: 5 * time.Second}
	response, err := client.Post(gateway.URL+"/v1/chat/completions", "application/json", strings.NewReader(codingRequest))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { response.Body.Close() })
	return live, response
}

func readPiece(t *testing.T, body io.Reader) string {
	t.Helper()
	piece := make([]byte, 100)
	n, err := body.Read(piece)
	if err != nil {
		t.Fatal(err)
	}
	return string(piece[:n])
}

func TestStreamSendsEachPieceAtOnce(t *testing.T) {
	live, response := startStream(t)

	// The provider has not finished yet, but the first piece is already here.
	if got := readPiece(t, response.Body); got != "Hel" {
		t.Errorf("got %q, want Hel", got)
	}
	io.WriteString(live.answer, "lo")
	if got := readPiece(t, response.Body); got != "lo" {
		t.Errorf("got %q, want lo", got)
	}
	live.answer.Close()
	if rest, err := io.ReadAll(response.Body); err != nil || len(rest) != 0 {
		t.Errorf("got %q and error %v, want a clean end", rest, err)
	}
}

func TestStreamStopsProviderWhenAgentLeaves(t *testing.T) {
	live, response := startStream(t)
	readPiece(t, response.Body)

	response.Body.Close()
	select {
	case <-live.stopped:
	case <-time.After(5 * time.Second):
		t.Error("provider request is still running")
	}
}
