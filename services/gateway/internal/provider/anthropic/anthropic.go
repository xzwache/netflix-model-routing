// Package anthropic lets agents use Claude through the OpenAI format.
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"gateway/internal/config"
	"gateway/internal/models"
	"gateway/internal/provider"
	"gateway/internal/provider/httpclient"
)

// The code is written for this version, so it's not a setting.
const apiVersion = "2026-10-21"

// Provider translates an agent's OpenAI request for Claude, and Claude's answer
// back to the OpenAI format.
type Provider struct {
	url              string
	key              config.Secret
	client           *httpclient.Client
	defaultMaxTokens int64
	findMetadata     func(model string) models.Metadata
}

func New(cfg config.Anthropic, findMetadata func(model string) models.Metadata) *Provider {
	return &Provider{
		url:              cfg.URL,
		key:              cfg.Key,
		client:           httpclient.New(cfg.Provider),
		defaultMaxTokens: cfg.DefaultMaxTokens,
		findMetadata:     findMetadata,
	}
}

func (anthropic *Provider) Chat(ctx context.Context, body []byte) (*provider.Answer, error) {
	chat, err := parseChatRequest(body)
	if err != nil {
		return refuse(err)
	}
	translated, err := toAnthropic(chat, anthropic.findMetadata(chat.Model), anthropic.defaultMaxTokens)
	if err != nil {
		return refuse(err)
	}
	body, err = json.Marshal(translated)
	if err != nil {
		return nil, fmt.Errorf("write Anthropic request: %w", err)
	}

	response, err := anthropic.client.Post(ctx, anthropic.url+"/messages", newHeader(anthropic.key), body)
	if err != nil {
		return nil, fmt.Errorf("call Anthropic: %w", err)
	}
	if response.StatusCode == http.StatusOK && chat.Stream {
		return &provider.Answer{
			Status:      http.StatusOK,
			ContentType: "text/event-stream",
			Body:        newAnthropicStream(response.Body, chat.StreamOptions.IncludeUsage),
		}, nil
	}
	return readAnswer(response)
}

func newHeader(key config.Secret) http.Header {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("X-Api-Key", key.Reveal())
	header.Set("Anthropic-Version", apiVersion)
	return header
}

func readAnswer(response *http.Response) (*provider.Answer, error) {
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		return nil, fmt.Errorf("read Anthropic answer: %w", err)
	}

	switch {
	case response.StatusCode == http.StatusOK:
		completion, err := fromAnthropic(body)
		if err != nil {
			return nil, err
		}
		return jsonAnswer(http.StatusOK, completion)
	case response.StatusCode >= http.StatusBadRequest:
		answer, err := jsonAnswer(response.StatusCode, fromAnthropicError(body))
		if err != nil {
			return nil, err
		}
		answer.RetryAfter = response.Header.Get("Retry-After")
		return answer, nil
	default:
		return nil, fmt.Errorf("call Anthropic: unexpected status %d", response.StatusCode)
	}
}

// refuse answers a request that Anthropic could not understand anyway.
func refuse(reason error) (*provider.Answer, error) {
	detail := chatErrorDetail{Message: reason.Error(), Type: "invalid_request_error"}
	return jsonAnswer(http.StatusBadRequest, chatError{Error: detail})
}

func jsonAnswer(status int, value any) (*provider.Answer, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("write answer: %w", err)
	}
	return &provider.Answer{
		Status:      status,
		ContentType: "application/json",
		Body:        io.NopCloser(bytes.NewReader(body)),
	}, nil
}
