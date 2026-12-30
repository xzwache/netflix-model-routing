package httpclient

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
	"gateway/internal/provider"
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

func post(t *testing.T, cfg config.Provider, handler http.HandlerFunc) (*http.Response, error) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	return New(cfg).Post(context.Background(), upstream.URL, http.Header{}, []byte("{}"))
}

func TestDoesNotFollowRedirects(t *testing.T) {
	_, err := post(t, timeouts(), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			t.Error("followed the redirect")
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	})
	if err == nil {
		t.Error("got no error")
	}
}

func TestReportsRefusedKey(t *testing.T) {
	_, err := post(t, timeouts(), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	if !errors.Is(err, provider.ErrKeyRefused) {
		t.Errorf("got %v, want ErrKeyRefused", err)
	}
}

func TestReportsBrokenConnection(t *testing.T) {
	_, err := post(t, timeouts(), func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	})
	if err == nil {
		t.Error("got no error")
	}
}

func TestLimitsWaitForHeaders(t *testing.T) {
	cfg := timeouts()
	cfg.ResponseHeaderTimeout = 20 * time.Millisecond
	_, err := post(t, cfg, func(_ http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // Go notices that the client left only after the body is read.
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

func TestStopsSilentStream(t *testing.T) {
	cfg := timeouts()
	cfg.StreamInactivityTimeout = 20 * time.Millisecond
	checkStreamEnds(t, cfg, startThenGoSilent, provider.ErrStreamInactive)
}

func TestLimitsWholeRequest(t *testing.T) {
	cfg := timeouts()
	cfg.RequestTimeout = 100 * time.Millisecond
	checkStreamEnds(t, cfg, startThenGoSilent, context.DeadlineExceeded)
}

func checkStreamEnds(t *testing.T, cfg config.Provider, handler http.HandlerFunc, want error) {
	t.Helper()
	response, err := post(t, cfg, handler)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if string(body) != "hello" || !errors.Is(err, want) {
		t.Errorf("got %q and error %v, want hello and %v", body, err, want)
	}
}

func TestKeepsLongActiveStream(t *testing.T) {
	cfg := timeouts()
	cfg.StreamInactivityTimeout = 200 * time.Millisecond
	response, err := post(t, cfg, func(w http.ResponseWriter, _ *http.Request) {
		for range 10 {
			io.WriteString(w, "a")
			w.(http.Flusher).Flush()
			time.Sleep(40 * time.Millisecond)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); err != nil || len(body) != 10 {
		t.Errorf("got %q and error %v", body, err)
	}
}

func isTimeout(err error) bool {
	var netError net.Error
	return errors.As(err, &netError) && netError.Timeout()
}

func TestLimitsDial(t *testing.T) {
	cfg := timeouts()
	cfg.DialTimeout = time.Nanosecond
	if _, err := New(cfg).Post(context.Background(), "http://127.0.0.1:1", http.Header{}, nil); !isTimeout(err) {
		t.Errorf("got %v, want a timeout", err)
	}
}

func TestLimitsTLSHandshake(t *testing.T) {
	// Accepts connections but never answers the handshake.
	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()

	cfg := timeouts()
	cfg.TLSHandshakeTimeout = 20 * time.Millisecond
	start := time.Now()
	if _, err := New(cfg).Post(context.Background(), "https://"+silent.Addr().String(), http.Header{}, nil); !isTimeout(err) {
		t.Errorf("got %v, want a timeout", err)
	}
	if waited := time.Since(start); waited > time.Second {
		t.Errorf("waited %s, want about %s", waited, cfg.TLSHandshakeTimeout)
	}
}
