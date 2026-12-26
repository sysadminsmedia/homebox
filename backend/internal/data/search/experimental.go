package search

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

func (e *EmbeddingEngine) Experimental() bool       { return e.experimental }
func (e *EmbeddingEngine) ImageSearchEnabled() bool { return e.experimental && e.imageSearch }

func (e *EmbeddingEngine) storageModel() string {
	if e.recommended {
		return e.provider.Model() + ":homebox-rich-v3"
	}
	if e.experimental {
		return e.provider.Model() + ":homebox-exp-v2"
	}
	return e.provider.Model()
}
func (e *EmbeddingEngine) storageDimensions() int {
	if e.experimental && !e.recommended {
		return e.provider.Dimensions() * 2
	}
	return e.provider.Dimensions()
}

type experimentalDoc struct {
	identity string
	detail   string
}

func (d experimentalDoc) rich() string { return boundedText(d.identity+"\n"+d.detail, 8000) }

var privateText = regexp.MustCompile(`(?i)https?://\S+|\b[\w.+-]+@[\w.-]+\.[a-z]{2,}\b|\b\d{8,}\b|\b(?:serial(?: number)?|license(?: key)?|password|api key|token|secret|order(?: number)?|receipt(?: number)?)\s*[:=]\s*[^\n;,]+`)

// Only semantic content, not arbitrary notes or custom fields, is sent to
// the text provider. Free-text item descriptions remain user-authored data;
// operators should still choose a trusted (preferably local) provider.
func semanticText(s string, privateValues ...string) string {
	for _, v := range privateValues {
		if strings.TrimSpace(v) != "" {
			s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(strings.TrimSpace(v))).ReplaceAllString(s, "[redacted]")
		}
	}
	return strings.TrimSpace(privateText.ReplaceAllString(s, "[redacted]"))
}

func semanticLocation(s string) string {
	// Omit root, bin labels, numeric/address-like names and untrusted URLs.
	if strings.ContainsAny(s, "@/\\") || strings.ContainsFunc(s, unicode.IsDigit) {
		return ""
	}
	f := textutils.Fold(s)
	for _, w := range []string{" street", " road", " avenue", " drive", " boulevard", " lane", " address"} {
		if strings.Contains(f, w) {
			return ""
		}
	}
	return strings.TrimSpace(s)
}

func semanticField(name string) bool {
	switch textutils.Fold(strings.TrimSpace(name)) {
	case "alias", "aliases", "alternate name", "alternate names", "color", "colour", "size", "capacity", "generation", "material", "variant", "specifications", "specs", "product type":
		return true
	}
	return false
}

//nolint:gocyclo // Build one sanitized document per item, including ancestors.
func (e *EmbeddingEngine) experimentalDocs(ctx context.Context, gid uuid.UUID, rows []*ent.Entity) (map[uuid.UUID]experimentalDoc, error) {
	tags, err := e.db.Tag.Query().Where(tag.HasGroupWith(group.ID(gid))).WithParent().All(ctx)
	if err != nil {
		return nil, err
	}
	tagByID := map[uuid.UUID]*ent.Tag{}
	for _, t := range tags {
		tagByID[t.ID] = t
	}
	byID := map[uuid.UUID]*ent.Entity{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	out := make(map[uuid.UUID]experimentalDoc, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		private := []string{row.SerialNumber, row.PurchaseFrom}
		for _, f := range row.Edges.Fields {
			if !semanticField(f.Name) && len(strings.TrimSpace(f.TextValue)) >= 4 {
				private = append(private, f.TextValue)
			}
		}
		clean := func(s string) string { return semanticText(s, private...) }
		identity := []string{"Name: " + clean(row.Name), "Manufacturer: " + clean(row.Manufacturer), "Model: " + clean(row.ModelNumber)}
		if row.Edges.EntityType != nil && row.Edges.EntityType.IsLocation {
			name := semanticLocation(clean(row.Name))
			if row.Edges.Parent == nil || name == "" {
				name = "Inventory location"
			}
			out[row.ID] = experimentalDoc{identity: name, detail: name}
			continue
		}
		if row.Edges.EntityType != nil {
			identity = append(identity, clean(row.Edges.EntityType.Name))
		}
		var details []string
		details = append(details, clean(row.Description))
		for _, f := range row.Edges.Fields {
			if semanticField(f.Name) && strings.TrimSpace(f.TextValue) != "" {
				v := clean(f.Name + ": " + f.TextValue)
				details = append(details, v)
				if strings.Contains(textutils.Fold(f.Name), "alias") || strings.Contains(textutils.Fold(f.Name), "alternate") {
					identity = append(identity, v)
				}
			}
		}
		seen := map[uuid.UUID]bool{}
		for _, initial := range row.Edges.Tag {
			for t := tagByID[initial.ID]; t != nil && !seen[t.ID]; {
				seen[t.ID] = true
				details = append(details, "Tag: "+clean(t.Name))
				if t.Edges.Parent == nil {
					break
				}
				t = tagByID[t.Edges.Parent.ID]
			}
		}
		if locPath := buildLocationPath(row, byID, true, func(s string) string {
			return semanticLocation(clean(s))
		}); locPath != "" {
			details = append(details, "Location: "+locPath)
		}
		sort.Strings(identity)
		sort.Strings(details)
		identityText := strings.TrimSpace(strings.Join(identity, "\n"))
		detailText := strings.TrimSpace(strings.Join(details, "\n"))
		if detailText == "" {
			detailText = identityText
		}
		if identityText == "" {
			identityText = "Inventory item"
		}
		if detailText == "" {
			detailText = identityText
		}
		out[row.ID] = experimentalDoc{boundedText(identityText, 2048), boundedText(detailText, 6000)}
	}
	return out, nil
}

type rankedScore struct {
	id    uuid.UUID
	score float64
}

func descending(scores []rankedScore) []uuid.UUID {
	sort.Slice(scores, func(i, j int) bool {
		if scores[i].score != scores[j].score {
			return scores[i].score > scores[j].score
		}
		return scores[i].id.String() < scores[j].id.String()
	})
	ids := make([]uuid.UUID, 0, len(scores))
	for _, s := range scores {
		ids = append(ids, s.id)
	}
	return ids
}

func reciprocalRankFusion(lexical, semantic []uuid.UUID, lw, sw float64) []uuid.UUID {
	return fuseRankings([]weightedRanking{{lexical, lw}, {semantic, sw}})
}

type weightedRanking struct {
	ids    []uuid.UUID
	weight float64
}

func fuseRankings(rankings []weightedRanking) []uuid.UUID {
	scores := map[uuid.UUID]float64{}
	for _, ranking := range rankings {
		if ranking.weight <= 0 {
			continue
		}
		for i, id := range ranking.ids {
			scores[id] += ranking.weight / float64(60+i+1)
		}
	}
	ranked := make([]rankedScore, 0, len(scores))
	for id, score := range scores {
		ranked = append(ranked, rankedScore{id, score})
	}
	return descending(ranked)
}

func fuzzyOne(a, b string) bool {
	x, y := []rune(a), []rune(b)
	if len(x) < 4 || len(x) > 40 || len(y) > 41 {
		return false
	}
	if len(x) == len(y) {
		diffs := []int{}
		for i := range x {
			if x[i] != y[i] {
				diffs = append(diffs, i)
			}
		}
		return len(diffs) <= 1 || (len(diffs) == 2 && diffs[1] == diffs[0]+1 && x[diffs[0]] == y[diffs[1]] && x[diffs[1]] == y[diffs[0]])
	}
	if len(x) > len(y) {
		x, y = y, x
	}
	if len(y)-len(x) != 1 {
		return false
	}
	j := 0
	for i := 0; i < len(y); i++ {
		if j < len(x) && x[j] == y[i] {
			j++
		}
	}
	return j == len(x)
}

func lexicalField(value, token string) float64 {
	v := textutils.Fold(value)
	if strings.Contains(v, token) {
		return 1
	}
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if fuzzyOne(token, w) {
			return 0.55
		}
	}
	return 0
}

func lexicalScore(row *ent.Entity, doc experimentalDoc, query string) float64 {
	query = textutils.Fold(strings.TrimSpace(query))
	fields := []struct {
		v string
		w float64
	}{{row.Name, 6}, {row.ModelNumber, 5}, {row.Manufacturer, 3}, {doc.identity, 3}, {row.Description, 1}, {doc.detail, 2}, {row.Notes, 0.6}, {row.SerialNumber, 5}, {row.PurchaseFrom, 1}}
	for _, f := range row.Edges.Fields {
		fields = append(fields, struct {
			v string
			w float64
		}{f.TextValue, 1})
	}
	for _, t := range row.Edges.Tag {
		fields = append(fields, struct {
			v string
			w float64
		}{t.Name, 2})
	}
	total := 0.0
	for _, token := range Tokenize(query) {
		t := textutils.Fold(token)
		best := 0.0
		for _, f := range fields {
			if score := f.w * lexicalField(f.v, t); score > best {
				best = score
			}
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	if strings.Contains(textutils.Fold(row.Name), strings.Trim(query, "\"")) {
		total += 8
	}
	return total
}

func boundedText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) {
		max--
	}
	return s[:max]
}

func queryHasPrivateIdentifier(row *ent.Entity, query string) bool {
	q := textutils.Fold(query)
	values := []string{row.SerialNumber}
	for _, f := range row.Edges.Fields {
		if !semanticField(f.Name) {
			values = append(values, f.TextValue)
		}
	}
	for _, v := range values {
		v = textutils.Fold(strings.TrimSpace(v))
		if len(v) >= 4 && strings.Contains(q, v) {
			return true
		}
	}
	return false
}

func exactIdentifier(row *ent.Entity, query string) bool {
	fold := func(v string) string { return textutils.Fold(strings.TrimSpace(v)) }
	q := fold(query)
	if q == "" {
		return false
	}
	if fold(row.SerialNumber) == q || fold(row.ModelNumber) == q {
		return true
	}
	for _, f := range row.Edges.Fields {
		switch fold(f.Name) {
		case "product barcode", "product barcode raw value", "barcode", "upc", "ean", "gtin", "box code", "box code raw value":
			if fold(f.TextValue) == q {
				return true
			}
		}
	}
	return false
}

func identifierLike(query string) bool {
	if strings.HasPrefix(query, "#") {
		return true
	}
	if strings.ContainsFunc(query, unicode.IsSpace) {
		return false
	}
	return strings.ContainsFunc(query, unicode.IsDigit)
}

// RankEligible always intersects candidate IDs before calculating or limiting
// ranks. nil means all eligible group entities, non-nil empty means no hits.
func (e *EmbeddingEngine) RankEligible(ctx context.Context, gid uuid.UUID, query string, eligible []uuid.UUID) (predicate.Entity, []uuid.UUID, error) {
	return e.RankEligibleWithImages(ctx, gid, query, eligible, nil)
}

// RankEligibleWithImages accepts a repository-scoped photo ranker. The callback
// is not invoked for identifier/local-only searches or when the learned shared
// space is disabled. It may return valid partial candidates on its own budget.
//
//nolint:gocyclo // Preserve early local-only routing and fallback semantics.
func (e *EmbeddingEngine) RankEligibleWithImages(ctx context.Context, gid uuid.UUID, query string, eligible []uuid.UUID, photoRank func(context.Context, string, map[uuid.UUID]string) (PhotoRankings, error)) (predicate.Entity, []uuid.UUID, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(Tokenize(trimmed)) == 0 {
		return nil, nil, nil
	}
	if eligible != nil && len(eligible) == 0 {
		return entity.IDIn(), nil, nil
	}
	rows, err := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).WithFields().WithTag().WithEntityType().WithParent().WithLocation().All(ctx)
	if err != nil {
		return nil, nil, err
	}
	documents, err := e.experimentalDocs(ctx, gid, rows)
	if err != nil {
		return nil, nil, err
	}
	allowed := map[uuid.UUID]bool{}
	for _, id := range eligible {
		allowed[id] = true
	}
	var intent robustIntent
	if e.robust {
		intent = buildRobustIntent(trimmed, rows)
		// Exact identity/asset and quoted phrase lookups must not be
		// accidentally narrowed by a room name occurring in an item title.
		if strings.Contains(trimmed, "\"") {
			intent.locations = nil
		} else {
			for _, row := range rows {
				if eligible != nil && !allowed[row.ID] {
					continue
				}
				if exactIdentifier(row, trimmed) || brandModelExact(row, trimmed) || matchesAssetID(row, trimmed) || textutils.Fold(strings.TrimSpace(row.Name)) == textutils.Fold(trimmed) {
					intent.locations = nil
					break
				}
			}
		}
		if len(intent.locations) > 0 {
			byID := rowByID(rows)
			restricted := make([]uuid.UUID, 0)
			for _, row := range rows {
				if (eligible == nil || allowed[row.ID]) && intent.inLocation(row, byID) {
					restricted = append(restricted, row.ID)
				}
			}
			eligible = restricted
			allowed = map[uuid.UUID]bool{}
			for _, id := range eligible {
				allowed[id] = true
			}
			if len(eligible) == 0 {
				return entity.IDIn(), nil, nil
			}
		}
		if eligible == nil {
			for _, row := range rows {
				allowed[row.ID] = true
			}
		}
	}
	exact := []rankedScore{}
	assetExact := []rankedScore{}
	lex := []rankedScore{}
	privateQuery := false
	for _, row := range rows {
		if queryHasPrivateIdentifier(row, trimmed) || exactIdentifier(row, trimmed) {
			privateQuery = true
		}
		if eligible != nil && !allowed[row.ID] {
			continue
		}
		if e.robust && matchesAssetID(row, trimmed) {
			assetExact = append(assetExact, rankedScore{row.ID, 1})
		}
		if exactIdentifier(row, trimmed) || (e.recommended && textutils.Fold(strings.TrimSpace(row.Name)) == textutils.Fold(trimmed)) || (e.robust && (brandModelExact(row, trimmed) || matchesAssetID(row, trimmed))) {
			exact = append(exact, rankedScore{row.ID, 1})
		}
		if v := lexicalScore(row, documents[row.ID], trimmed); v > 0 {
			lex = append(lex, rankedScore{row.ID, v})
		}
	}
	if len(assetExact) > 0 {
		ids := descending(assetExact)
		return entity.IDIn(ids...), ids, nil
	}
	if len(exact) > 0 {
		ids := descending(exact)
		return entity.IDIn(ids...), ids, nil
	}
	lexIDs := descending(lex)
	// Explicit and identifier-like terms stay local, even on no match.
	if privateQuery || identifierLike(trimmed) || strings.Contains(trimmed, "\"") {
		return entity.IDIn(lexIDs...), lexIDs, nil
	}
	var vecIDs []uuid.UUID
	semanticScores := map[uuid.UUID]float64{}
	queryText := trimmed
	if e.robust && len(intent.locations) > 0 {
		if len(intent.terms) == 0 {
			ids := robustRerank(intent, rows, documents, allowed, nil, nil, nil, nil, nil, nil, nil, e.minScore, e.imageTextMinScore)
			if len(ids) > e.maxHits {
				ids = ids[:e.maxHits]
			}
			return entity.IDIn(ids...), ids, nil
		}
		queryText = intent.query
	}
	if e.semanticWeight > 0 && !e.isCircuitOpen() {
		cache, cacheErr := e.loadGroupCache(ctx, gid)
		if cacheErr == nil && cache.ready {
			qvec, qerr := e.embedQueryCached(ctx, queryText)
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			if errors.Is(qerr, context.Canceled) {
				return nil, nil, qerr
			}
			if qerr == nil {
				scores := []rankedScore{}
				for _, entry := range cache.vectors {
					if eligible != nil && !allowed[entry.id] {
						continue
					}
					if e.recommended {
						if score, err := embed.Dot(qvec, entry.vector); err == nil && float64(score) >= e.minScore {
							scores = append(scores, rankedScore{entry.id, float64(score)})
							semanticScores[entry.id] = float64(score)
						}
						continue
					}
					if len(entry.vector) != 2*len(qvec) {
						continue
					}
					identity, _ := embed.Dot(qvec, entry.vector[:len(qvec)])
					detail, _ := embed.Dot(qvec, entry.vector[len(qvec):])
					score := e.identityWeight*float64(identity) + (1-e.identityWeight)*float64(detail)
					if score >= e.minScore {
						scores = append(scores, rankedScore{entry.id, score})
					}
				}
				vecIDs = descending(scores)
			}
		}
	}
	var photoIDs, jointIDs []uuid.UUID
	var photoScores, jointScores map[uuid.UUID]float64
	if photoRank != nil && e.CrossModalEnabled() {
		// Bound the extra inference stage independently of ordinary text search.
		photoCtx, cancel := context.WithTimeout(ctx, e.queryTimeout)
		identities := map[uuid.UUID]string{}
		if e.JointEnabled() || e.robust {
			for id, doc := range documents {
				if eligible == nil || allowed[id] {
					identities[id] = doc.identity
					if e.recommended {
						identities[id] = doc.rich()
					}
				}
			}
		}
		photos, _ := photoRank(photoCtx, queryText, identities)
		photoIDs, jointIDs = photos.Independent, photos.Joint
		photoScores, jointScores = photos.IndependentScores, photos.JointScores
		cancel()
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		// Defensive intersection even though the repository callback is scoped.
		if eligible != nil {
			valid := photoIDs[:0]
			for _, id := range photoIDs {
				if allowed[id] {
					valid = append(valid, id)
				}
			}
			photoIDs = valid
			valid = jointIDs[:0]
			for _, id := range jointIDs {
				if allowed[id] {
					valid = append(valid, id)
				}
			}
			jointIDs = valid
		}
	}
	if e.robust {
		ids := robustRerank(intent, rows, documents, allowed, semanticScores, jointScores, photoScores, vecIDs, jointIDs, photoIDs, lexIDs, e.minScore, e.imageTextMinScore)
		if e.robustReranker != nil && len(ids) > 0 {
			rerankCtx, cancel := context.WithTimeout(ctx, e.queryTimeout)
			if reranked, err := e.robustReranker.rankForGroup(e.inference.ForegroundContext(rerankCtx), gid, semanticText(queryText), ids, documents); err == nil {
				ids = reranked
			}
			cancel()
		}
		if len(ids) > e.maxHits {
			ids = ids[:e.maxHits]
		}
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return entity.IDIn(ids...), ids, nil
	}
	lexicalWeight := e.lexicalWeight
	if e.recommended && (len(vecIDs) > 0 || len(jointIDs) > 0) {
		// Exact matches are already handled; preserve lexical recall after the
		// benchmark-backed semantic fusion without giving lexical a third vote.
		lexicalWeight = 0
	}
	ids := fuseRankings([]weightedRanking{{lexIDs, lexicalWeight}, {vecIDs, e.semanticWeight}, {photoIDs, e.imageSemanticWeight}, {jointIDs, e.imageJointWeight}})
	if e.recommended && lexicalWeight == 0 {
		seen := make(map[uuid.UUID]bool, len(ids))
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range lexIDs {
			if !seen[id] {
				ids = append(ids, id)
			}
		}
	}
	if e.rerankWeight > 0 {
		ids = rerankLexical(ids, lex, e.rerankWeight)
	}
	if len(ids) > e.maxHits {
		ids = ids[:e.maxHits]
	}
	if ctx.Err() != nil {
		return nil, nil, fmt.Errorf("experimental search: %w", ctx.Err())
	}
	return entity.IDIn(ids...), ids, nil
}

// ImageQueryVector selects one compatible provider for the entire query. If the
// learned provider is down, the entire search switches to the local baseline.
func (e *EmbeddingEngine) ImageQueryVector(ctx context.Context, data []byte) ([]float32, bool, error) {
	ctx = e.inference.ForegroundContext(ctx)
	if !e.ImageSearchEnabled() {
		return nil, false, fmt.Errorf("image search disabled")
	}
	v, err := e.imageProvider.EmbedImage(ctx, data)
	if err == nil {
		_, local := e.imageProvider.(embed.LocalImageProvider)
		return v, local, nil
	}
	if ctx.Err() != nil {
		return nil, false, ctx.Err()
	}
	v, err = (embed.LocalImageProvider{}).EmbedImage(ctx, data)
	return v, true, err
}

// ImageDocumentVector caches only vectors, never the original attachment
// bytes. Cache keys include the group, content-addressed attachment path and
// whether the local fallback is active.
// ImageDocumentVectors retains the whole-photo vector and a bounded set of
// object/region views. Only vectors are cached; original images remain intact.
func (e *EmbeddingEngine) ImageDocumentVectors(ctx context.Context, gid uuid.UUID, path string, local bool, load func() ([]byte, error)) ([][]float32, error) {
	return e.imageDocumentVectors(ctx, gid, path, local, "", load)
}
func (e *EmbeddingEngine) JointDocumentVectors(ctx context.Context, gid uuid.UUID, path, identity string, load func() ([]byte, error)) ([][]float32, error) {
	if !e.JointEnabled() || identity == "" {
		return nil, fmt.Errorf("joint vector unavailable")
	}
	return e.imageDocumentVectors(ctx, gid, path, false, identity, load)
}
func (e *EmbeddingEngine) imageDocumentVectors(ctx context.Context, gid uuid.UUID, path string, local bool, identity string, load func() ([]byte, error)) ([][]float32, error) {
	key := gid.String() + "\x00" + path
	if identity != "" {
		key += fmt.Sprintf("\x00joint:%x", sha256.Sum256([]byte(identity)))
	}
	if local {
		key += "\x00local"
	}
	return e.fillImageCache(e.inference.ForegroundContext(ctx), key, func(ctx context.Context) ([][]float32, error) {
		data, err := load()
		if err != nil {
			return nil, err
		}
		p := e.imageProvider
		if local {
			p = embed.LocalImageProvider{}
		}
		images := [][]byte{data}
		if e.imageRegions {
			detector := e.regionProvider
			if local {
				if _, baseline := e.imageProvider.(embed.LocalImageProvider); !baseline {
					detector = nil
				}
			} // local fallback never requires a detector/service
			images, err = embed.RegionImages(ctx, data, e.imageMaxRegions, detector)
			if err != nil {
				return nil, err
			}
		}
		v := make([][]float32, 0, len(images))
		for _, im := range images {
			var vec []float32
			if identity != "" {
				vec, err = p.(embed.JointImageProvider).EmbedJoint(ctx, identity, im)
			} else {
				vec, err = p.EmbedImage(ctx, im)
			}
			if err != nil {
				return nil, err
			}
			v = append(v, vec)
		}
		return v, nil
	})
}

func (e *EmbeddingEngine) cacheImageVectors(key string, v [][]float32) {
	e.imageCacheMu.Lock()
	size := vectorBytes(v)
	const maxImageCacheBytes = 128 << 20
	if old, ok := e.imageCache[key]; ok {
		e.imageCacheBytes -= vectorBytes(old)
		delete(e.imageCache, key)
	}
	for len(e.imageCache) >= 4096 || e.imageCacheBytes+size > maxImageCacheBytes {
		if len(e.imageCache) == 0 {
			break
		}
		for k, old := range e.imageCache {
			e.imageCacheBytes -= vectorBytes(old)
			delete(e.imageCache, k)
			break
		}
	}
	if size <= maxImageCacheBytes {
		e.imageCache[key] = v
		e.imageCacheBytes += size
	}
	e.imageCacheMu.Unlock()
}

func (e *EmbeddingEngine) CrossModalEnabled() bool {
	_, learned := e.imageProvider.(embed.MultimodalImageProvider)
	return e.ImageSearchEnabled() && e.imageCrossModal && learned && (e.imageSemanticWeight > 0 || (e.imageJoint && e.imageJointWeight > 0))
}
func (e *EmbeddingEngine) ImageTextMinScore() float32 { return float32(e.imageTextMinScore) }
func (e *EmbeddingEngine) ImageTextQueryVector(ctx context.Context, text string) ([]float32, error) {
	ctx = e.inference.ForegroundContext(ctx)
	if !e.CrossModalEnabled() {
		return nil, fmt.Errorf("cross-modal search disabled")
	}
	return e.imageProvider.(embed.MultimodalImageProvider).EmbedText(ctx, text)
}

// rerankLexical is an inexpensive optional second stage. It only reorders the
// top 20 fused candidates, retaining a rank prior and normalized field score.
func rerankLexical(ids []uuid.UUID, lex []rankedScore, weight float64) []uuid.UUID {
	n := min(len(ids), 20)
	if n == 0 {
		return ids
	}
	maxScore := 0.0
	byID := map[uuid.UUID]float64{}
	for _, v := range lex {
		byID[v.id] = v.score
		if v.score > maxScore {
			maxScore = v.score
		}
	}
	if maxScore == 0 {
		return ids
	}
	scores := make([]rankedScore, 0, n)
	for i, id := range ids[:n] {
		prior := 1 - float64(i)/float64(n)
		scores = append(scores, rankedScore{id, (1-weight)*prior + weight*byID[id]/maxScore})
	}
	return append(descending(scores), ids[n:]...)
}

// PhotoRankings are separate ranked lists in the learned visual space; they
// never share raw cosine scores with the text embedding model.
type PhotoRankings struct {
	Independent, Joint []uuid.UUID
	// Raw scores are meaningful within each modality only.
	IndependentScores, JointScores map[uuid.UUID]float64
}

// JointTextVector is the Gemini fallback for items without usable photos.
func (e *EmbeddingEngine) JointTextVector(ctx context.Context, gid, id uuid.UUID, doc string) ([][]float32, error) {
	if !e.recommended || !e.JointEnabled() || doc == "" {
		return nil, fmt.Errorf("joint text fallback unavailable")
	}
	key := gid.String() + "\x00text:" + id.String() + fmt.Sprintf(":%x", sha256.Sum256([]byte(doc)))
	return e.fillImageCache(e.inference.ForegroundContext(ctx), key, func(ctx context.Context) ([][]float32, error) {
		vec, err := e.imageProvider.(embed.MultimodalImageProvider).EmbedText(ctx, doc)
		if err != nil {
			return nil, err
		}
		return [][]float32{vec}, nil
	})
}

// WarmPhotoIndex gives a single bounded background pass time to populate a
// cold cache without making the search request wait for every provider call.
func (e *EmbeddingEngine) WarmPhotoIndex(warm func(context.Context)) {
	if !e.ImageSearchEnabled() {
		return
	}
	e.imageWarmMu.Lock()
	defer e.imageWarmMu.Unlock()
	if e.closed || e.imageWarmActive || time.Since(e.imageWarmLast) < time.Minute {
		return
	}
	e.imageWarmActive = true
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer func() {
			e.imageWarmMu.Lock()
			e.imageWarmActive = false
			e.imageWarmLast = time.Now()
			e.imageWarmMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(e.ctx, 10*time.Minute)
		defer cancel()
		select {
		case e.imageSlots <- struct{}{}:
			defer func() { <-e.imageSlots }()
		case <-ctx.Done():
			return
		}
		warm(e.inference.Context(ctx, true))
	}()
}

// ImageQueryBudget is the overall inference budget for uploaded-image searches.
func (e *EmbeddingEngine) ImageQueryBudget() time.Duration { return e.queryTimeout }

func (e *EmbeddingEngine) IndependentPhotoEnabled() bool { return e.imageSemanticWeight > 0 }

func (e *EmbeddingEngine) JointEnabled() bool {
	_, ok := e.imageProvider.(embed.JointImageProvider)
	return e.CrossModalEnabled() && ok && e.imageJoint && e.imageJointWeight > 0
}

func vectorBytes(v [][]float32) int {
	n := 0
	for _, x := range v {
		n += len(x) * 4
	}
	return n
}
