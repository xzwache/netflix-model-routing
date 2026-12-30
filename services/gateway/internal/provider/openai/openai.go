// Package openai talks to providers that accept the OpenAI format.
package openai

import (
	"context"
	"fmt"
	"net/http"

	"gateway/internal/config"
	"gateway/internal/provider"
	"gateway/internal/provider/httpclient"
)

// Provider passes requests and answers on unchanged, because the gateway
// itself speaks the OpenAI format.
type Provider struct {
	url    string
	key    config.Secret
	client *httpclient.Client
}

func New(cfg config.Provider) *Provider {
	return &Provider{url: cfg.URL, key: cfg.Key, client: httpclient.New(cfg)}
}

func (openAI *Provider) Chat(ctx context.Context, body []byte) (*provider.Answer, error) {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	header.Set("Authorization", "Bearer "+openAI.key.Reveal())

	response, err := openAI.client.Post(ctx, openAI.url+"/chat/completions", header, body)
	if err != nil {
		return nil, fmt.Errorf("call OpenAI: %w", err)
	}
	return &provider.Answer{
		Status:      response.StatusCode,
		ContentType: response.Header.Get("Content-Type"),
		RetryAfter:  response.Header.Get("Retry-After"),
		Body:        response.Body,
	}, nil
}
