package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestSecretNeverPrints(t *testing.T) {
	cfg := Config{ProviderKey: NewSecret("sk-real")}

	var output bytes.Buffer
	fmt.Fprintf(&output, "%v %+v %#v %s", cfg, cfg, cfg, cfg.ProviderKey)
	slog.New(slog.NewJSONHandler(&output, nil)).Info("settings", "config", cfg, "key", cfg.ProviderKey)
	slog.New(slog.NewTextHandler(&output, nil)).Info("settings", "config", cfg, "key", cfg.ProviderKey)

	if strings.Contains(output.String(), "sk-real") {
		t.Errorf("secret leaked: %s", output.String())
	}
}
