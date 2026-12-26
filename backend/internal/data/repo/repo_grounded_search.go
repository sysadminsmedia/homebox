package repo

import (
	"context"
	"errors"
	"io"
	"sort"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"gocloud.dev/blob"
	"gocloud.dev/gcerrors"
)

// The robust strategy scores a complete, filter-scoped grounded index or uses
// no visual modality at all. It never exposes a UUID-order-dependent prefix
// of an incomplete scan. Index construction remains bounded/background.
func (r *EntityRepository) rankGroundedTextPhotos(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
	engine := r.search.(*search.EmbeddingEngine)
	eligible := make([]uuid.UUID, 0, len(identities))
	for id := range identities {
		eligible = append(eligible, id)
	}
	if len(eligible) == 0 {
		return search.PhotoRankings{}, nil
	}
	qb = qb.Clone().Where(entity.IDIn(eligible...))
	scores, err := r.groundedPhotoScores(ctx, gid, qb, qvec, identities, false)
	if err != nil {
		if errors.Is(err, search.ErrGroundedIndexIncomplete) || errors.Is(err, context.DeadlineExceeded) {
			warmQB := qb.Clone()
			engine.WarmPhotoIndex(func(warmCtx context.Context) {
				_, warmErr := r.groundedPhotoScores(warmCtx, gid, warmQB, qvec, identities, true)
				if warmErr != nil {
					log.Debug().Err(warmErr).Msg("grounded photo index warmup incomplete")
				} else {
					log.Debug().Msg("grounded photo index warmup complete")
				}
			})
		}
		log.Debug().Err(err).Msg("grounded photo search degraded to text")
		return search.PhotoRankings{}, err
	}
	ids := make([]uuid.UUID, 0, len(scores))
	for id := range scores {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if scores[ids[i]] != scores[ids[j]] {
			return scores[ids[i]] > scores[ids[j]]
		}
		return ids[i].String() < ids[j].String()
	})
	if engine.JointEnabled() {
		return search.PhotoRankings{Joint: ids, JointScores: scores}, nil
	}
	return search.PhotoRankings{Independent: ids, IndependentScores: scores}, nil
}

func (r *EntityRepository) groundedPhotoScores(ctx context.Context, gid uuid.UUID, qb *ent.EntityQuery, qvec []float32, identities map[uuid.UUID]string, prepare bool) (map[uuid.UUID]float64, error) {
	engine := r.search.(*search.EmbeddingEngine)
	// The limit is explicit: if a very large group exceeds it, fail the visual
	// stage rather than silently treating one UUID-sorted prefix as the index.
	rows, err := qb.Clone().Where(entity.HasAttachmentsWith(attachment.TypeEQ(attachment.TypePhoto))).Order(ent.Asc("id")).Limit(maxVisualCandidates + 1).WithAttachments(func(aq *ent.AttachmentQuery) {
		aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc("primary"), ent.Asc("id")).WithThumbnail()
	}).All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) > maxVisualCandidates {
		return nil, fmtIndexTooLarge()
	}
	var bucket *blob.Bucket
	if prepare {
		bucket, err = blob.OpenBucket(ctx, r.attachments.GetConnString())
		if err != nil {
			return nil, err
		}
		defer func() { _ = bucket.Close() }()
	}
	jobs, err := groundedPhotoJobs(rows)
	if err != nil {
		return nil, err
	}
	concurrency := 1
	if prepare {
		concurrency = engine.PhotoIndexConcurrency(false)
	}
	scores := make(map[uuid.UUID]float64)
	var scanErr error
	search.RunIndexJobs(ctx, concurrency, len(jobs), func(i int) groundedPhotoResult {
		job := jobs[i]
		load := func() ([]byte, error) {
			if !prepare {
				return nil, search.ErrGroundedIndexIncomplete
			}
			reader, err := bucket.NewReader(ctx, r.attachments.GetFullPath(job.path), nil)
			if err != nil {
				if gcerrors.Code(err) == gcerrors.NotFound {
					return nil, nil
				}
				return nil, err
			}
			defer func() { _ = reader.Close() }()
			return io.ReadAll(io.LimitReader(reader, embed.MaxImageBytes+1))
		}
		v, err := engine.GroundedPhotoVector(ctx, gid, job.entity, job.attachment, job.path, identities[job.entity], prepare, load)
		return groundedPhotoResult{entity: job.entity, vector: v, err: err}
	}, func(result groundedPhotoResult) bool {
		if result.err != nil {
			if scanErr == nil || embed.RetryAt(result.err).After(embed.RetryAt(scanErr)) {
				scanErr = result.err
			}
			return false
		}
		if len(result.vector) != 0 {
			if score, err := embed.Dot(qvec, result.vector); err == nil && score >= engine.ImageTextMinScore() {
				if old, ok := scores[result.entity]; !ok || float64(score) > old {
					scores[result.entity] = float64(score)
				}
			}
		}
		return true
	})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scanErr != nil {
		return nil, scanErr
	}
	return scores, nil
}

type groundedPhotoJob struct {
	entity, attachment uuid.UUID
	path               string
}

type groundedPhotoResult struct {
	entity uuid.UUID
	vector []float32
	err    error
}

func groundedPhotoJobs(rows []*ent.Entity) ([]groundedPhotoJob, error) {
	var jobs []groundedPhotoJob
	for _, row := range rows {
		// Use primary plus at most two identity-grounded alternate views.
		for _, original := range row.Edges.Attachments[:min(3, len(row.Edges.Attachments))] {
			a := original
			if thumb := original.Edges.Thumbnail; thumb != nil {
				a = thumb
			}
			if a.Path == "" || a.MimeType == MimeTypeLinkURL {
				continue
			}
			if len(jobs) == maxVisualCandidates {
				return nil, fmtIndexTooLarge()
			}
			jobs = append(jobs, groundedPhotoJob{row.ID, original.ID, a.Path})
		}
	}
	return jobs, nil
}

func fmtIndexTooLarge() error {
	return errors.New("grounded photo index exceeds bounded candidate limit")
}
