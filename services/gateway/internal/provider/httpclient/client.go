// Package httpclient sends requests to model providers and limits the time of
// each stage.
package httpclient

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"gateway/internal/config"
	"gateway/internal/provider"
)

type Client struct {
	http              *http.Client
	inactivityTimeout time.Duration
	requestTimeout    time.Duration
}

func New(cfg config.Provider) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: cfg.DialTimeout}).DialContext
	transport.TLSHandshakeTimeout = cfg.TLSHandshakeTimeout
	transport.ResponseHeaderTimeout = cfg.ResponseHeaderTimeout

	return &Client{
		http: &http.Client{
			Transport: transport,
			// A redirect could send the API key to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		inactivityTimeout: cfg.StreamInactivityTimeout,
		requestTimeout:    cfg.RequestTimeout,
	}
}

// Post returns a response whose Body the caller must close.
func (client *Client) Post(ctx context.Context, url string, header http.Header, body []byte) (*http.Response, error) {
	return client.call(ctx, http.MethodPost, url, header, body)
}

// Get returns a response whose Body the caller must close.
func (client *Client) Get(ctx context.Context, url string, header http.Header) (*http.Response, error) {
	return client.call(ctx, http.MethodGet, url, header, nil)
}

func (client *Client) call(ctx context.Context, method, url string, header http.Header, body []byte) (*http.Response, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	ctx, stopDeadline := context.WithTimeout(ctx, client.requestTimeout)
	release := func() {
		stopDeadline()
		cancel(nil)
	}

	response, err := client.send(ctx, method, url, header, body)
	if err != nil {
		release()
		return nil, err
	}
	// The answer is still arriving, so the time limits must live until Body is closed.
	response.Body = &watchedBody{
		ReadCloser:        response.Body,
		inactivityTimeout: client.inactivityTimeout,
		cancel:            cancel,
		cause:             func() error { return context.Cause(ctx) },
		release:           release,
	}
	return response, nil
}

func (client *Client) send(ctx context.Context, method, url string, header http.Header, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	request.Header = header

	response, err := client.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send request: %w", err)
	}
	if err := checkStatus(response.StatusCode); err != nil {
		return nil, errors.Join(err, response.Body.Close())
	}
	return response, nil
}

// checkStatus finds answers that are about the gateway, not about the agent's request.
func checkStatus(status int) error {
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return fmt.Errorf("status %d: %w", status, provider.ErrKeyRefused)
	case status >= http.StatusMultipleChoices && status < http.StatusBadRequest:
		return fmt.Errorf("status %d: redirects are not allowed", status)
	}
	return nil
}
