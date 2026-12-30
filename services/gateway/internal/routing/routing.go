package routing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

type OnFailure string

const (
	Failover OnFailure = "failover" // Next model
	Fail     OnFailure = "fail"     // Return the error
)

type Target struct {
	Provider string
	Model    string
}

func (target Target) String() string { return target.Provider + "/" + target.Model }

func (target *Target) UnmarshalText(text []byte) error {
	provider, model, found := strings.Cut(string(text), "/")
	if !found || provider == "" || model == "" {
		return fmt.Errorf("model %q must look like provider/model", text)
	}
	target.Provider = provider
	target.Model = model
	return nil
}

type Route struct {
	Models    []Target  `json:"models"`
	OnFailure OnFailure `json:"on_failure"`
}

// Table holds the routes by alias. It never changes, so requests can share it safely.
type Table struct {
	routes map[string]Route
}

func Parse(data []byte, providers map[string]struct{}) (*Table, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))

	// A typo like "on_failur" must be an error, not a rule we silently ignore.
	decoder.DisallowUnknownFields()
	var routes map[string]Route
	if err := decoder.Decode(&routes); err != nil {
		return nil, fmt.Errorf("read routes: %w", err)
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, errors.New("read routes: multiple JSON values")
		}

		return nil, fmt.Errorf("read routes: trailing data: %w", err)
	}

	if len(routes) == 0 {
		return nil, errors.New("read routes: there are no routes")
	}

	var problems []error
	for _, alias := range slices.Sorted(maps.Keys(routes)) {
		if alias == "" {
			problems = append(problems, errors.New("empty route alias"))
			continue
		}

		if err := routes[alias].validate(providers); err != nil {
			problems = append(problems, fmt.Errorf("route %q: %w", alias, err))
		}
	}
	if err := errors.Join(problems...); err != nil {
		return nil, err
	}
	return &Table{routes: routes}, nil
}

func (table *Table) Find(alias string) (Route, bool) {
	route, found := table.routes[alias]
	if !found {
		return Route{}, false
	}

	route.Models = slices.Clone(route.Models)
	return route, found
}

// Models returns every model in the table once.
func (table *Table) Models() []Target {
	unique := map[Target]struct{}{}
	for _, route := range table.routes {
		for _, target := range route.Models {
			unique[target] = struct{}{}
		}
	}
	return slices.Collect(maps.Keys(unique))
}

func (route Route) validate(providers map[string]struct{}) error {
	if len(route.Models) == 0 {
		return errors.New("has no models")
	}

	seen := make(map[Target]struct{}, len(route.Models))
	for i, target := range route.Models {
		if _, known := providers[target.Provider]; !known {
			return fmt.Errorf("unknown provider %q", target.Provider)
		}
		if _, repeated := seen[target]; repeated {
			return fmt.Errorf("models[%d]: duplicate target %q", i, target)
		}
		seen[target] = struct{}{}
	}

	switch route.OnFailure {
	case Fail:
		return nil
	case Failover:
		if len(route.Models) == 1 {
			return errors.New("failover needs at least two models")
		}
		return nil
	default:
		return fmt.Errorf("on_failure must be failover or fail, not %q", route.OnFailure)
	}
}
