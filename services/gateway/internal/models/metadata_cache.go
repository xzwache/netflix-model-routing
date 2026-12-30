package models

import (
	"context"
	"errors"
	"maps"
	"sync"
	"sync/atomic"

	"gateway/internal/routing"
)

// MetadataCache answers from memory, so requests never wait for a source.
type MetadataCache struct {
	sources []MetadataSource
	merged  atomic.Pointer[MetadataByTarget]

	refreshing  sync.Mutex
	lastFetched []MetadataByTarget // One for each source.
}

// NewMetadataCache lets each source override the ones before it.
func NewMetadataCache(sources ...MetadataSource) *MetadataCache {
	cache := &MetadataCache{sources: sources, lastFetched: make([]MetadataByTarget, len(sources))}
	cache.merged.Store(&MetadataByTarget{})
	return cache
}

// Refresh keeps the earlier metadata of a source that fails.
func (cache *MetadataCache) Refresh(ctx context.Context, targets []routing.Target) error {
	cache.refreshing.Lock()
	defer cache.refreshing.Unlock()

	var problems []error
	merged := MetadataByTarget{}
	for i, source := range cache.sources {
		fetched, err := source.FetchMetadata(ctx, targets)
		if err != nil {
			problems = append(problems, err)
			fetched = fillGaps(fetched, cache.lastFetched[i])
		}
		cache.lastFetched[i] = fetched
		for target, metadata := range fetched {
			merged[target] = merged[target].overrideWith(metadata)
		}
	}
	cache.merged.Store(&merged)
	return errors.Join(problems...)
}

func fillGaps(fetched, earlier MetadataByTarget) MetadataByTarget {
	filled := MetadataByTarget{}
	maps.Copy(filled, earlier)
	maps.Copy(filled, fetched)
	return filled
}

func (cache *MetadataCache) Find(target routing.Target) Metadata {
	return (*cache.merged.Load())[target]
}
