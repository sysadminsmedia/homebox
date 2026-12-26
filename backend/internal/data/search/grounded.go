package search

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const groundedTable = "grounded_photo_vectors"
const maxGroundedEntries = 4096
const maxGroundedVectorBytes = 64 << 10

var ErrGroundedIndexIncomplete = errors.New("grounded photo index incomplete")

func groundedConfigFingerprint(c config.EmbeddingConf) string {
	fingerprint := fmt.Sprintf("grounded-v2|%s|%s|%d|%d|%t|%d|%s|%s|%t|%g", c.ImageEndpoint, c.ImageModel, c.ImageDimensions, c.GeminiDimensions, c.ImageRegions, c.ImageMaxRegions, c.ImageRegionEndpoint, c.ImageRegionModel, c.ImageAllowRemote, c.ImageTextMinScore)
	// Preserve existing cache identities unless the new provider is selected.
	if c.ImageProvider == config.WorkersAIProvider {
		fingerprint += "|" + config.WorkersAIImageModel
	}
	if c.ImageRegionProvider == config.WorkersAIProvider {
		fingerprint += "|" + config.WorkersAIGroundingModel
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fingerprint)))
}

func (e *EmbeddingEngine) groundedKey(entityID, attachmentID uuid.UUID, path, identity string) string {
	mode := "photo"
	if e.JointEnabled() {
		mode = "joint"
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(e.groundedFingerprint+"\x00"+mode+"\x00"+entityID.String()+"\x00"+attachmentID.String()+"\x00"+path+"\x00"+identity)))
}

func (e *EmbeddingEngine) persistedGrounded(ctx context.Context, gid uuid.UUID, key string) ([]float32, bool, error) {
	memkey := gid.String() + "\x00grounded:" + key
	e.imageCacheMu.Lock()
	cached, ok := e.imageCache[memkey]
	e.imageCacheMu.Unlock()
	if ok && len(cached) == 1 {
		return cached[0], true, nil
	}
	sel := entsql.Dialect(e.dialect).Select("vector").From(entsql.Table(groundedTable)).Where(entsql.And(entsql.EQ("group_id", gid), entsql.EQ("cache_key", key)))
	q, args := sel.Query()
	var b []byte
	err := e.db.Sql().QueryRowContext(ctx, q, args...).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(b) > maxGroundedVectorBytes {
		return nil, false, nil
	}
	vec, err := embed.DecodeVector(b)
	if err != nil {
		return nil, false, nil
	}
	for _, v := range vec {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, false, nil
		}
	}
	e.cacheImageVectors(memkey, [][]float32{vec})
	return vec, true, nil
}

func (e *EmbeddingEngine) persistGrounded(ctx context.Context, gid, entityID, attachmentID uuid.UUID, key string, vec []float32) error {
	encoded := embed.EncodeVector(vec)
	if len(encoded) > maxGroundedVectorBytes {
		return fmt.Errorf("grounded vector exceeds cache limit")
	}
	if encoded == nil {
		encoded = []byte{}
	}
	var b entsql.Builder
	b.SetDialect(e.dialect)
	b.WriteString("INSERT INTO ").Ident(groundedTable).
		WriteString(" (group_id, entity_id, attachment_id, cache_key, vector, updated_at) VALUES (").
		Arg(gid).WriteString(", ").Arg(entityID).WriteString(", ").Arg(attachmentID).WriteString(", ").
		Arg(key).WriteString(", ").Arg(encoded).WriteString(", ").Arg(time.Now().UTC()).WriteString(")").
		WriteString(" ON CONFLICT (group_id, cache_key) DO UPDATE SET vector=excluded.vector, updated_at=excluded.updated_at")
	q, args := b.Query()
	if _, err := e.db.Sql().ExecContext(ctx, q, args...); err != nil {
		return err
	}
	// Bound stale-version and mutation buildup per group. FK cascades remove
	// deleted attachments/entities/groups; no raw photos, queries or names stored.
	var prune entsql.Builder
	prune.SetDialect(e.dialect)
	prune.WriteString("DELETE FROM ").Ident(groundedTable).WriteString(" WHERE group_id = ").Arg(gid).
		WriteString(" AND cache_key IN (SELECT cache_key FROM ").Ident(groundedTable).
		WriteString(" WHERE group_id = ").Arg(gid).
		WriteString(" ORDER BY updated_at DESC, cache_key LIMIT 4096 OFFSET ").Arg(maxGroundedEntries).WriteString(")")
	pq, pargs := prune.Query()
	_, err := e.db.Sql().ExecContext(ctx, pq, pargs...)
	if err != nil {
		return err
	}
	return nil
}

// Use the sanitized record Name line, not a user's search query or arbitrary
// notes, to identify the target object in a scene.
func groundingName(identity string) string {
	for _, line := range strings.Split(identity, "\n") {
		if name, ok := strings.CutPrefix(line, "Name: "); ok {
			return boundedText(strings.TrimSpace(name), 512)
		}
	}
	return ""
}

// Choose the strongest identity-aligned image region. A crop wins a near tie,
// avoiding the whole scene merely because it contains more objects. Never
// choose a region based on its similarity to an unrelated user query.
func groundedRegion(identity []float32, vectors [][]float32, min float32) (int, bool) {
	best, bestScore := -1, float32(-2)
	for idx, vec := range vectors {
		s, err := embed.Dot(identity, vec)
		if err != nil || s < min {
			continue
		}
		if idx > 0 {
			s += .015
		}
		if s > bestScore {
			best, bestScore = idx, s
		}
	}
	return best, best >= 0
}

// GroundedPhotoVector returns a persistent identity-targeted embedding or a
// known-empty marker. Foreground text search only reads completed entries;
// background warm-up is the only path that calls per-photo inference.
func (e *EmbeddingEngine) GroundedPhotoVector(ctx context.Context, gid, entityID, attachmentID uuid.UUID, path, identity string, prepare bool, load func() ([]byte, error)) ([]float32, error) {
	if !e.robust || !e.CrossModalEnabled() {
		return nil, fmt.Errorf("grounded visual search disabled")
	}
	key := e.groundedKey(entityID, attachmentID, path, identity)
	vec, ok, err := e.persistedGrounded(ctx, gid, key)
	if err != nil {
		return nil, err
	}
	if ok {
		return vec, nil
	}
	if !prepare {
		return nil, ErrGroundedIndexIncomplete
	}
	memkey := gid.String() + "\x00grounded:" + key
	vectors, err := e.fillImageCache(e.inference.ForegroundContext(ctx), memkey, func(ctx context.Context) ([][]float32, error) {
		vec, err := e.buildGroundedPhoto(ctx, gid, identity, load)
		if err != nil {
			return nil, err
		}
		if err = e.writeIndex(ctx, func() error {
			return e.persistGrounded(ctx, gid, entityID, attachmentID, key, vec)
		}); err != nil {
			return nil, err
		}
		return [][]float32{vec}, nil
	})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (e *EmbeddingEngine) buildGroundedPhoto(ctx context.Context, gid uuid.UUID, identity string, load func() ([]byte, error)) ([]float32, error) {
	name := groundingName(identity)
	if name == "" {
		return []float32{}, nil
	}
	p, ok := e.imageProvider.(embed.MultimodalImageProvider)
	if !ok {
		return nil, fmt.Errorf("grounding requires learned image provider")
	}
	data, err := load()
	if err != nil {
		return nil, err
	}
	// Invalid/unsupported photos are stable no-signal records, not perpetual
	// cold misses. Transient provider errors, by contrast, must be retried.
	images, err := embed.RegionImages(ctx, data, 0, nil)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return []float32{}, nil
	}
	if e.imageRegions {
		detector := embed.WithIdentityRegions(e.regionProvider, name)
		if _, native := e.regionProvider.(*embed.WorkersAIRegionProvider); native {
			// A quota or transient failure must leave the photo pending, not
			// permanently persist a geometry-only result under this model key.
			images, err = embed.PersistentRegionImages(ctx, data, e.imageMaxRegions, detector)
		} else {
			images, err = embed.GroundedRegionImages(ctx, data, e.imageMaxRegions, detector)
		}
		if err != nil {
			return nil, err
		}
	}
	nameKey := fmt.Sprintf("%s\x00ground-name:%x", gid.String(), sha256.Sum256([]byte(name)))
	idVec, err := e.fillImageCache(ctx, nameKey, func(ctx context.Context) ([][]float32, error) {
		v, err := p.EmbedText(ctx, name)
		if err != nil {
			return nil, err
		}
		return [][]float32{v}, nil
	})
	if err != nil {
		return nil, err
	}
	raw := make([][]float32, 0, len(images))
	for _, im := range images {
		v, err := p.EmbedImage(ctx, im)
		if err != nil {
			return nil, err
		}
		raw = append(raw, v)
	}
	idx, ok := groundedRegion(idVec[0], raw, float32(e.imageTextMinScore))
	if !ok {
		return []float32{}, nil
	}
	if e.JointEnabled() {
		return p.(embed.JointImageProvider).EmbedJoint(ctx, identity, images[idx])
	}
	return raw[idx], nil
}
