package repo

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
)

func (r *EntityRepository) RobustSearchEnabled() bool {
	engine, ok := r.search.(*search.EmbeddingEngine)
	return ok && engine.Robust()
}

// RankInventoryCandidates shares the same search engine as the browser's
// items endpoint. The caller first applies its structured filters. Always
// intersect with the collection again rather than trusting caller IDs.
func (r *EntityRepository) RankInventoryCandidates(ctx context.Context, gid uuid.UUID, query string, eligible []uuid.UUID) ([]uuid.UUID, error) {
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok || !engine.Experimental() {
		return nil, fmt.Errorf("relevance mode requires experimental embedding search")
	}
	if len(eligible) == 0 {
		return []uuid.UUID{}, nil
	}
	qb := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)), entity.IDIn(eligible...))
	ids, err := qb.Clone().IDs(ctx)
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []uuid.UUID{}
	}
	_, ranked, err := engine.RankEligibleWithImages(ctx, gid, query, ids, func(photoCtx context.Context, text string, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
		return r.rankTextPhotos(photoCtx, gid, qb.Clone(), text, identities)
	})
	return ranked, err
}

func (r *EntityRepository) robustPhysicalDescendants(ctx context.Context, gid uuid.UUID, parents []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).WithParent().WithLocation().WithEntityType().All(ctx)
	if err != nil {
		return nil, err
	}
	return search.PhysicalDescendants(rows, parents), nil
}
