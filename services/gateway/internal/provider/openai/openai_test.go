package openai

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateway/internal/config"
	"gateway/internal/provider"
)

func ask(t *testing.T, handler http.HandlerFunc) (*provider.Answer, error) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	openAI := New(config.Provider{
		URL:                     upstream.URL,
		Key:                     config.NewSecret("sk-test"),
		DialTimeout:             5 * time.Second,
		ResponseHeaderTimeout:   5 * time.Second,
		StreamInactivityTimeout: 5 * time.Second,
		RequestTimeout:          5 * time.Second,
	})
	return openAI.Chat(context.Background(), []byte(`{"model":"m"}`))
}

func TestSendsRequestAndReturnsAnswer(t *testing.T) {
	answer, err := ask(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"model":"m"}` || r.URL.Path != "/chat/completions" {
			t.Errorf("provider got %s %s", r.URL.Path, body)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Error("provider got no key")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, `{"id":"1"}`)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()

	body, err := io.ReadAll(answer.Body)
	if err != nil || string(body) != `{"id":"1"}` {
		t.Errorf("got body %s, error %v", body, err)
	}
	if answer.Status != http.StatusTooManyRequests || answer.ContentType != "application/json" || answer.RetryAfter != "7" {
		t.Errorf("got %+v", answer)
	}
}

func TestReportsFailedCall(t *testing.T) {
	_, err := ask(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	if !errors.Is(err, provider.ErrKeyRefused) {
		t.Errorf("got %v, want ErrKeyRefused", err)
	}
}
