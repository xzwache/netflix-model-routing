package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"gateway/internal/provider"
	"gateway/internal/routing"
)

// errGateway marks our own mistakes, so we don't blame the provider for them.
var errGateway = errors.New("gateway error")

func (server *Server) chat(writer http.ResponseWriter, request *http.Request) {
	info := infoFrom(request.Context())

	chat, err := readChatRequest(http.MaxBytesReader(writer, request.Body, server.maxRequestBytes))
	if err != nil {
		refuseRequest(writer, info, err)
		return
	}
	route, found := server.routes.Find(chat.alias)
	if !found {
		info.result = resultBadRequest
		writeError(writer, info, http.StatusNotFound, fmt.Sprintf("model %q does not exist", chat.alias))
		return
	}

	target := route.Models[0]
	info.alias, info.model = chat.alias, target.String()
	writer.Header().Set("X-Gateway-Model", info.model)

	answer, err := server.callModel(request.Context(), target, chat)
	if err != nil {
		reportFailedCall(writer, request, info, err)
		return
	}
	defer func() {
		if err := answer.Body.Close(); err != nil {
			info.logger.Warn("could not close provider answer", "error", err)
		}
	}()
	sendAnswer(writer, request, info, answer)
}

// callModel returns an answer whose Body the caller must close.
func (server *Server) callModel(ctx context.Context, target routing.Target, chat *chatRequest) (*provider.Answer, error) {
	modelProvider, err := server.getProvider(target.Provider)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errGateway, err)
	}
	body, err := chat.bodyFor(target.Model)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", errGateway, err)
	}
	return modelProvider.Chat(ctx, body)
}

func sendAnswer(writer http.ResponseWriter, request *http.Request, info *requestInfo, answer *provider.Answer) {
	if answer.Status >= http.StatusBadRequest {
		info.result = resultProviderRefused
	}
	writer.Header().Set("Content-Type", answer.ContentType)
	if answer.RetryAfter != "" {
		writer.Header().Set("Retry-After", answer.RetryAfter)
	}
	writer.WriteHeader(answer.Status)

	err := streamResponse(writer, answer.Body)
	if err == nil {
		return
	}
	if agentLeft(request) {
		info.result = resultAgentLeft
		return
	}
	info.result = resultCutOff
	info.logger.Error("answer was cut off", "error", err)
	// Break the connection, otherwise half an answer looks like a complete one.
	panic(http.ErrAbortHandler)
}
