package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// result says how a request ended. Alerts and dashboards will count these values.
type result string

const (
	resultCompleted       result = "completed"
	resultBadRequest      result = "bad_request"
	resultAgentLeft       result = "agent_left"
	resultProviderFailed  result = "provider_failed"
	resultProviderTimeout result = "provider_timeout"
	resultProviderRefused result = "provider_refused" // The provider answered with an error status.
	resultCutOff          result = "cut_off"          // The answer broke after it had started.
	resultCrashed         result = "crashed"
)

// requestInfo is what we know about one request while it runs.
type requestInfo struct {
	logger    *slog.Logger // Adds the request ID to every line.
	result    result
	alias     string
	model     string
	status    int // 0 until the answer starts.
	firstByte time.Time
}

type requestInfoKey struct{}

func withInfo(ctx context.Context, info *requestInfo) context.Context {
	return context.WithValue(ctx, requestInfoKey{}, info)
}

func infoFrom(ctx context.Context) *requestInfo {
	return ctx.Value(requestInfoKey{}).(*requestInfo)
}

type responseRecorder struct {
	http.ResponseWriter
	info *requestInfo
}

func (recorder *responseRecorder) WriteHeader(status int) {
	if recorder.info.status == 0 {
		recorder.info.status = status
	}
	recorder.ResponseWriter.WriteHeader(status)
}

func (recorder *responseRecorder) Write(piece []byte) (int, error) {
	if recorder.info.status == 0 {
		recorder.info.status = http.StatusOK
	}
	if recorder.info.firstByte.IsZero() {
		recorder.info.firstByte = time.Now()
	}
	return recorder.ResponseWriter.Write(piece)
}

// Unwrap lets http.ResponseController find Flush. Without it streaming breaks.
func (recorder *responseRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}
