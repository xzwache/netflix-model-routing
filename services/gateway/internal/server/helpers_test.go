package server

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"gateway/internal/config"
	"gateway/internal/provider"
	"gateway/internal/routing"
)

const codingRequest = `{"model":"coding"}`

// newTestServer sends the alias "coding" to the model "real" of the given provider.
func newTestServer(t *testing.T, cfg config.Config, logger *slog.Logger, modelProvider provider.Provider) *Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "routes.json")
	content := `{"coding": {"models": ["test/real"], "on_failure": "fail"}}`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	routes, err := routing.Open(path, map[string]struct{}{"test": {}})
	if err != nil {
		t.Fatal(err)
	}
	return New(cfg, logger, map[string]provider.Provider{"test": modelProvider}, routes)
}
