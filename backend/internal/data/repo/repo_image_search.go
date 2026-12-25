package repo

import (
	"context"
	"errors"
	"io"
	"sort"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"gocloud.dev/blob"
)

var ErrImageSearchDisabled = errors.New("experimental image search is disabled")
var ErrImageSearchBusy = errors.New("visual search is busy; try again shortly")

const maxVisualCandidates = 4096

func (r *EntityRepository) ImageSearchEnabled() bool {
	e, ok := r.search.(*search.EmbeddingEngine)
	return ok && e.ImageSearchEnabled()
}

// rankImages receives the already group- and filter-scoped query. No remote
// URLs are followed, only authenticated local attachment storage is read.
func (r *EntityRepository) rankImages(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, data []byte) ([]uuid.UUID, error) {
	if !r.ImageSearchEnabled() {
		return nil, ErrImageSearchDisabled
	}
	engine := r.search.(*search.EmbeddingEngine)
	release, ok := engine.TryBeginImageSearch(gid)
	if !ok {
		return nil, ErrImageSearchBusy
	}
	defer release()
	searchCtx, cancel := context.WithTimeout(ctx, engine.ImageQueryBudget())
	defer cancel()
	// Reserve part of the budget for ranking even if the query model stalls.
	queryCtx, queryCancel := context.WithTimeout(searchCtx, engine.ImageQueryBudget()/2)
	qvec, local, err := engine.ImageQueryVector(queryCtx, data)
	queryCancel()
	if errors.Is(err, context.DeadlineExceeded) && searchCtx.Err() == nil {
		qvec, err = (embed.LocalImageProvider{}).EmbedImage(searchCtx, data)
		local = true
	}
	if err != nil {
		return nil, err
	}
	ids, err := r.rankPhotoVectors(searchCtx, gid, qb, qvec, local, .5, nil)
	if !local && errors.Is(err, embed.ErrImageProvider) {
		// Recompute in fallback space, never mix incompatible scores.
		qvec, err = (embed.LocalImageProvider{}).EmbedImage(searchCtx, data)
		if err == nil {
			local = true
			ids, err = r.rankPhotoVectors(searchCtx, gid, qb, qvec, local, .5, nil)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil && len(qvec) > 0 {
		// Retain only the query vector, never the uploaded photo, for the
		// single group-scoped bounded background cache fill.
		warmQB := qb.Clone()
		engine.WarmPhotoIndex(func(warmCtx context.Context) {
			_, _ = r.rankPhotoVectors(warmCtx, gid, warmQB, qvec, local, .5, nil)
		})
		return ids, nil
	}
	return ids, err
}

// rankTextPhotos uses the learned encoder's text tower. A handcrafted or
// unavailable encoder cannot produce a compatible query; ordinary text search
// remains available. The repository passes the same filtered entity query as
// conventional search, so photos from other tenants or excluded items cannot
// consume the result cap.
func (r *EntityRepository) rankTextPhotos(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, text string, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
	engine, ok := r.search.(*search.EmbeddingEngine)
	if !ok || !engine.CrossModalEnabled() {
		return search.PhotoRankings{}, nil
	}
	release, ok := engine.TryBeginImageSearch(gid)
	if !ok {
		return search.PhotoRankings{}, nil
	}
	defer release()
	qvec, err := engine.ImageTextQueryVector(ctx, text)
	if err != nil {
		return search.PhotoRankings{}, err
	}
	if engine.Robust() {
		return r.rankGroundedTextPhotos(ctx, gid, qb, qvec, identities)
	}
	out := search.PhotoRankings{}
	if engine.IndependentPhotoEnabled() {
		out.Independent, err = r.rankPhotoVectors(ctx, gid, qb, qvec, false, engine.ImageTextMinScore(), nil)
		if errors.Is(err, context.DeadlineExceeded) {
			warmQB := qb.Clone()
			engine.WarmPhotoIndex(func(warmCtx context.Context) {
				_, _ = r.rankPhotoVectors(warmCtx, gid, warmQB, qvec, false, engine.ImageTextMinScore(), nil)
			})
		}
	}
	if !engine.JointEnabled() || ctx.Err() != nil || err != nil {
		return out, err
	}
	out.Joint, err = r.rankPhotoVectors(ctx, gid, qb, qvec, false, engine.ImageTextMinScore(), identities)
	if errors.Is(err, context.DeadlineExceeded) {
		warmQB := qb.Clone()
		engine.WarmPhotoIndex(func(warmCtx context.Context) {
			_, _ = r.rankPhotoVectors(warmCtx, gid, warmQB, qvec, false, engine.ImageTextMinScore(), identities)
		})
	}
	// Unsupported joint modality leaves independent photo ranking intact.
	return out, err
}

//nolint:gocyclo // Filtered attachment scan handles bounded reads, missing visuals, and fallback.
func (r *EntityRepository) rankPhotoVectors(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, local bool, minScore float32, identities map[uuid.UUID]string) ([]uuid.UUID, error) {
	engine := r.search.(*search.EmbeddingEngine)
	rows, err := qb.Clone().Order(ent.Asc("id")).Limit(maxVisualCandidates).WithAttachments(func(aq *ent.AttachmentQuery) {
		aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Asc("id")).Limit(maxVisualCandidates).WithThumbnail()
	}).All(ctx)
	if err != nil {
		return nil, err
	}
	bucket, err := blob.OpenBucket(ctx, r.attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()
	type scored struct {
		id    uuid.UUID
		score float32
	}
	scores := []scored{}
	var scanErr error
	processed := 0
scan:
	for _, row := range rows {
		if processed >= maxVisualCandidates {
			break
		}
		if ctx.Err() != nil {
			scanErr = ctx.Err()
			break
		}
		best := float32(-1)
		hasVector := false
		for _, a := range row.Edges.Attachments {
			if processed >= maxVisualCandidates {
				break
			}
			if a.MimeType == MimeTypeLinkURL {
				continue
			}
			if thumb := a.Edges.Thumbnail; thumb != nil {
				a = thumb
			}
			if a.Path == "" || a.MimeType == MimeTypeLinkURL {
				continue
			}
			processed++
			path := a.Path
			load := func() ([]byte, error) {
				reader, err := bucket.NewReader(ctx, r.attachments.GetFullPath(path), nil)
				if err != nil {
					return nil, err
				}
				defer func() { _ = reader.Close() }()
				return io.ReadAll(io.LimitReader(reader, embed.MaxImageBytes+1))
			}
			var v [][]float32
			var err error
			if identities != nil {
				v, err = engine.JointDocumentVectors(ctx, gid, path, identities[row.ID], load)
			} else {
				v, err = engine.ImageDocumentVectors(ctx, gid, path, local, load)
			}
			if ctx.Err() != nil {
				scanErr = ctx.Err()
				break scan
			}
			if errors.Is(err, embed.ErrImageProvider) {
				return nil, err
			}
			if err != nil {
				continue
			}
			hasVector = true
			if score := embed.BestRegionScore(qvec, v); score > best {
				best = score
			}
		}
		if !hasVector && identities != nil && processed < maxVisualCandidates {
			processed++
			vectors, err := engine.JointTextVector(ctx, gid, row.ID, identities[row.ID])
			if ctx.Err() != nil {
				scanErr = ctx.Err()
				break scan
			}
			if err == nil {
				best = embed.BestRegionScore(qvec, vectors)
			}
		}
		if best >= minScore {
			scores = append(scores, scored{row.ID, best})
		}
	}
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score != scores[j].score {
			return scores[i].score > scores[j].score
		}
		return scores[i].id.String() < scores[j].id.String()
	})
	if len(scores) > 1000 {
		scores = scores[:1000]
	}
	ids := make([]uuid.UUID, 0, len(scores))
	for _, s := range scores {
		ids = append(ids, s.id)
	}
	// Both search modes can use already-scored candidates after an internal
	// deadline; caller cancellation still propagates.
	return ids, scanErr
}
