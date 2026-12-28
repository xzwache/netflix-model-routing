package provider

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"gateway/internal/config"
)

// OpenAI is the adapter for any provider that accepts the OpenAI format.
type OpenAI struct {
	url               string
	key               config.Secret
	client            *http.Client
	inactivityTimeout time.Duration
	requestTimeout    time.Duration
}

func NewOpenAI(cfg config.Provider) *OpenAI {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: cfg.DialTimeout}).DialContext
	transport.TLSHandshakeTimeout = cfg.TLSHandshakeTimeout
	transport.ResponseHeaderTimeout = cfg.ResponseHeaderTimeout

	return &OpenAI{
		url:               cfg.URL,
		key:               cfg.Key,
		client:            &http.Client{Transport: transport},
		inactivityTimeout: cfg.StreamInactivityTimeout,
		requestTimeout:    cfg.RequestTimeout,
	}
}

func (openAI *OpenAI) Chat(ctx context.Context, body []byte) (*Answer, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	ctx, stopDeadline := context.WithTimeout(ctx, openAI.requestTimeout)
	release := func() {
		stopDeadline()
		cancel(nil)
	}

	answer, err := openAI.send(ctx, body)
	if err != nil {
		release()
		return nil, err
	}
	// The answer is still arriving, so the time limits must live until Body is closed.
	answer.Body = &watchedBody{
		ReadCloser:        answer.Body,
		inactivityTimeout: openAI.inactivityTimeout,
		cancel:            cancel,
		cause:             func() error { return context.Cause(ctx) },
		release:           release,
	}
	return answer, nil
}

func (openAI *OpenAI) send(ctx context.Context, body []byte) (*Answer, error) {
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
