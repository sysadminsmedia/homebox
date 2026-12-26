package search

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/textutils"
)

const (
	embeddingTable       = "entity_embeddings"
	embeddingDocFormat   = "v1"
	embeddingQueryCache  = 256
	embeddingMinBackoff  = 15 * time.Second
	embeddingMaxBackoff  = 5 * time.Minute
	embeddingFallbackCap = 1000
)

// embeddingReindexDebounce coalesces bursts of mutation events. Variable so
// tests can shorten it.
var embeddingReindexDebounce = 2 * time.Second

type cachedVector struct {
	id     uuid.UUID
	vector []float32
}

type cachedGroup struct {
	loaded  bool
	ready   bool
	gen     uint64
	vectors []cachedVector
	byID    map[uuid.UUID][]float32
}

// EmbeddingEngine implements Engine, Faceter, and Ranker using dense vector
// embeddings stored in entity_embeddings (SQLite BLOB / PostgreSQL BYTEA) with
// resilient DatabaseEngine fallback.
type EmbeddingEngine struct {
	provider            embed.Provider
	inference           *embed.InferenceLimits
	indexConcurrency    int
	indexWrites         chan struct{}
	textIndexPass       chan struct{}
	db                  *ent.Client
	dialect             string
	fallback            *DatabaseEngine
	maxHits             int
	minScore            float64
	hybrid              bool
	experimental        bool
	recommended         bool
	robust              bool
	groundedFingerprint string
	robustReranker      *rerankClient
	lexicalWeight       float64
	semanticWeight      float64
	identityWeight      float64
	rerankWeight        float64
	imageSearch         bool
	imageJoint          bool
	imageJointWeight    float64
	imageCrossModal     bool
	imageSemanticWeight float64
	imageTextMinScore   float64
	imageProvider       embed.ImageProvider
	imageCacheMu        sync.Mutex
	imageFlights        map[string]*imageFlight
	imageSlots          chan struct{}
	imageRateMu         sync.Mutex
	imageGlobalRate     imageTokenBucket
	imageGroupRates     map[uuid.UUID]imageTokenBucket
	imageWarmMu         sync.Mutex
	imageWarmActive     bool
	imageWarmLast       time.Time
	closed              bool
	imageCacheBytes     int
	imageCache          map[string][][]float32
	imageRegions        bool
	imageMaxRegions     int
	regionProvider      embed.RegionProvider
	queryTimeout        time.Duration
	indexTimeout        time.Duration
	circuitCooldown     time.Duration

	// In-memory vector cache per group, guarded by cacheMu.
	cacheMu sync.RWMutex
	cache   map[uuid.UUID]*cachedGroup

	// Query embedding LRU cache, guarded by qcacheMu.
	qcacheMu sync.Mutex
	qcache   *queryLRUCache

	// Circuit breaker state, guarded by cbMu.
	cbMu         sync.Mutex
	cbOpenUntil  time.Time
	cbLoggedOpen bool
	cbGen        uint64

	// Serialized background index worker state.
	workMu        sync.Mutex
	pendingAll    bool
	pendingGroups map[uuid.UUID]struct{}
	wakeCh        chan struct{}
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
}

// NewEmbeddingEngine constructs an EmbeddingEngine using cfg, starts a single
// serialized background index worker, and subscribes to entity/tag mutations.
// Initial indexing failures log a warning and fall back to DatabaseEngine with
// automatic backoff retry.
func NewEmbeddingEngine(cfg config.EmbeddingConf, db *ent.Client, bus *eventbus.EventBus) (*EmbeddingEngine, error) {
	prov, err := embed.NewProvider(cfg)
	if err != nil {
		return nil, err
	}
	return newEmbeddingEngineWithProvider(prov, cfg, db, bus, true), nil
}

func newEmbeddingEngineWithProvider(prov embed.Provider, cfg config.EmbeddingConf, db *ent.Client, bus *eventbus.EventBus, startWorker bool) *EmbeddingEngine {
	minScore := cfg.MinScore
	if minScore < 0 {
		minScore = prov.DefaultMinScore()
	}
	maxHits := cfg.MaxHits
	if maxHits <= 0 {
		maxHits = embeddingFallbackCap
	}
	queryTimeout := cfg.QueryTimeout
	if queryTimeout <= 0 {
		queryTimeout = 2 * time.Second
	}
	indexTimeout := cfg.IndexTimeout
	if indexTimeout <= 0 {
		indexTimeout = 30 * time.Second
	}
	cooldown := cfg.CircuitCooldown
	if cooldown < 0 {
		cooldown = 0
	}

	concurrency := cfg.IndexConcurrency
	if concurrency <= 0 {
		concurrency = 4
	}
	ctx, cancel := context.WithCancel(context.Background())
	e := &EmbeddingEngine{
		provider:            prov,
		inference:           embed.NewInferenceLimits(concurrency),
		indexConcurrency:    concurrency,
		indexWrites:         make(chan struct{}, 1),
		textIndexPass:       make(chan struct{}, 1),
		db:                  db,
		dialect:             db.Dialect(),
		fallback:            NewDatabaseEngine(db),
		maxHits:             maxHits,
		minScore:            minScore,
		hybrid:              cfg.Hybrid,
		experimental:        cfg.Experimental,
		recommended:         cfg.RecommendedSearch(),
		robust:              cfg.RobustSearch(),
		groundedFingerprint: groundedConfigFingerprint(cfg),
		robustReranker:      newRerankClient(cfg),
		lexicalWeight:       cfg.LexicalWeight,
		semanticWeight:      cfg.SemanticWeight,
		identityWeight:      cfg.IdentityWeight,
		rerankWeight:        cfg.RerankWeight,
		imageSearch:         cfg.ImageSearch,
		imageCrossModal:     cfg.ImageCrossModal,
		imageJoint:          cfg.ImageJoint, imageJointWeight: cfg.ImageJointWeight,
		imageSemanticWeight: cfg.ImageSemanticWeight,
		imageTextMinScore:   cfg.ImageTextMinScore,
		queryTimeout:        queryTimeout,
		indexTimeout:        indexTimeout,
		circuitCooldown:     cooldown,
		cache:               map[uuid.UUID]*cachedGroup{},
		qcache:              newQueryLRUCache(embeddingQueryCache),
		pendingGroups:       map[uuid.UUID]struct{}{},
		wakeCh:              make(chan struct{}, 1),
		ctx:                 ctx,
		cancel:              cancel,
	}

	if cfg.ImageSearch {
		e.imageProvider = embed.LocalImageProvider{}
		switch {
		case cfg.ImageProvider == config.WorkersAIProvider:
			if provider := embed.NewWorkersAIImageProvider(cfg); provider != nil {
				e.imageProvider = provider
				e.imageJoint = cfg.ImageCrossModal
			}
		case cfg.ImageEndpoint != "":
			e.imageProvider = embed.NewHTTPImageProvider(cfg)
		case cfg.GeminiEnabled():
			e.imageProvider = embed.NewGeminiImageProvider(cfg)
			e.imageJoint = cfg.ImageCrossModal
			// The measured strategy uses the joint signal, not an extra independent photo vote.
			e.imageSemanticWeight = 0
		}
		e.imageCache = map[string][][]float32{}
		e.imageFlights = map[string]*imageFlight{}
		e.imageSlots = make(chan struct{}, 4)
		e.imageGroupRates = map[uuid.UUID]imageTokenBucket{}
		e.imageRegions = cfg.ImageRegions
		e.imageMaxRegions = cfg.ImageMaxRegions
		if cfg.ImageRegionProvider == config.WorkersAIProvider {
			if provider := embed.NewWorkersAIRegionProvider(cfg); provider != nil {
				e.regionProvider = provider
			}
		} else if cfg.ImageRegionEndpoint != "" {
			e.regionProvider = embed.NewHTTPRegionProvider(cfg)
		}
	}
	if e.experimental && e.lexicalWeight == 0 && e.semanticWeight == 0 {
		e.lexicalWeight, e.semanticWeight = 1.2, 1
	}

	if bus != nil {
		onMutation := func(data any) {
			if event, ok := data.(eventbus.GroupMutationEvent); ok {
				e.scheduleGroup(event.GID)
			}
		}
		bus.Subscribe(eventbus.EventEntityMutation, onMutation)
		bus.Subscribe(eventbus.EventTagMutation, onMutation)
	}

	if startWorker {
		e.pendingAll = true
		e.wg.Add(1)
		go e.runWorker()
	}

	return e
}

// Close stops the background indexing worker and waits for it to exit.
func (e *EmbeddingEngine) Close() error {
	e.imageWarmMu.Lock()
	e.closed = true
	e.cancel()
	e.imageWarmMu.Unlock()
	e.wg.Wait()
	return nil
}

// --- Faceter delegation ------------------------------------------------------

func (e *EmbeddingEngine) SearchTags(ctx context.Context, gid uuid.UUID, query string) ([]TagFacet, error) {
	return e.fallback.SearchTags(ctx, gid, query)
}

func (e *EmbeddingEngine) FieldFacets(ctx context.Context, gid uuid.UUID) (map[string][]FieldFacet, error) {
	return e.fallback.FieldFacets(ctx, gid)
}

func (e *EmbeddingEngine) SearchFieldValues(ctx context.Context, gid uuid.UUID, field, query string) ([]FieldFacet, error) {
	return e.fallback.SearchFieldValues(ctx, gid, field, query)
}

// --- Engine & Ranker ---------------------------------------------------------

// Predicate implements Engine.
func (e *EmbeddingEngine) Predicate(ctx context.Context, gid uuid.UUID, query string) (predicate.Entity, error) {
	pred, _, err := e.Rank(ctx, gid, query)
	return pred, err
}

// Rank implements Ranker with Option A tiered ordering:
//  1. Exact matches (case- and accent-insensitive) on name, model_number, or serial_number.
//  2. Semantic vector hits (score >= minScore), descending cosine similarity.
//  3. Remaining keyword-only hits scored by cached vectors (unindexed last).
func (e *EmbeddingEngine) Rank(ctx context.Context, gid uuid.UUID, query string) (predicate.Entity, []uuid.UUID, error) {
	if e.experimental {
		return e.RankEligible(ctx, gid, query, nil)
	}
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(Tokenize(trimmed)) == 0 {
		return nil, nil, nil
	}

	// If the group isn't ready yet or the circuit breaker is open, fall back cleanly.
	if e.isCircuitOpen() {
		pred, err := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, err
	}

	groupCache, err := e.loadGroupCache(ctx, gid)
	if err != nil {
		log.Warn().Err(err).Str("group_id", gid.String()).Msg("embedding search: failed loading vectors, falling back to database search")
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}
	if !groupCache.ready {
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}

	qvec, err := e.embedQueryCached(ctx, trimmed)
	if err != nil {
		// Do not trip the shared circuit breaker on caller cancellation or deadline.
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return nil, nil, err
		}
		pred, fbErr := e.fallback.Predicate(ctx, gid, query)
		return pred, nil, fbErr
	}

	vecIDs := e.scoreGroupVectors(groupCache, qvec)
	vectorPred := entity.IDIn(vecIDs...)

	if !e.hybrid {
		return vectorPred, vecIDs, nil
	}

	dbPred, err := e.fallback.Predicate(ctx, gid, query)
	if err != nil || dbPred == nil {
		return vectorPred, vecIDs, nil
	}

	combinedPred := entity.Or(vectorPred, dbPred)
	ranked := e.buildTieredRanking(ctx, gid, trimmed, groupCache, qvec, vecIDs, dbPred)
	return combinedPred, ranked, nil
}

func (e *EmbeddingEngine) scoreGroupVectors(groupCache *cachedGroup, qvec []float32) []uuid.UUID {
	type scored struct {
		id    uuid.UUID
		score float32
	}
	vecHits := make([]scored, 0)
	for _, entry := range groupCache.vectors {
		score, err := embed.Dot(qvec, entry.vector)
		if err != nil {
			continue
		}
		if float64(score) >= e.minScore {
			vecHits = append(vecHits, scored{id: entry.id, score: score})
		}
	}
	sort.Slice(vecHits, func(i, j int) bool {
		if vecHits[i].score != vecHits[j].score {
			return vecHits[i].score > vecHits[j].score
		}
		return vecHits[i].id.String() < vecHits[j].id.String()
	})
	if len(vecHits) > e.maxHits {
		vecHits = vecHits[:e.maxHits]
	}

	vecIDs := make([]uuid.UUID, len(vecHits))
	for i, h := range vecHits {
		vecIDs[i] = h.id
	}
	return vecIDs
}

// buildTieredRanking implements Option A tiered ordering:
//  1. Exact matches on name, model_number, or serial_number.
//  2. Semantic vector hits sorted by descending cosine similarity.
//  3. Remaining keyword-only hits scored by cached vector similarity.
func (e *EmbeddingEngine) buildTieredRanking(ctx context.Context, gid uuid.UUID, trimmed string, groupCache *cachedGroup, qvec []float32, vecIDs []uuid.UUID, dbPred predicate.Entity) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(vecIDs)+32)
	ranked := make([]uuid.UUID, 0, len(vecIDs)+32)

	// Tier 1: exact (case/accent-insensitive) matches on name, model_number, or serial_number.
	exactIDs, exactErr := e.findExactMatches(ctx, gid, trimmed)
	if exactErr != nil {
		log.Warn().Err(exactErr).Msg("embedding search: exact match lookup failed")
	} else {
		for _, id := range exactIDs {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				ranked = append(ranked, id)
			}
		}
	}

	// Tier 2: semantic vector hits sorted by descending cosine similarity.
	for _, id := range vecIDs {
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ranked = append(ranked, id)
		}
	}

	// Tier 3: score all eligible keyword-only candidates before applying maxHits.
	kwIDs, kwErr := e.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid)), dbPred).
		IDs(ctx)
	if kwErr == nil && len(kwIDs) > 0 {
		type kwScored struct {
			id     uuid.UUID
			hasVec bool
			score  float32
		}
		tier3 := make([]kwScored, 0, len(kwIDs))
		for _, id := range kwIDs {
			if _, ok := seen[id]; ok {
				continue
			}
			ks := kwScored{id: id}
			if vec, ok := groupCache.byID[id]; ok {
				if sc, dErr := embed.Dot(qvec, vec); dErr == nil {
					ks.hasVec = true
					ks.score = sc
				}
			}
			tier3 = append(tier3, ks)
		}
		sort.Slice(tier3, func(i, j int) bool {
			if tier3[i].hasVec != tier3[j].hasVec {
				return tier3[i].hasVec
			}
			if tier3[i].hasVec && tier3[i].score != tier3[j].score {
				return tier3[i].score > tier3[j].score
			}
			return tier3[i].id.String() < tier3[j].id.String()
		})
		for _, ks := range tier3 {
			ranked = append(ranked, ks.id)
		}
	}

	if len(ranked) > e.maxHits {
		ranked = ranked[:e.maxHits]
	}
	return ranked
}

func (e *EmbeddingEngine) findExactMatches(ctx context.Context, gid uuid.UUID, query string) ([]uuid.UUID, error) {
	folded := textutils.Fold(strings.TrimSpace(query))
	if folded == "" {
		return nil, nil
	}

	eqFold := func(col string) func(*entsql.Selector) {
		return func(s *entsql.Selector) {
			if e.dialect == dialect.Postgres {
				unaccent := e.fallback.unaccentAvailable(ctx)
				s.Where(entsql.P(func(b *entsql.Builder) {
					if unaccent {
						b.WriteString("LOWER(unaccent(").WriteString(s.C(col)).WriteString(")) = LOWER(unaccent(").Arg(query).WriteString("))")
					} else {
						b.WriteString("LOWER(").WriteString(s.C(col)).WriteString(") = LOWER(").Arg(query).WriteString(")")
					}
				}))
				return
			}
			s.Where(entsql.P(func(b *entsql.Builder) {
				b.WriteString("hb_fold(").WriteString(s.C(col)).WriteString(") = ").Arg(folded)
			}))
		}
	}

	return e.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Or(
				predicate.Entity(eqFold(entity.FieldName)),
				predicate.Entity(eqFold(entity.FieldModelNumber)),
				predicate.Entity(eqFold(entity.FieldSerialNumber)),
			),
		).
		Order(ent.Asc(entity.FieldName), ent.Asc(entity.FieldID)).
		IDs(ctx)
}

// --- Indexing worker ---------------------------------------------------------

func (e *EmbeddingEngine) scheduleGroup(gid uuid.UUID) {
	e.workMu.Lock()
	e.pendingGroups[gid] = struct{}{}
	e.workMu.Unlock()
	e.signalWorker()
}

func (e *EmbeddingEngine) signalWorker() {
	select {
	case e.wakeCh <- struct{}{}:
	default:
	}
}

func (e *EmbeddingEngine) runWorker() {
	defer e.wg.Done()

	backoff := embeddingMinBackoff
	var nextRetryAt time.Time
	var retryTimer *time.Timer
	var retryCh <-chan time.Time

	stopRetry := func() {
		if retryTimer != nil {
			if !retryTimer.Stop() {
				select {
				case <-retryTimer.C:
				default:
				}
			}
			retryTimer = nil
			retryCh = nil
		}
	}
	defer stopRetry()

	// Kick off immediately for startup indexing.
	e.signalWorker()

	for {
		select {
		case <-e.ctx.Done():
			return
		case <-e.wakeCh:
			// Respect retry backoff even when new mutations arrive.
			if !nextRetryAt.IsZero() && time.Now().Before(nextRetryAt) {
				continue
			}
			// Debounce bursts of mutations unless this is the initial full pass.
			e.workMu.Lock()
			doAll := e.pendingAll
			e.workMu.Unlock()
			if !doAll {
				timer := time.NewTimer(embeddingReindexDebounce)
				select {
				case <-e.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		case <-retryCh:
			retryTimer = nil
			retryCh = nil
			nextRetryAt = time.Time{}
		}

		e.workMu.Lock()
		doAll := e.pendingAll
		e.pendingAll = false
		gids := make([]uuid.UUID, 0, len(e.pendingGroups))
		for gid := range e.pendingGroups {
			gids = append(gids, gid)
		}
		e.pendingGroups = map[uuid.UUID]struct{}{}
		e.workMu.Unlock()

		var failed bool
		var retryAt time.Time
		if doAll {
			if err := e.ReindexAll(e.ctx); err != nil {
				retryAt = embed.RetryAt(err)
				log.Warn().Err(err).Dur("retry_in", backoff).Msg("embedding search: initial reindex failed; falling back to database search until retry succeeds")
				e.workMu.Lock()
				e.pendingAll = true
				e.workMu.Unlock()
				failed = true
			}
		} else {
			for _, gid := range gids {
				if err := e.ReindexGroup(e.ctx, gid); err != nil {
					if at := embed.RetryAt(err); at.After(retryAt) {
						retryAt = at
					}
					log.Warn().Err(err).Str("group_id", gid.String()).Dur("retry_in", backoff).Msg("embedding search: group reindex failed; will retry")
					e.workMu.Lock()
					e.pendingGroups[gid] = struct{}{}
					e.workMu.Unlock()
					failed = true
				}
			}
		}

		if failed {
			stopRetry()
			nextRetryAt = time.Now().Add(backoff)
			if retryAt.After(nextRetryAt) {
				nextRetryAt = retryAt
			}
			retryTimer = time.NewTimer(time.Until(nextRetryAt))
			retryCh = retryTimer.C
			backoff *= 2
			if backoff > embeddingMaxBackoff {
				backoff = embeddingMaxBackoff
			}
		} else {
			stopRetry()
			nextRetryAt = time.Time{}
			backoff = embeddingMinBackoff
		}
	}
}

// ReindexAll embeds all changed/missing entities across every group.
func (e *EmbeddingEngine) ReindexAll(ctx context.Context) error {
	groups, err := e.db.Group.Query().IDs(ctx)
	if err != nil {
		return fmt.Errorf("embedding reindex: loading groups: %w", err)
	}
	var firstErr error
	for _, gid := range groups {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		firstErr = preferIndexError(firstErr, e.ReindexGroup(ctx, gid))
		if embed.RetryAt(firstErr).After(time.Now()) {
			break
		}
	}
	return firstErr
}

// ReindexGroup embeds changed/missing entities for a single group and refreshes
// its in-memory vector cache. Deleted entities are removed automatically by ON
// DELETE CASCADE.
//
//nolint:gocyclo // Existing filtering and validation branches remain explicit.
func (e *EmbeddingEngine) ReindexGroup(ctx context.Context, gid uuid.UUID) error {
	ctx = e.inference.Context(ctx, true)
	select {
	case e.textIndexPass <- struct{}{}:
		defer func() { <-e.textIndexPass }()
	case <-ctx.Done():
		return ctx.Err()
	}
	query := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).Order(ent.Asc(entity.FieldID)).WithTag().WithFields().WithParent().WithEntityType().WithLocation()
	entities, err := query.All(ctx)
	if err != nil {
		return fmt.Errorf("embedding reindex: loading entities: %w", err)
	}

	byID := make(map[uuid.UUID]*ent.Entity, len(entities))
	for _, row := range entities {
		byID[row.ID] = row
	}

	existingHashes, err := e.loadExistingHashes(ctx, gid)
	if err != nil {
		return fmt.Errorf("embedding reindex: loading existing hashes: %w", err)
	}

	var contextDocs map[uuid.UUID]experimentalDoc
	if e.experimental {
		contextDocs, err = e.experimentalDocs(ctx, gid, entities)
		if err != nil {
			return err
		}
	}
	toEmbed := make([]indexDocument, 0)
	for _, row := range entities {
		doc := e.indexDocument(row, byID, contextDocs)
		if prev, ok := existingHashes[row.ID]; ok && prev == doc.hash {
			continue
		}
		toEmbed = append(toEmbed, doc)
	}

	batchSize := e.provider.MaxBatchSize()
	if batchSize <= 0 {
		batchSize = 32
	}

	if e.experimental && !e.recommended && batchSize > 1 {
		batchSize /= 2
	}
	batches := (len(toEmbed) + batchSize - 1) / batchSize
	var firstErr error
	RunIndexJobs(ctx, e.indexConcurrency, batches, func(i int) indexBatch {
		start := i * batchSize
		chunk := toEmbed[start:min(start+batchSize, len(toEmbed))]
		vecs, err := e.embedIndexBatch(ctx, chunk)
		return indexBatch{chunk: chunk, vectors: vecs, start: start, err: err}
	}, func(batch indexBatch) bool {
		if batch.err != nil {
			log.Warn().Err(batch.err).Str("group_id", gid.String()).Int("batch_start", batch.start).Int("batch_size", len(batch.chunk)).Msg("embedding reindex: batch failed")
			firstErr = preferIndexError(firstErr, batch.err)
			return !embed.RetryAt(batch.err).After(time.Now())
		}
		firstErr = preferIndexError(firstErr, e.storeIndexBatch(ctx, gid, batch))
		return true
	})
	if ctx.Err() != nil {
		e.invalidateCache(gid)
		return ctx.Err()
	}

	if firstErr == nil {
		e.invalidateAndMarkReady(gid)
		log.Info().Str("group_id", gid.String()).Int("entities", len(entities)).Int("embedded", len(toEmbed)).Msg("embedding reindex complete")
	} else {
		e.invalidateCache(gid)
	}
	return firstErr
}

type indexBatch struct {
	chunk   []indexDocument
	vectors [][]float32
	start   int
	err     error
}

func preferIndexError(current, next error) error {
	if current == nil || embed.RetryAt(next).After(embed.RetryAt(current)) {
		return next
	}
	return current
}

func (e *EmbeddingEngine) embedIndexBatch(ctx context.Context, chunk []indexDocument) ([][]float32, error) {
	dual := e.experimental && !e.recommended
	texts := make([]string, 0, len(chunk)*2)
	for _, doc := range chunk {
		if dual {
			texts = append(texts, doc.identity)
		}
		texts = append(texts, doc.text)
	}

	var vectors [][]float32
	step := len(texts)
	if e.provider.MaxBatchSize() == 1 {
		step = 1
	}
	for start := 0; start < len(texts); start += step {
		part, err := embed.IndexDocuments(ctx, e.provider, e.indexTimeout, texts[start:start+step])
		if err != nil {
			return nil, err
		}
		if len(part) != step {
			return nil, fmt.Errorf("embedding provider returned wrong vector count")
		}
		vectors = append(vectors, part...)
	}
	if e.experimental {
		dims := e.provider.Dimensions()
		if dims == 0 {
			dims = len(vectors[0])
		}
		for _, v := range vectors {
			if dims <= 0 || len(v) != dims {
				return nil, fmt.Errorf("embedding provider returned wrong vector length")
			}
		}
	}
	return vectors, nil
}

func (e *EmbeddingEngine) storeIndexBatch(ctx context.Context, gid uuid.UUID, batch indexBatch) error {
	var firstErr error
	for i, item := range batch.chunk {
		v := batch.vectors[i]
		if e.experimental && !e.recommended {
			v = append(append([]float32(nil), batch.vectors[i*2]...), batch.vectors[i*2+1]...)
		}
		if err := e.writeIndex(ctx, func() error {
			return e.upsertEmbedding(ctx, item.id, gid, item.hash, v)
		}); err != nil {
			log.Warn().Err(err).Str("entity_id", item.id.String()).Msg("embedding reindex: upsert failed")
			firstErr = preferIndexError(firstErr, err)
		}
	}
	return firstErr
}

func (e *EmbeddingEngine) loadExistingHashes(ctx context.Context, gid uuid.UUID) (map[uuid.UUID]string, error) {
	sel := entsql.Dialect(e.dialect).
		Select("entity_id", "content_hash").
		From(entsql.Table(embeddingTable)).
		Where(entsql.And(
			entsql.EQ("group_id", gid),
			entsql.EQ("provider", e.provider.Name()),
			entsql.EQ("model", e.storageModel()),
			entsql.EQ("dimensions", e.storageDimensions()),
		))
	q, args := sel.Query()
	rows, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[uuid.UUID]string)
	for rows.Next() {
		var rawID string
		var hash string
		if err := rows.Scan(&rawID, &hash); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			continue
		}
		out[id] = hash
	}
	return out, rows.Err()
}

func (e *EmbeddingEngine) upsertEmbedding(ctx context.Context, entityID, gid uuid.UUID, hash string, vec []float32) error {
	encoded := embed.EncodeVector(vec)
	now := time.Now().UTC()

	// Guard against entities deleted mid-embed using INSERT ... SELECT ... WHERE EXISTS
	// (avoids failing the batch with a foreign-key violation).
	var b entsql.Builder
	b.SetDialect(e.dialect)
	b.WriteString("INSERT INTO ").Ident(embeddingTable).
		WriteString(" (entity_id, group_id, provider, model, dimensions, content_hash, vector, updated_at) SELECT ").
		Arg(entityID).WriteString(", ").
		Arg(gid).WriteString(", ").
		Arg(e.provider.Name()).WriteString(", ").
		Arg(e.storageModel()).WriteString(", ").
		Arg(e.storageDimensions()).WriteString(", ").
		Arg(hash).WriteString(", ").
		Arg(encoded).WriteString(", ").
		Arg(now).
		WriteString(" WHERE EXISTS (SELECT 1 FROM ").Ident(entity.Table).
		WriteString(" WHERE ").Ident(entity.FieldID).WriteString(" = ").Arg(entityID).WriteString(")").
		WriteString(" ON CONFLICT (entity_id) DO UPDATE SET ").
		WriteString("group_id = excluded.group_id, ").
		WriteString("provider = excluded.provider, ").
		WriteString("model = excluded.model, ").
		WriteString("dimensions = excluded.dimensions, ").
		WriteString("content_hash = excluded.content_hash, ").
		WriteString("vector = excluded.vector, ").
		WriteString("updated_at = excluded.updated_at")

	q, args := b.Query()
	_, err := e.db.Sql().ExecContext(ctx, q, args...)
	return err
}

// --- Vector cache (immutable snapshots) --------------------------------------

func (e *EmbeddingEngine) invalidateCache(gid uuid.UUID) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	var nextGen uint64 = 1
	var ready bool
	if cg, ok := e.cache[gid]; ok {
		nextGen = cg.gen + 1
		ready = cg.ready
	}
	e.cache[gid] = &cachedGroup{ready: ready, gen: nextGen}
}

func (e *EmbeddingEngine) invalidateAndMarkReady(gid uuid.UUID) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	var nextGen uint64 = 1
	if cg, ok := e.cache[gid]; ok {
		nextGen = cg.gen + 1
	}
	e.cache[gid] = &cachedGroup{ready: true, gen: nextGen}
}

func (e *EmbeddingEngine) loadGroupCache(ctx context.Context, gid uuid.UUID) (*cachedGroup, error) {
	e.cacheMu.RLock()
	cg, exists := e.cache[gid]
	if exists && cg.loaded {
		snapshot := cg
		e.cacheMu.RUnlock()
		return snapshot, nil
	}
	var startGen uint64
	if exists {
		startGen = cg.gen
	}
	e.cacheMu.RUnlock()

	sel := entsql.Dialect(e.dialect).
		Select("entity_id", "vector").
		From(entsql.Table(embeddingTable)).
		Where(entsql.And(
			entsql.EQ("group_id", gid),
			entsql.EQ("provider", e.provider.Name()),
			entsql.EQ("model", e.storageModel()),
			entsql.EQ("dimensions", e.storageDimensions()),
		))
	q, args := sel.Query()
	rows, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	vecs := make([]cachedVector, 0)
	byID := make(map[uuid.UUID][]float32)
	for rows.Next() {
		var rawID string
		var blob []byte
		if err := rows.Scan(&rawID, &blob); err != nil {
			return nil, err
		}
		id, err := uuid.Parse(rawID)
		if err != nil {
			continue
		}
		vec, err := embed.DecodeVector(blob)
		if err != nil {
			continue
		}
		vecs = append(vecs, cachedVector{id: id, vector: vec})
		byID[id] = vec
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()
	cur, ok := e.cache[gid]
	if ok && cur.gen != startGen {
		// Cache generation changed while loading; return an unready snapshot so
		// the caller falls back to DatabaseEngine instead of pairing stale vectors
		// with a newer generation's readiness flag.
		return &cachedGroup{ready: false, gen: cur.gen}, nil
	}
	ready := false
	if ok {
		ready = cur.ready
	}
	fresh := &cachedGroup{
		loaded:  true,
		ready:   ready,
		gen:     startGen,
		vectors: vecs,
		byID:    byID,
	}
	e.cache[gid] = fresh
	return fresh, nil
}

// --- Circuit breaker & LRU query cache ---------------------------------------

func (e *EmbeddingEngine) isCircuitOpen() bool {
	if e.circuitCooldown <= 0 {
		return false
	}
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	return time.Now().Before(e.cbOpenUntil)
}

func (e *EmbeddingEngine) recordProviderFailure(err error) {
	if e.circuitCooldown <= 0 {
		log.Warn().Err(err).Msg("embedding search: provider query failed, falling back to database search")
		return
	}
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	e.cbGen++
	if !e.cbLoggedOpen || time.Now().After(e.cbOpenUntil) {
		log.Warn().Err(err).Dur("cooldown", e.circuitCooldown).Msg("embedding search: provider failed, opening circuit breaker and falling back to database search")
		e.cbLoggedOpen = true
	}
	e.cbOpenUntil = time.Now().Add(e.circuitCooldown)
}

func (e *EmbeddingEngine) recordProviderSuccess(startGen uint64) {
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	if e.cbGen != startGen {
		return
	}
	e.cbLoggedOpen = false
	e.cbOpenUntil = time.Time{}
}

func (e *EmbeddingEngine) embedQueryCached(ctx context.Context, query string) ([]float32, error) {
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", e.provider.Name(), e.provider.Model(), e.provider.Dimensions(), textutils.Fold(query))

	e.qcacheMu.Lock()
	if vec, ok := e.qcache.get(key); ok {
		e.qcacheMu.Unlock()
		return vec, nil
	}
	e.qcacheMu.Unlock()

	e.cbMu.Lock()
	startGen := e.cbGen
	e.cbMu.Unlock()

	qCtx, cancel := context.WithTimeout(ctx, e.queryTimeout)
	defer cancel()

	vec, err := e.provider.EmbedQuery(e.inference.Context(qCtx, false), query)
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) && !embed.InferenceSuppressed(err) {
			e.recordProviderFailure(err)
		}
		return nil, err
	}
	e.recordProviderSuccess(startGen)

	e.qcacheMu.Lock()
	e.qcache.put(key, vec)
	e.qcacheMu.Unlock()
	return vec, nil
}

type lruEntry struct {
	key string
	vec []float32
}

type queryLRUCache struct {
	cap   int
	items map[string]*list.Element
	order *list.List
}

func newQueryLRUCache(capacity int) *queryLRUCache {
	return &queryLRUCache{
		cap:   capacity,
		items: make(map[string]*list.Element, capacity),
		order: list.New(),
	}
}

func (c *queryLRUCache) get(key string) ([]float32, bool) {
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	return el.Value.(*lruEntry).vec, true
}

func (c *queryLRUCache) put(key string, vec []float32) {
	if el, ok := c.items[key]; ok {
		c.order.MoveToFront(el)
		el.Value.(*lruEntry).vec = vec
		return
	}
	if c.order.Len() >= c.cap {
		back := c.order.Back()
		if back != nil {
			c.order.Remove(back)
			delete(c.items, back.Value.(*lruEntry).key)
		}
	}
	el := c.order.PushFront(&lruEntry{key: key, vec: vec})
	c.items[key] = el
}

// --- Document rendering & hashing --------------------------------------------

// buildLocationPath walks an entity's location ancestors using byID and
// returns them joined root-to-leaf with " > ". If transform is non-nil, each
// location name is passed through it and empty results are skipped. When
// skipRoot is true, the root entity (Parent == nil) is omitted.
func buildLocationPath(row *ent.Entity, byID map[uuid.UUID]*ent.Entity, skipRoot bool, transform func(string) string) string {
	var parts []string
	seen := map[uuid.UUID]bool{}
	cur := row.Edges.Location
	if cur == nil {
		cur = row.Edges.Parent
	}
	for cur != nil && !seen[cur.ID] {
		seen[cur.ID] = true
		next := byID[cur.ID]
		if next == nil {
			break
		}
		if skipRoot && next.Edges.Parent == nil {
			break
		}
		if next.Edges.EntityType != nil && next.Edges.EntityType.IsLocation {
			name := strings.TrimSpace(next.Name)
			if transform != nil {
				name = strings.TrimSpace(transform(name))
			}
			if name != "" {
				parts = append(parts, name)
			}
		}
		if next.Edges.Location != nil {
			cur = next.Edges.Location
		} else {
			cur = next.Edges.Parent
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, " > ")
}

// buildEmbeddingText renders searchable entity fields into a deterministic
// labeled text block. Tags and custom fields are sorted so Ent edge order
// never invalidates content_hash. Serial numbers and purchase_from are omitted
// for privacy and remain searchable via keyword matching in hybrid mode.
func buildEmbeddingText(e *ent.Entity, locationPath string) string {
	var b strings.Builder
	write := func(label, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(label)
		b.WriteString(": ")
		b.WriteString(val)
	}

	write("Name", e.Name)
	write("Description", e.Description)
	write("Manufacturer", e.Manufacturer)
	write("Model", e.ModelNumber)
	write("Notes", e.Notes)
	write("Location", locationPath)

	if len(e.Edges.Tag) > 0 {
		tags := make([]string, 0, len(e.Edges.Tag))
		for _, t := range e.Edges.Tag {
			if name := strings.TrimSpace(t.Name); name != "" {
				tags = append(tags, name)
			}
		}
		sort.Strings(tags)
		if len(tags) > 0 {
			write("Tags", strings.Join(tags, ", "))
		}
	}

	if len(e.Edges.Fields) > 0 {
		type kv struct{ k, v string }
		fields := make([]kv, 0, len(e.Edges.Fields))
		for _, f := range e.Edges.Fields {
			if v := strings.TrimSpace(f.TextValue); v != "" {
				fields = append(fields, kv{k: strings.TrimSpace(f.Name), v: v})
			}
		}
		sort.Slice(fields, func(i, j int) bool {
			if fields[i].k != fields[j].k {
				return fields[i].k < fields[j].k
			}
			return fields[i].v < fields[j].v
		})
		for _, f := range fields {
			if f.k != "" {
				write(f.k, f.v)
			} else {
				write("Field", f.v)
			}
		}
	}

	return b.String()
}

func hashEmbeddingText(text string) string {
	h := sha256.New()
	h.Write([]byte(embeddingDocFormat))
	h.Write([]byte{0})
	h.Write([]byte(text))
	return hex.EncodeToString(h.Sum(nil))
}
