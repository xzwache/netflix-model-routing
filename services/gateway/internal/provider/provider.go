// Package provider sends requests to model providers.
package provider

import (
	"context"
	"errors"
	"io"
)

// ErrKeyRefused means the provider did not accept the gateway's API key.
var ErrKeyRefused = errors.New("provider refused the API key")

// Provider answers chat requests. Requests and answers use the OpenAI format.
type Provider interface {
	// Chat returns an answer whose Body the caller must close.
	Chat(ctx context.Context, body []byte) (*Answer, error)
}

// Answer is a provider's answer in the OpenAI format, whoever the provider is.
type Answer struct {
	Status      int
	ContentType string
	RetryAfter  string
	Body        io.ReadCloser
}
