package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
)

func (r *EntityRepository) SearchIndexProgress(ctx context.Context, gid uuid.UUID) (search.IndexProgress, error) {
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok {
		return search.IndexProgress{}, nil
	}
	return engine.Progress(ctx, gid)
}
