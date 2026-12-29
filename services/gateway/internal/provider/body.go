package provider

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrStreamInactive means the provider started an answer and then went silent.
var ErrStreamInactive = errors.New("provider stopped sending its answer")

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
	timer := time.AfterFunc(body.inactivityTimeout, func() { body.cancel(ErrStreamInactive) })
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
