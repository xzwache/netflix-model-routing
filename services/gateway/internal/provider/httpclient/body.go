package httpclient

import (
	"context"
	"errors"
	"io"
	"time"

	"gateway/internal/provider"
)

// watchedBody cancels the request when the provider is silent for too long.
type watchedBody struct {
	io.ReadCloser
	inactivityTimeout time.Duration
	cancel            context.CancelCauseFunc
	cause             func() error
	release           func()
}

func (body *watchedBody) Read(buffer []byte) (int, error) {
	// The timer runs only while we wait for the provider, so a slow agent doesn't count.
	timer := time.AfterFunc(body.inactivityTimeout, func() { body.cancel(provider.ErrStreamInactive) })
	defer timer.Stop()

	n, err := body.ReadCloser.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		// Say why we cancelled, not just that we did.
		if cause := body.cause(); cause != nil {
			return n, cause
		}
	}
	return n, err
}

func (body *watchedBody) Close() error {
	defer body.release()
	return body.ReadCloser.Close()
}
