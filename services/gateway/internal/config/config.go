package config

import (
	"errors"
	"log/slog"
	"time"
)

type Config struct {
	Address           string
	LogLevel          slog.Level
	LogFormat         string
	ReadHeaderTimeout time.Duration
	IdleTimeout       time.Duration
	DrainDelay        time.Duration
	ShutdownTimeout   time.Duration
	MaxRequestBytes   int64
	RoutesFilePath    string

	ModelsFilePath        string
	ModelsRefreshInterval time.Duration
	ModelsRefreshTimeout  time.Duration

	Provider  Provider
	Anthropic Anthropic
}

// Provider has one time limit for each stage of a request.
type Provider struct {
	URL                     string
	Key                     Secret
	DialTimeout             time.Duration
	TLSHandshakeTimeout     time.Duration
	ResponseHeaderTimeout   time.Duration
	StreamInactivityTimeout time.Duration
	RequestTimeout          time.Duration
}

// Anthropic is empty when its key is not set. Then the gateway runs without it.
type Anthropic struct {
	Provider
	DefaultMaxTokens int64 // Anthropic needs a limit, but agents often don't send one.
}

func (anthropic Anthropic) Enabled() bool { return anthropic.Key != Secret{} }

func Load(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}
	cfg := Config{
		Address:           r.text("GATEWAY_ADDRESS"),
		LogLevel:          r.level("GATEWAY_LOG_LEVEL"),
		LogFormat:         r.text("GATEWAY_LOG_FORMAT"),
		ReadHeaderTimeout: r.positiveDuration("GATEWAY_READ_HEADER_TIMEOUT"),
		IdleTimeout:       r.positiveDuration("GATEWAY_IDLE_TIMEOUT"),
		DrainDelay:        r.duration("GATEWAY_DRAIN_DELAY"),
		ShutdownTimeout:   r.positiveDuration("GATEWAY_SHUTDOWN_TIMEOUT"),
		MaxRequestBytes:   r.positiveNumber("GATEWAY_MAX_REQUEST_BYTES"),
		RoutesFilePath:    r.text("GATEWAY_ROUTES_FILE_PATH"),

		ModelsFilePath:        r.text("GATEWAY_MODELS_FILE_PATH"),
		ModelsRefreshInterval: r.positiveDuration("GATEWAY_MODELS_REFRESH_INTERVAL"),
		ModelsRefreshTimeout:  r.positiveDuration("GATEWAY_MODELS_REFRESH_TIMEOUT"),

		Provider: Provider{
			URL:                     r.text("GATEWAY_PROVIDER_URL"),
			Key:                     NewSecret(r.text("GATEWAY_PROVIDER_KEY")),
			DialTimeout:             r.positiveDuration("GATEWAY_PROVIDER_DIAL_TIMEOUT"),
			TLSHandshakeTimeout:     r.positiveDuration("GATEWAY_PROVIDER_TLS_HANDSHAKE_TIMEOUT"),
			ResponseHeaderTimeout:   r.positiveDuration("GATEWAY_PROVIDER_RESPONSE_HEADER_TIMEOUT"),
			StreamInactivityTimeout: r.positiveDuration("GATEWAY_PROVIDER_STREAM_INACTIVITY_TIMEOUT"),
			RequestTimeout:          r.positiveDuration("GATEWAY_PROVIDER_REQUEST_TIMEOUT"),
		},
	}
	cfg.Anthropic = loadAnthropic(&r, cfg.Provider)
	if err := errors.Join(r.errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// loadAnthropic uses the same time limits as the first provider.
func loadAnthropic(r *reader, provider Provider) Anthropic {
	key := r.getenv("GATEWAY_ANTHROPIC_KEY")
	if key == "" {
		return Anthropic{}
	}
	provider.Key = NewSecret(key)
	provider.URL = r.text("GATEWAY_ANTHROPIC_URL")
	return Anthropic{
		Provider:         provider,
		DefaultMaxTokens: r.positiveNumber("GATEWAY_ANTHROPIC_DEFAULT_MAX_TOKENS"),
	}
}
