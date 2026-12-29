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
	Provider          Provider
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
	if err := errors.Join(r.errs...); err != nil {
		return Config{}, err
	}
	return cfg, nil
}
