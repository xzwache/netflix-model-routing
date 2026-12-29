package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateway/internal/config"
	"gateway/internal/provider"
)

const prompt = "private prompt"

// runLogged returns the answer, the "request finished" line and the whole log.
func runLogged(t *testing.T, ctx context.Context, answer providerFunc) (*httptest.ResponseRecorder, map[string]any, string) {
	t.Helper()
	var logs bytes.Buffer
	s := newTestServer(t, config.Config{MaxRequestBytes: 100}, slog.New(slog.NewJSONHandler(&logs, nil)), answer)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"coding","prompt":"`+prompt+`"}`))
	func() {
		defer func() {
			if reason := recover(); reason != nil && reason != http.ErrAbortHandler {
				t.Errorf("unexpected panic: %v", reason)
			}
		}()
		s.http.Handler.ServeHTTP(recorder, request)
	}()

	lines := strings.Split(strings.TrimSpace(logs.String()), "\n")
	var finished map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &finished); err != nil {
		t.Fatal(err)
	}
	if finished["msg"] != "request finished" {
		t.Errorf("last line is %v", finished)
	}
	return recorder, finished, logs.String()
}

func answerWith(status int, body io.Reader) providerFunc {
	return func([]byte) (*provider.Answer, error) {
		return &provider.Answer{Status: status, Body: io.NopCloser(body)}, nil
	}
}

func failWith(err error) providerFunc {
	return func([]byte) (*provider.Answer, error) { return nil, err }
}

func TestRequestLogSaysHowRequestEnded(t *testing.T) {
	gone, leave := context.WithCancel(context.Background())
	leave()

	tests := map[string]struct {
		ctx    context.Context
		answer providerFunc
		status int
		result result
	}{
		"completed": {context.Background(), answerWith(200, strings.NewReader("hi")), 200, resultCompleted},
		"refused":   {context.Background(), answerWith(429, strings.NewReader("slow down")), 429, resultProviderRefused},
		"failed":    {context.Background(), failWith(errors.New("no connection")), 502, resultProviderFailed},
		"timeout":   {context.Background(), failWith(context.DeadlineExceeded), 504, resultProviderTimeout},
		"cut off":   {context.Background(), answerWith(200, brokenBody{}), 200, resultCutOff},
		"left":      {gone, failWith(context.Canceled), 0, resultAgentLeft},
		"crashed":   {context.Background(), func([]byte) (*provider.Answer, error) { panic("bug") }, 500, resultCrashed},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			recorder, line, logs := runLogged(t, test.ctx, test.answer)
			if line["result"] != string(test.result) || line["status"] != float64(test.status) {
				t.Errorf("got %v", line)
			}
			if line["alias"] != "coding" || line["model"] != "test/real" {
				t.Errorf("log has alias %v and model %v", line["alias"], line["model"])
			}
			if id := recorder.Header().Get("X-Request-Id"); id == "" || line["request_id"] != id {
				t.Errorf("agent got ID %q, log has %v", id, line["request_id"])
			}
			if strings.Contains(logs, prompt) {
				t.Error("log contains the prompt")
			}
		})
	}
}

func TestCrashIsHiddenFromAgent(t *testing.T) {
	recorder, _, logs := runLogged(t, context.Background(), func([]byte) (*provider.Answer, error) {
		panic("private detail")
	})
	if recorder.Code != http.StatusInternalServerError || strings.Contains(recorder.Body.String(), "private detail") {
		t.Errorf("agent got %d %s", recorder.Code, recorder.Body)
	}
	if !strings.Contains(logs, "private detail") {
		t.Error("log doesn't say why it crashed")
	}
}
