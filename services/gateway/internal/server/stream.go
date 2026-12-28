package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Bigger than a normal piece of a stream, so one read is usually enough.
const streamBufferBytes = 32 * 1024

func streamResponse(writer http.ResponseWriter, body io.Reader) error {
	controller := http.NewResponseController(writer)
	buffer := make([]byte, streamBufferBytes)
	for {
		n, readErr := body.Read(buffer)
		if n > 0 {
			if _, err := writer.Write(buffer[:n]); err != nil {
				return fmt.Errorf("send to agent: %w", err)
			}
			if err := controller.Flush(); err != nil {
				return fmt.Errorf("flush to agent: %w", err)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("read from provider: %w", readErr)
		}
	}
}
