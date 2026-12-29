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
	info := infoFrom(request.Context())

	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, server.maxRequestBytes))
	if err != nil {
		info.result = resultBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(writer, info, http.StatusRequestEntityTooLarge, "request is too large")
			return
		}
		writeError(writer, info, http.StatusBadRequest, "could not read the request")
		return
	}

	answer, err := server.provider.Chat(request.Context(), body)
	if err != nil {
		if agentLeft(request) {
			info.result = resultAgentLeft
			return
		}
		info.logger.Error("provider call failed", "error", err)
		if isTimeout(err) {
			info.result = resultProviderTimeout
			writeError(writer, info, http.StatusGatewayTimeout, "provider took too long")
			return
		}
		info.result = resultProviderFailed
		writeError(writer, info, http.StatusBadGateway, "provider call failed")
		return
	}
	defer func() {
		if err := answer.Body.Close(); err != nil {
			info.logger.Warn("could not close provider answer", "error", err)
		}
	}()

	if answer.Status >= http.StatusBadRequest {
		info.result = resultProviderRefused
	}
	writer.Header().Set("Content-Type", answer.ContentType)
	if answer.RetryAfter != "" {
		writer.Header().Set("Retry-After", answer.RetryAfter)
	}
	writer.WriteHeader(answer.Status)
	if err := streamResponse(writer, answer.Body); err != nil {
		if agentLeft(request) {
			info.result = resultAgentLeft
			return
		}
		info.result = resultCutOff
		info.logger.Error("answer was cut off", "error", err)
		// Break the connection, otherwise half an answer looks like a complete one.
		panic(http.ErrAbortHandler)
	}
}

func agentLeft(request *http.Request) bool {
	return errors.Is(request.Context().Err(), context.Canceled)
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

func writeError(writer http.ResponseWriter, info *requestInfo, status int, message string) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	answer := errorAnswer{Error: errorDetail{Message: message, Type: "gateway_error"}}
	if err := json.NewEncoder(writer).Encode(answer); err != nil {
		info.logger.Warn("could not send error response", "error", err)
	}
}
