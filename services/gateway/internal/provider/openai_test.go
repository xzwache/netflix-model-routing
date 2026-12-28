package provider

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateway/internal/config"
)

func timeouts() config.Provider {
	return config.Provider{
		DialTimeout:             5 * time.Second,
		TLSHandshakeTimeout:     5 * time.Second,
		ResponseHeaderTimeout:   5 * time.Second,
		StreamInactivityTimeout: 5 * time.Second,
		RequestTimeout:          5 * time.Second,
	}
}

func callOpenAI(t *testing.T, cfg config.Provider, handler http.HandlerFunc) (*Answer, error) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	cfg.URL, cfg.Key = upstream.URL, config.NewSecret("sk-test")
	openAI := NewOpenAI(cfg)
	return openAI.Chat(context.Background(), []byte(`{"model":"m"}`))
}

func TestOpenAISendsRequestAndReturnsAnswer(t *testing.T) {
	answer, err := callOpenAI(t, timeouts(), func(w http.ResponseWriter, r *http.Request) {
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
	_, err := callOpenAI(t, timeouts(), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	if !errors.Is(err, ErrKeyRefused) {
		t.Errorf("got %v, want ErrKeyRefused", err)
	}
}

func TestOpenAIReportsBrokenConnection(t *testing.T) {
	_, err := callOpenAI(t, timeouts(), func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	})
	if err == nil {
		t.Error("got no error")
	}
}

func TestOpenAILimitsWaitForHeaders(t *testing.T) {
	cfg := timeouts()
	cfg.ResponseHeaderTimeout = 20 * time.Millisecond
	_, err := callOpenAI(t, cfg, func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	if !isTimeout(err) {
		t.Errorf("got %v, want a timeout", err)
	}
}

// startThenGoSilent sends one piece of an answer and nothing more.
func startThenGoSilent(w http.ResponseWriter, r *http.Request) {
	io.WriteString(w, "hello")
	w.(http.Flusher).Flush()
	<-r.Context().Done()
}

func TestOpenAIStopsSilentStream(t *testing.T) {
	cfg := timeouts()
	cfg.StreamInactivityTimeout = 20 * time.Millisecond
	checkStreamEnds(t, cfg, startThenGoSilent, ErrStreamInactive)
}

func TestOpenAILimitsWholeRequest(t *testing.T) {
	cfg := timeouts()
	cfg.RequestTimeout = 100 * time.Millisecond
	checkStreamEnds(t, cfg, startThenGoSilent, context.DeadlineExceeded)
}

func checkStreamEnds(t *testing.T, cfg config.Provider, handler http.HandlerFunc, want error) {
	t.Helper()
	answer, err := callOpenAI(t, cfg, handler)
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	body, err := io.ReadAll(answer.Body)
	if string(body) != "hello" || !errors.Is(err, want) {
		t.Errorf("got %q and error %v, want hello and %v", body, err, want)
	}
}

func TestOpenAIKeepsLongActiveStream(t *testing.T) {
	cfg := timeouts()
	cfg.StreamInactivityTimeout = 200 * time.Millisecond
	answer, err := callOpenAI(t, cfg, func(w http.ResponseWriter, _ *http.Request) {
		for range 10 {
			io.WriteString(w, "a")
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if body, err := io.ReadAll(answer.Body); err != nil || len(body) != 10 {
		t.Errorf("got %q and error %v", body, err)
	}
}

func isTimeout(err error) bool {
	var netError net.Error
	return errors.As(err, &netError) && netError.Timeout()
}

func TestOpenAILimitsDial(t *testing.T) {
	cfg := timeouts()
	cfg.URL = "http://127.0.0.1:1"
	cfg.DialTimeout = time.Nanosecond
	if _, err := NewOpenAI(cfg).Chat(context.Background(), nil); !isTimeout(err) {
		t.Errorf("got %v, want a timeout", err)
	}
}

func TestOpenAILimitsTLSHandshake(t *testing.T) {
	// Accepts connections but never answers the handshake.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()

	cfg := timeouts()
	cfg.URL = "https://" + silent.Addr().String()
	cfg.TLSHandshakeTimeout = 20 * time.Millisecond
	start := time.Now()
	if _, err := NewOpenAI(cfg).Chat(context.Background(), nil); !isTimeout(err) {
		t.Errorf("got %v, want a timeout", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Errorf("waited %s, want about %s", waited, cfg.TLSHandshakeTimeout)
	}
}
