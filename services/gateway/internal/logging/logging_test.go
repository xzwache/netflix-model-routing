package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

func TestJSONLogHasServiceAndFields(t *testing.T) {
	var output bytes.Buffer
	logger, err := New(&output, "json", slog.LevelInfo)
	if err != nil {
		t.Fatal(err)
	}
	logger.Debug("hidden")
	logger.Info("hello", "run_id", "42")

	var line map[string]any
	if err := json.Unmarshal(output.Bytes(), &line); err != nil {
		t.Fatalf("want exactly one JSON line: %v", err)
	}
	if line["service"] != "gateway" || line["msg"] != "hello" || line["run_id"] != "42" {
		t.Errorf("got %v", line)
	}
}

func TestUnknownFormatIsRefused(t *testing.T) {
	if _, err := New(&bytes.Buffer{}, "xml", slog.LevelInfo); err == nil {
		t.Error("got no error")
	}
}
