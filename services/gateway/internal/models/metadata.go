// Package models knows what each model supports.
package models

import (
	"fmt"
	"slices"
)

// Metadata describes one model. A nil or empty field means "unknown", but
// SupportedEfforts with no items means that the model has no effort setting.
type Metadata struct {
	SupportedEfforts       []string               `json:"supported_efforts"`
	SystemMessagePlacement SystemMessagePlacement `json:"system_message_placement"`
}

type SystemMessagePlacement string

const (
	SystemAnywhere    SystemMessagePlacement = "anywhere"
	SystemOnlyAtStart SystemMessagePlacement = "only_at_start"
)

func (metadata Metadata) overrideWith(other Metadata) Metadata {
	if other.SupportedEfforts != nil {
		metadata.SupportedEfforts = other.SupportedEfforts
	}
	if other.SystemMessagePlacement != "" {
		metadata.SystemMessagePlacement = other.SystemMessagePlacement
	}
	return metadata
}

func (metadata Metadata) validate() error {
	for _, effort := range metadata.SupportedEfforts {
		if !slices.Contains(effortsFromLowest, effort) {
			return fmt.Errorf("unknown effort %q", effort)
		}
	}
	switch metadata.SystemMessagePlacement {
	case "", SystemAnywhere, SystemOnlyAtStart:
		return nil
	default:
		return fmt.Errorf("system_message_placement must be %s or %s, not %q",
			SystemAnywhere, SystemOnlyAtStart, metadata.SystemMessagePlacement)
	}
}
