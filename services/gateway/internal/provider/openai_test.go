package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateway/internal/config"
)

func callOpenAI(t *testing.T, handler http.HandlerFunc) (*Answer, error) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	openAI := NewOpenAI(upstream.URL, config.NewSecret("sk-test"), time.Second)
	return openAI.Chat(context.Background(), []byte(`{"model":"m"}`))
}

func TestOpenAISendsRequestAndReturnsAnswer(t *testing.T) {
	answer, err := callOpenAI(t, func(w http.ResponseWriter, r *http.Request) {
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

func TestOpenAIReportsRefusedKey(t *testing.T) {
	_, err := callOpenAI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	if !errors.Is(err, ErrKeyRefused) {
		t.Errorf("got %v, want ErrKeyRefused", err)
	}
}

func TestOpenAIReportsBrokenConnection(t *testing.T) {
	_, err := callOpenAI(t, func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	})
	if err == nil {
		t.Error("got no error")
	}
}
