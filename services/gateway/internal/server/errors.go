package server

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
)

// refuseRequest answers a request that readChatRequest could not accept.
func refuseRequest(writer http.ResponseWriter, info *requestInfo, err error) {
	info.result = resultBadRequest
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(writer, info, http.StatusRequestEntityTooLarge, "request is too large")
		return
	}
	writeError(writer, info, http.StatusBadRequest, err.Error())
}

// reportFailedCall logs the real reason, but doesn't show it to the agent.
func reportFailedCall(writer http.ResponseWriter, request *http.Request, info *requestInfo, err error) {
	if agentLeft(request) {
		info.result = resultAgentLeft
		return
	}

	info.logger.Error("model call failed", "error", err)
	switch {
	case errors.Is(err, errGateway):
		info.result = resultCrashed
		writeError(writer, info, http.StatusInternalServerError, "gateway error")
	case isTimeout(err):
		info.result = resultProviderTimeout
		writeError(writer, info, http.StatusGatewayTimeout, "provider took too long")
	default:
		info.result = resultProviderFailed
		writeError(writer, info, http.StatusBadGateway, "provider call failed")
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
