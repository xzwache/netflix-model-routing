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
	ProviderURL       string
	ProviderKey       Secret
	ProviderTimeout   time.Duration
}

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
		ProviderURL:       r.text("GATEWAY_PROVIDER_URL"),
		ProviderKey:       NewSecret(r.text("GATEWAY_PROVIDER_KEY")),
		ProviderTimeout:   r.positiveDuration("GATEWAY_PROVIDER_TIMEOUT"),
	}
	if err := errors.Join(r.errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
