package config

import (
	"fmt"
	"log/slog"
	"strconv"
	"time"
)

type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) fail(name, problem string) {
	r.errs = append(r.errs, fmt.Errorf("%s %s", name, problem))
}

func (r *reader) text(name string) string {
	value := r.getenv(name)
	if value == "" {
		r.fail(name, "is not set")
	}
	return value
}

func (r *reader) level(name string) slog.Level {
	var level slog.Level
	value := r.text(name)
	if value == "" {
		return level
	}
	if err := level.UnmarshalText([]byte(value)); err != nil {
		r.fail(name, "must be debug, info, warn or error")
	}
	return level
}

func (r *reader) parseDuration(name string) (time.Duration, bool) {
	value := r.text(name)
	if value == "" {
		return 0, false
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration < 0 {
		r.fail(name, "must be a duration like 5s or 2m")
		return 0, false
	}

	return duration, true
}

func (r *reader) duration(name string) time.Duration {
	duration, _ := r.parseDuration(name)
	return duration
}

// positiveDuration refuses 0, because net/http reads it as "no limit".
func (r *reader) positiveDuration(name string) time.Duration {
	duration, ok := r.parseDuration(name)
	if ok && duration == 0 {
		r.fail(name, "must be more than 0")
	}

	return duration
}

func (r *reader) positiveNumber(name string) int64 {
	value := r.text(name)
	if value == "" {
		return 0
	}

	number, err := strconv.ParseInt(value, 10, 64)
	if err != nil || number <= 0 {
		r.fail(name, "must be a whole number more than 0")
		return 0
	}
	return number
}
