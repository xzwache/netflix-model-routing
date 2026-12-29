package logging

import (
	"fmt"
	"io"
	"log/slog"
)

func New(w io.Writer, format string, level slog.Level) (*slog.Logger, error) {
	options := &slog.HandlerOptions{Level: level}

	var handler slog.Handler
	switch format {
	case "json":
		handler = slog.NewJSONHandler(w, options)
	case "text":
		handler = slog.NewTextHandler(w, options)
	default:
		return nil, fmt.Errorf("unknown log format %q, use json or text", format)
	}

	return slog.New(handler).With("service", "gateway"), nil
}
