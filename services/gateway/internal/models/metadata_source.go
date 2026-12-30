package models

import (
	"context"

	"gateway/internal/routing"
)

type MetadataSource interface {
	// FetchMetadata can return an error together with the part that it could get.
	FetchMetadata(ctx context.Context, targets []routing.Target) (MetadataByTarget, error)
}

type MetadataByTarget map[routing.Target]Metadata
