package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/internal/config"
	"gateway/internal/provider"
)

// providerFunc lets a test use a function as a provider.
type providerFunc func(body []byte) (*provider.Answer, error)

func (f providerFunc) Chat(_ context.Context, body []byte) (*provider.Answer, error) {
	return f(body)
}

func ask(body string, answer providerFunc) *httptest.ResponseRecorder {
	s := New(config.Config{MaxRequestBytes: 100}, slog.New(slog.DiscardHandler), answer)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	s.http.Handler.ServeHTTP(recorder, request)
	return recorder
}

func TestChatReturnsProviderAnswer(t *testing.T) {
	got := ask(`{"model":"m"}`, func(body []byte) (*provider.Answer, error) {
		if string(body) != `{"model":"m"}` {
			t.Errorf("provider got %s", body)
		}
		return &provider.Answer{
			Status:      http.StatusTooManyRequests,
			ContentType: "application/json",
			RetryAfter:  "7",
			Body:        io.NopCloser(strings.NewReader(`{"id":"1"}`)),
		}, nil
	})
	if got.Code != http.StatusTooManyRequests || got.Body.String() != `{"id":"1"}` {
		t.Errorf("got %d %s", got.Code, got.Body)
	}
	if got.Header().Get("Content-Type") != "application/json" || got.Header().Get("Retry-After") != "7" {
		t.Errorf("got headers %v", got.Header())
	}
}

func TestChatHidesProviderErrorDetails(t *testing.T) {
	got := ask(`{}`, func([]byte) (*provider.Answer, error) {
		return nil, errors.New("private detail")
	})
	if got.Code != http.StatusBadGateway || strings.Contains(got.Body.String(), "private detail") {
		t.Errorf("got %d %s", got.Code, got.Body)
	}
}

func TestChatRefusesLargeRequest(t *testing.T) {
	got := ask(strings.Repeat("a", 101), func([]byte) (*provider.Answer, error) {
		t.Error("provider was called")
		return nil, errors.New("unexpected call")
	})
	if got.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("got %d", got.Code)
	}
}

type brokenBody struct{}

func (brokenBody) Read([]byte) (int, error) { return 0, errors.New("connection lost") }

func TestChatDoesNotSendHalfARequest(t *testing.T) {
	s := New(config.Config{MaxRequestBytes: 100}, slog.New(slog.DiscardHandler), providerFunc(func([]byte) (*provider.Answer, error) {
		t.Error("provider was called")
		return nil, errors.New("unexpected call")
	}))
	recorder := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", brokenBody{}))
	if recorder.Code != http.StatusBadRequest {
		t.Errorf("got %d", recorder.Code)
	}
}

func TestChatReportsProviderTimeout(t *testing.T) {
	got := ask(`{}`, func([]byte) (*provider.Answer, error) {
		return nil, fmt.Errorf("call provider: %w", context.DeadlineExceeded)
	})
	if got.Code != http.StatusGatewayTimeout {
		t.Errorf("got %d", got.Code)
	}
}

func TestChatBreaksConnectionWhenAnswerIsCutOff(t *testing.T) {
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Errorf("got %v, want http.ErrAbortHandler", got)
		}
	}()
	ask(`{}`, func([]byte) (*provider.Answer, error) {
		return &provider.Answer{Status: http.StatusOK, Body: io.NopCloser(brokenBody{})}, nil
	})
}
