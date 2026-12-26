package search

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestExperimentalHybridScopePrivacyAndFallback(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	g2, et2 := newTestFixture(t, db)
	other, err := db.Entity.Create().SetName("Vintage Minidisc player").SetGroup(g2).SetEntityType(et2).Save(ctx)
	require.NoError(t, err)
	lt, err := db.EntityType.Create().SetName("Room").SetGroup(g).SetIsLocation(true).Save(ctx)
	require.NoError(t, err)
	root, err := db.Entity.Create().SetName("123 Fictional Street").SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	floor, err := db.Entity.Create().SetName("Upstairs").SetParent(root).SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	loc, err := db.Entity.Create().SetName("Listening room").SetParent(floor).SetGroup(g).SetEntityType(lt).Save(ctx)
	require.NoError(t, err)
	parent, err := db.Tag.Create().SetName("Audio").SetGroup(g).Save(ctx)
	require.NoError(t, err)
	child, err := db.Tag.Create().SetName("Retro media").SetParent(parent).SetGroup(g).Save(ctx)
	require.NoError(t, err)
	a, err := db.Entity.Create().SetName("Sony Disc Deck").SetDescription("Plays minidiscs. Serial: SECRET9876").SetSerialNumber("SECRET9876").SetPurchaseFrom("private dealer").SetNotes("private notes never sent").SetModelNumber("MD-42").SetGroup(g).SetEntityType(et).SetParent(loc).AddTagIDs(child.ID).Save(ctx)
	require.NoError(t, err)
	_, err = db.EntityField.Create().SetName("Product Barcode").SetType(entityfield.TypeText).SetTextValue("012345678901").SetEntity(a).Save(ctx)
	require.NoError(t, err)
	_, err = db.EntityField.Create().SetName("Aliases").SetType(entityfield.TypeText).SetTextValue("MiniDisc player").SetEntity(a).Save(ctx)
	require.NoError(t, err)
	b, err := db.Entity.Create().SetName("Minidisc cleaning kit").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .2, vecFor: func(s string) []float32 {
		if strings.Contains(strings.ToLower(s), "disc") {
			return []float32{1, 0}
		}
		return []float32{0, 1}
	}}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: "legacy", Hybrid: true, MinScore: -1, MaxHits: 1, IdentityWeight: .6, LexicalWeight: 1.2, SemanticWeight: 1}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	docs := strings.Join(prov.docTexts, "\n")
	for _, private := range []string{"SECRET9876", "012345678901", "private notes", "private dealer", "123 Fictional Street"} {
		require.NotContains(t, docs, private)
	}
	for _, public := range []string{"Location: Upstairs > Listening room", "Audio", "Retro media", "MiniDisc player", "MD-42"} {
		require.Contains(t, docs, public)
	}
	cache, err := e.loadGroupCache(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, cache.byID[a.ID], 4)
	require.NotContains(t, cache.byID, other.ID)
	before := prov.docCalls
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	require.Equal(t, before, prov.docCalls)
	// Only the selected eligible candidate can consume the one-result cap.
	p, ids, err := e.RankEligible(ctx, g.ID, "minidisc", []uuid.UUID{b.ID, other.ID})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b.ID}, ids)
	found, err := db.Entity.Query().Where(p).IDs(ctx)
	require.NoError(t, err)
	require.Equal(t, ids, found)
	p, ids, err = e.RankEligible(ctx, g.ID, "minidisc", []uuid.UUID{})
	require.NoError(t, err)
	require.Empty(t, ids)
	found, err = db.Entity.Query().Where(p).IDs(ctx)
	require.NoError(t, err)
	require.Empty(t, found)
	queries := prov.queryCalls
	for _, q := range []string{"MD-42", "012345678901", "SECRET9876"} {
		_, ids, err = e.RankEligible(ctx, g.ID, q, nil)
		require.NoError(t, err)
		require.Equal(t, []uuid.UUID{a.ID}, ids)
	}
	require.Equal(t, queries, prov.queryCalls, "identifiers must not be sent to provider")
	prov.failQueryErr = errors.New("offline")
	_, ids, err = e.RankEligible(ctx, g.ID, "Sonny", []uuid.UUID{a.ID})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.ID}, ids, "typo-tolerant lexical fallback")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = e.RankEligible(canceled, g.ID, "disc", nil)
	require.Error(t, err)
	// Switching back to stable baseline must reindex incompatible packed vectors.
	legacy := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Hybrid: true, MinScore: -1}, db, nil, false)
	defer func() { _ = legacy.Close() }()
	require.NoError(t, legacy.ReindexGroup(ctx, g.ID))
	c, err := legacy.loadGroupCache(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, c.byID[a.ID], 2)
	_, err = db.Entity.Delete().Where(entity.ID(a.ID)).Exec(ctx)
	require.NoError(t, err)
}

func TestExperimentalRRF(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	require.Equal(t, b, reciprocalRankFusion([]uuid.UUID{a, b}, []uuid.UUID{c, b}, 1, 1)[0])
}

func TestRecommendedRichRanking(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	a, err := db.Entity.Create().SetName("Silver Camera").SetDescription("A wide lens").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	b, err := db.Entity.Create().SetName("Blue case").SetDescription("Unrelated description").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "rich", dims: 2, maxBatch: 4, minScore: .2, vecFor: func(s string) []float32 {
		if strings.Contains(s, "Blue case") {
			return []float32{0, 1}
		}
		return []float32{1, 0}
	}}
	cfg := config.EmbeddingConf{Experimental: true, ExperimentalStrategy: "recommended", MinScore: -1, SemanticWeight: 2, ImageJointWeight: 1, MaxHits: 10, LexicalWeight: 1.2, ImageSearch: true, ImageCrossModal: true, ImageAllowRemote: true, ImageAPIKey: "test-key"}
	e := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	require.Contains(t, strings.Join(prov.docTexts, "\n"), "A wide lens")
	cache, err := e.loadGroupCache(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, cache.byID[a.ID], 2)
	require.Contains(t, e.storageModel(), "homebox-rich-v3")
	before := prov.queryCalls
	photo := func(context.Context, string, map[uuid.UUID]string) (PhotoRankings, error) {
		return PhotoRankings{Joint: []uuid.UUID{b.ID}, JointScores: map[uuid.UUID]float64{b.ID: .9}}, nil
	}
	_, ids, err := e.RankEligibleWithImages(ctx, g.ID, "Silver Camera", nil, photo)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.ID}, ids)
	require.Equal(t, before, prov.queryCalls)
	_, ids, err = e.RankEligibleWithImages(ctx, g.ID, "optics", nil, photo)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.ID, b.ID}, ids, "2:1 text ranking outweighs visual-only first rank")
	_, ids, err = e.RankEligibleWithImages(ctx, g.ID, "optics", nil, func(context.Context, string, map[uuid.UUID]string) (PhotoRankings, error) {
		return PhotoRankings{}, errors.New("offline")
	})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{a.ID}, ids)
}

func TestExperimentalCustomNativeDimensions(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("Camera").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "custom-native", dims: 0, maxBatch: 4, minScore: .2, vecFor: func(string) []float32 { return []float32{1, 0, 0} }}
	for _, strategy := range []string{"legacy", "recommended"} {
		e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, ExperimentalStrategy: strategy, MinScore: -1, SemanticWeight: 2, MaxHits: 10, IdentityWeight: .5}, db, nil, false)
		require.NoError(t, e.ReindexGroup(ctx, g.ID))
		cache, err := e.loadGroupCache(ctx, g.ID)
		require.NoError(t, err)
		want := 3
		if strategy == "legacy" {
			want = 6
		}
		require.Len(t, cache.byID[item.ID], want)
		_, ids, err := e.RankEligible(ctx, g.ID, "optics", nil)
		require.NoError(t, err)
		require.Equal(t, []uuid.UUID{item.ID}, ids)
		require.NoError(t, e.Close())
	}
}

func TestRichDocumentByteLimit(t *testing.T) {
	doc := experimentalDoc{identity: strings.Repeat("界", 1000), detail: strings.Repeat("😀", 2200)}
	rich := doc.rich()
	require.LessOrEqual(t, len(rich), 8000)
	require.True(t, utf8.ValidString(rich))
	require.Equal(t, "A", boundedText("A😀", 4))
}

func TestImageCacheCoalescesScopedDocument(t *testing.T) {
	db := openMigratedTestDB(t)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .2}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, ImageSearch: true}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_, _ = e.fillImageCache(context.Background(), "group-one/photo", func(context.Context) ([][]float32, error) {
			close(started)
			<-release
			return [][]float32{{1, 0}}, nil
		})
	}()
	<-started
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := e.fillImageCache(canceled, "group-one/photo", func(context.Context) ([][]float32, error) { t.Error("duplicate cache fill"); return nil, nil })
	require.ErrorIs(t, err, context.Canceled)
	close(release)
	<-done
	vectors, err := e.fillImageCache(context.Background(), "group-one/photo", func(context.Context) ([][]float32, error) { t.Error("cached vector rebuilt"); return nil, nil })
	require.NoError(t, err)
	require.Equal(t, [][]float32{{1, 0}}, vectors)
	vectors, err = e.fillImageCache(context.Background(), "group-two/photo", func(context.Context) ([][]float32, error) { return [][]float32{{0, 1}}, nil })
	require.NoError(t, err)
	require.Equal(t, [][]float32{{0, 1}}, vectors)
}

func TestForegroundImageCacheCallerDoesNotWaitForBackgroundCooldown(t *testing.T) {
	engine := newEmbeddingEngineWithProvider(&fakeEmbedProvider{}, config.EmbeddingConf{ImageSearch: true}, openMigratedTestDB(t), nil, false)
	t.Cleanup(func() { _ = engine.Close() })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	background := engine.inference.Context(ctx, true)
	waiting := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := engine.fillImageCache(background, "cache-key", func(ctx context.Context) ([][]float32, error) {
			embed.SignalInferenceWait(ctx, embed.ErrImageProvider)
			close(waiting)
			select {
			case <-release:
				embed.SignalInferenceWait(ctx, nil)
				return [][]float32{{1, 0}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		done <- err
	}()
	select {
	case <-waiting:
	case <-ctx.Done():
		t.Fatal("cache fill did not start")
	}
	_, err := engine.fillImageCache(ctx, "cache-key", func(context.Context) ([][]float32, error) {
		t.Error("duplicate cache fill")
		return nil, nil
	})
	require.ErrorIs(t, err, embed.ErrImageProvider)
	close(release)
	require.NoError(t, <-done)
}

func TestImageSearchAdmissionBudget(t *testing.T) {
	db := openMigratedTestDB(t)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .2}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, ImageSearch: true}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	gid := uuid.New()
	releases := make([]func(), 0, 4)
	for range 4 {
		release, ok := e.TryBeginImageSearch(gid)
		require.True(t, ok)
		releases = append(releases, release)
	}
	_, ok := e.TryBeginImageSearch(gid)
	require.False(t, ok)
	for _, release := range releases {
		release()
	}
	// Synthetic bucket state validates per-collection quota independently of
	// the process-wide semaphore, without calling any inference provider.
	e.imageRateMu.Lock()
	e.imageGroupRates[gid] = imageTokenBucket{last: time.Now(), tokens: 0}
	e.imageRateMu.Unlock()
	_, ok = e.TryBeginImageSearch(gid)
	require.False(t, ok)
	release, ok := e.TryBeginImageSearch(uuid.New())
	require.True(t, ok)
	release()
}
