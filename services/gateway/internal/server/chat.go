package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
)

func (server *Server) chat(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, server.maxRequestBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			server.writeError(writer, http.StatusRequestEntityTooLarge, "request is too large")
			return
		}
		server.writeError(writer, http.StatusBadRequest, "could not read the request")
		return
	}

	answer, err := server.provider.Chat(request.Context(), body)
	if err != nil {
		if agentLeft(request) {
			server.logger.Info("agent left before the answer started")
			return
		}
		server.logger.Error("provider call failed", "error", err)
		if isTimeout(err) {
			server.writeError(writer, http.StatusGatewayTimeout, "provider took too long")
			return
		}
		server.writeError(writer, http.StatusBadGateway, "provider call failed")
		return
	}

	defer func() {
		if err := answer.Body.Close(); err != nil {
			server.logger.Warn("could not close provider answer", "error", err)
		}
	}()

	writer.Header().Set("Content-Type", answer.ContentType)
	if answer.RetryAfter != "" {
		writer.Header().Set("Retry-After", answer.RetryAfter)
	}
	writer.WriteHeader(answer.Status)
	if err := streamResponse(writer, answer.Body); err != nil {
		if agentLeft(request) {
			server.logger.Info("agent left during the answer")
			return
		}

		server.logger.Error("answer was cut off during response", "error", err)
		// Break the connection, otherwise half an answer looks like a complete one.
		panic(http.ErrAbortHandler)
	}

}

// TODO: shouldn't we have the logging or smth for such cases for observability?
func agentLeft(request *http.Request) bool {
	result := errors.Is(request.Context().Err(), context.Canceled)
	return result
}

func isTimeout(err error) bool {
	var netError net.Error
	return errors.As(err, &netError) && netError.Timeout()
}

type errorAnswer struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func (server *Server) writeError(writer http.ResponseWriter, status int, message string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	answer := errorAnswer{Error: errorDetail{Message: message, Type: "gateway_error"}}
	if err := json.NewEncoder(writer).Encode(answer); err != nil {
		server.logger.Error("could not send error response", "error", err)
	}
}
