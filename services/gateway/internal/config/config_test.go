package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func validSettings() map[string]string {
	return map[string]string{
		"GATEWAY_ADDRESS":                            "127.0.0.1:8080",
		"GATEWAY_LOG_LEVEL":                          "warn",
		"GATEWAY_LOG_FORMAT":                         "json",
		"GATEWAY_READ_HEADER_TIMEOUT":                "5s",
		"GATEWAY_IDLE_TIMEOUT":                       "2m",
		"GATEWAY_DRAIN_DELAY":                        "0s",
		"GATEWAY_SHUTDOWN_TIMEOUT":                   "20s",
		"GATEWAY_MAX_REQUEST_BYTES":                  "1000",
		"GATEWAY_ROUTES_FILE_PATH":                   "routes.json",
		"GATEWAY_MODELS_FILE_PATH":                   "models.json",
		"GATEWAY_MODELS_REFRESH_INTERVAL":            "10m",
		"GATEWAY_MODELS_REFRESH_TIMEOUT":             "6s",
		"GATEWAY_PROVIDER_URL":                       "https://provider.test/v1",
		"GATEWAY_PROVIDER_KEY":                       "sk-test",
		"GATEWAY_PROVIDER_DIAL_TIMEOUT":              "1s",
		"GATEWAY_PROVIDER_TLS_HANDSHAKE_TIMEOUT":     "2s",
		"GATEWAY_PROVIDER_RESPONSE_HEADER_TIMEOUT":   "3s",
		"GATEWAY_PROVIDER_STREAM_INACTIVITY_TIMEOUT": "4s",
		"GATEWAY_PROVIDER_REQUEST_TIMEOUT":           "5s",
	}
}

func load(settings map[string]string) (Config, error) {
	return Load(func(name string) string { return settings[name] })
}

func TestLoadReadsSettings(t *testing.T) {
	got, err := load(validSettings())
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Address:           "127.0.0.1:8080",
		LogLevel:          slog.LevelWarn,
		LogFormat:         "json",
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ShutdownTimeout:   20 * time.Second,
		MaxRequestBytes:   1000,
		RoutesFilePath:    "routes.json",

		ModelsFilePath:        "models.json",
		ModelsRefreshInterval: 10 * time.Minute,
		ModelsRefreshTimeout:  6 * time.Second,

		Provider: Provider{
			URL:                     "https://provider.test/v1",
			Key:                     NewSecret("sk-test"),
			DialTimeout:             time.Second,
			TLSHandshakeTimeout:     2 * time.Second,
			ResponseHeaderTimeout:   3 * time.Second,
			StreamInactivityTimeout: 4 * time.Second,
			RequestTimeout:          5 * time.Second,
		},
	}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestLoadRefusesWrongSettings(t *testing.T) {
	tests := map[string]struct{ name, value string }{
		"missing address":      {"GATEWAY_ADDRESS", ""},
		"unknown level":        {"GATEWAY_LOG_LEVEL", "loud"},
		"not a duration":       {"GATEWAY_IDLE_TIMEOUT", "soon"},
		"negative delay":       {"GATEWAY_DRAIN_DELAY", "-1s"},
		"timeout of zero":      {"GATEWAY_SHUTDOWN_TIMEOUT", "0s"},
		"size is not a number": {"GATEWAY_MAX_REQUEST_BYTES", "big"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			settings := validSettings()
			settings[test.name] = test.value
			_, err := load(settings)
			if err == nil || !strings.Contains(err.Error(), test.name) {
				t.Errorf("got error %v, want one that names %s", err, test.name)
			}
		})
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := load(nil)
	if err == nil {
		t.Fatal("got no error")
	}
	for name := range validSettings() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error doesn't mention %s", name)
		}
	}
}

func TestLoadAnthropic(t *testing.T) {
	settings := validSettings()
	if got, err := load(settings); err != nil || got.Anthropic.Enabled() {
		t.Errorf("without a key: got %+v and error %v", got.Anthropic, err)
	}

	settings["GATEWAY_ANTHROPIC_KEY"] = "sk-ant-test"
	_, err := load(settings)
	for _, name := range []string{"GATEWAY_ANTHROPIC_URL", "GATEWAY_ANTHROPIC_DEFAULT_MAX_TOKENS"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("got error %v, want one that names %s", err, name)
		}
	}

	settings["GATEWAY_ANTHROPIC_URL"] = "https://anthropic.test/v1"
	settings["GATEWAY_ANTHROPIC_DEFAULT_MAX_TOKENS"] = "500"
	got, err := load(settings)
	if err != nil {
		t.Fatal(err)
	}
	want := Anthropic{Provider: got.Provider, DefaultMaxTokens: 500}
	want.URL, want.Key = "https://anthropic.test/v1", NewSecret("sk-ant-test")
	if !got.Anthropic.Enabled() || got.Anthropic != want {
		t.Errorf("got %+v, want %+v", got.Anthropic, want)
	}
}
