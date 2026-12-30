package models

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"gateway/internal/routing"
)

// MetadataAPI is what each provider with a metadata endpoint implements.
type MetadataAPI interface {
	FetchModelMetadata(ctx context.Context, model string) (Metadata, error)
}

type ProviderAPISource struct {
	provider string
	api      MetadataAPI
}

func NewProviderAPISource(provider string, api MetadataAPI) *ProviderAPISource {
	return &ProviderAPISource{provider: provider, api: api}
}

func (source *ProviderAPISource) FetchMetadata(ctx context.Context, targets []routing.Target) (MetadataByTarget, error) {
	var (
		calls    sync.WaitGroup
		results  sync.Mutex
		fetched  = MetadataByTarget{}
		problems []error
	)
	for _, target := range targets {
		if target.Provider != source.provider {
			continue
		}
		calls.Go(func() {
			metadata, err := source.api.FetchModelMetadata(ctx, target.Model)

			results.Lock()
			defer results.Unlock()
			if err != nil {
				problems = append(problems, fmt.Errorf("fetch metadata of %q: %w", target, err))
				return
			}
			fetched[target] = metadata
		})
	}
	calls.Wait()
	return fetched, errors.Join(problems...)
}
