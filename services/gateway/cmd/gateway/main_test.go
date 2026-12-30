package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"gateway/internal/logging"
	"gateway/internal/routing"
)

func TestReloadSignalKeepsOldRoutesWhenFileIsWrong(t *testing.T) {
	path := filepath.Join(t.TempDir(), "routes.json")
	write := func(content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"old": {"models": ["openai/m"], "on_failure": "fail"}}`)
	routes, err := routing.Open(path, map[string]struct{}{"openai": {}})
	if err != nil {
		t.Fatal(err)
	}

	output, logs := io.Pipe()
	logger, err := logging.New(logs, "text", 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(output)
	reload := make(chan os.Signal)
	timer := make(chan time.Time)
	refreshed := make(chan struct{}, 1)
	go keepUpdated(t.Context(), reload, timer, routes, func() { refreshed <- struct{}{} }, logger)

	timer <- time.Now()
	<-refreshed

	steps := []struct{ file, log string }{
		{`{"new": {"models": ["openai/m"], "on_failure": "fail"}}`, "routes reloaded"},
		{`{broken`, "keeping the old ones"},
	}
	for _, step := range steps {
		write(step.file)
		reload <- syscall.SIGHUP
		if !lines.Scan() || !strings.Contains(lines.Text(), step.log) {
			t.Errorf("got log %q, want %q", lines.Text(), step.log)
		}
		if _, found := routes.Find("new"); !found {
			t.Errorf("after %q the new route is missing", step.log)
		}
		<-refreshed
	}
}
