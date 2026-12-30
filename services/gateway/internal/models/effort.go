package models

import "slices"

var effortsFromLowest = []string{"low", "medium", "high", "xhigh", "max"}

// ClosestSupportedEffort never goes above the wanted effort, because a higher
// one costs more. It returns "" if the model supports nothing that low.
func (metadata Metadata) ClosestSupportedEffort(wanted string) string {
	position := slices.Index(effortsFromLowest, wanted)
	if metadata.SupportedEfforts == nil || position < 0 {
		return wanted
	}
	for _, effort := range slices.Backward(effortsFromLowest[:position+1]) {
		if slices.Contains(metadata.SupportedEfforts, effort) {
			return effort
		}
	}
	return ""
}
