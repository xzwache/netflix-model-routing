package server

import (
	"crypto/rand"
	"net/http"
	"runtime/debug"
	"time"
)

func (server *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := time.Now()
		id := rand.Text()
		info := &requestInfo{logger: server.logger.With("request_id", id), result: resultCompleted}
		writer.Header().Set("X-Request-ID", id)

		defer func() {
			fields := []any{
				"method", request.Method,
				"path", request.URL.Path,
				"status", info.status,
				"result", info.result,
				"duration_ms", time.Since(started).Milliseconds(),
			}
			if info.model != "" {
				fields = append(fields, "alias", info.alias, "model", info.model)
			}

			if !info.firstByte.IsZero() {
				fields = append(fields, "first_byte_ms", info.firstByte.Sub(started).Milliseconds())
			}
			info.logger.Info("request finished", fields...)
		}()

		recorder := &responseRecorder{ResponseWriter: writer, info: info}
		next.ServeHTTP(recorder, request.WithContext(withInfo(request.Context(), info)))
	})
}

func handleCrashes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		defer func() {
			reason := recover()
			if reason == nil {
				return
			}
			// Not a crash: chat uses it to break the connection.
			if reason == http.ErrAbortHandler {
				panic(reason)
			}

			info := infoFrom(request.Context())
			info.result = resultCrashed
			info.logger.Error("request crashed", "reason", reason, "stack", string(debug.Stack()))
			if info.status != 0 {
				// The answer has started, so it's too late for an error message.
				panic(http.ErrAbortHandler)
			}
			writeError(writer, info, http.StatusInternalServerError, "gateway error")
		}()
		next.ServeHTTP(writer, request)
	})
}
