package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gateway/internal/config"
)

// OpenAI is the adapter for any provider that accepts the OpenAI format.
type OpenAI struct {
	url    string
	key    config.Secret
	client *http.Client
}

func NewOpenAI(url string, key config.Secret, answerTimeout time.Duration) *OpenAI {
	transport := http.DefaultTransport.(*http.Transport).Clone()

	// Limits the wait for the answer to start, not the whole answer.
	transport.ResponseHeaderTimeout = answerTimeout
	return &OpenAI{url: url, key: key, client: &http.Client{Transport: transport}}
}

func (openAI *OpenAI) Chat(ctx context.Context, body []byte) (*Answer, error) {
	url := openAI.url + "/chat/completions"
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		bytes.NewReader(body))

	if err != nil {
		return nil, fmt.Errorf("build OpenAI request: %w", err)
	}

	request.Header.Set("Content-Type", "application/json")
	bearer := "Bearer " + openAI.key.Reveal()
	request.Header.Set("Authorization", bearer)

	response, err := openAI.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("call OpenAI: %w", err)
	}
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		err := fmt.Errorf("call OpenAI: status %d: %w", response.StatusCode, ErrKeyRefused)
		return nil, errors.Join(err, response.Body.Close())
	}
	return &Answer{
		Status:      response.StatusCode,
		ContentType: response.Header.Get("Content-Type"),
		RetryAfter:  response.Header.Get("Retry-After"),
		Body:        response.Body,
	}, nil
}
