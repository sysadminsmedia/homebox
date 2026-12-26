package search

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// Synthetic, deliberately adversarial dense ranks. These regressions do not
// require remote models, credentials, or a user's actual inventory.
func TestRobustNaturalLanguageRegressions(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	lt, err := db.EntityType.Create().SetName("Room").SetIsLocation(true).SetGroup(g).Save(ctx)
	require.NoError(t, err)
	location := func(name string, parent *ent.Entity) *ent.Entity {
		c := db.Entity.Create().SetName(name).SetGroup(g).SetEntityType(lt)
		if parent != nil {
			c.SetParent(parent)
		}
		r, err := c.Save(ctx)
		require.NoError(t, err)
		return r
	}
	root := location("Test Home", nil)
	dining := location("Dining Room", root)
	table := location("Dining Table", dining)
	garage := location("Garage", root)
	item := func(name, desc, model, brand string, loc *ent.Entity) *ent.Entity {
		c := db.Entity.Create().SetName(name).SetDescription(desc).SetModelNumber(model).SetManufacturer(brand).SetGroup(g).SetEntityType(et)
		if loc != nil {
			c.SetParent(loc)
		}
		r, err := c.Save(ctx)
		require.NoError(t, err)
		return r
	}
	television := item("Acme 77-inch OLED TV", "A large television", "TV77X", "Acme", dining)
	_, err = db.Entity.UpdateOneID(television.ID).SetAssetID(321).Save(ctx)
	require.NoError(t, err)
	box := item("Acme 50-inch TV Empty Carton", "television packaging", "BOX50", "Acme", garage)
	streamer := item("TV Streaming Player", "watch movies on a large television", "", "", dining)
	smallTV := item("Acme 50-inch TV", "small television", "TV50X", "Acme", garage)
	power := item("Cordless Drill", "electric motor and tool battery", "", "", garage)
	manual := item("Manual Hex Screwdriver Set", "hand tools", "", "", garage)
	yard := item("Battery Charger", "charger for cordless power tool", "", "", garage)
	cam := item("Dual USB Camera Battery Charger", "charges camera batteries", "", "", table)
	cable := item("Ethernet Cable", "network cable", "", "", table)
	otherCable := item("USB Cable", "cable", "", "", garage)
	adapter := item("AC Power Cord", "cable", "", "", table)
	_, err = db.Entity.UpdateOneID(adapter.ID).SetParent(streamer).SetLocation(table).Save(ctx)
	require.NoError(t, err)
	cases := item("Red Modular Tool Cases", "stackable toolbox", "", "", garage)
	truck := item("Red Hand Truck", "shop storage equipment", "", "", garage)
	nas := item("Network Storage Server", "network attached storage", "", "", garage)
	switchDevice := item("Network Switch", "small network device used with storage", "", "", garage)
	white := item("White Compact Camera", "fixed lens", "", "", dining)
	black := item("Black Compact Camera", "fixed lens", "", "", dining)
	otherGroup, otherET := newTestFixture(t, db)
	cross, err := db.Entity.Create().SetName("Acme 77-inch OLED TV").SetGroup(otherGroup).SetEntityType(otherET).Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "robust-test", dims: 2, maxBatch: 16, minScore: .3, vecFor: func(s string) []float32 {
		if strings.Contains(s, "xyzqv") {
			return []float32{0, 1}
		}
		return []float32{1, 0}
	}}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, SemanticWeight: 2, LexicalWeight: 1.2, MinScore: -1, MaxHits: 100}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	ask := func(q string) []uuid.UUID {
		t.Helper()
		_, ids, err := e.RankEligible(ctx, g.ID, q, nil)
		require.NoError(t, err, q)
		require.NotContains(t, ids, cross.ID)
		return ids
	}
	for _, tc := range []struct {
		query    string
		top      uuid.UUID
		excluded []uuid.UUID
	}{
		{"large TV", television.ID, []uuid.UUID{box.ID, streamer.ID}},
		{"television over 65 inches", television.ID, []uuid.UUID{smallTV.ID, box.ID}},
		{"power tools", power.ID, []uuid.UUID{manual.ID, yard.ID}},
		{"camera battery charger", cam.ID, []uuid.UUID{yard.ID}},
		{"red stackable tool cases", cases.ID, []uuid.UUID{truck.ID}},
		{"small computer for network storage", nas.ID, []uuid.UUID{switchDevice.ID}},
		{"camera not black", white.ID, []uuid.UUID{black.ID}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			ids := ask(tc.query)
			require.NotEmpty(t, ids)
			require.Equal(t, tc.top, ids[0])
			for _, id := range tc.excluded {
				require.NotContains(t, ids, id)
			}
		})
	}
	ids := ask("cables in the dining room")
	require.Contains(t, ids, cable.ID)
	require.Contains(t, ids, adapter.ID)
	require.NotContains(t, ids, otherCable.ID)
	require.Equal(t, []uuid.UUID{television.ID}, ask("Acme TV77X"))
	calls := prov.queryCalls
	require.Equal(t, []uuid.UUID{television.ID}, ask("000-321"))
	require.Equal(t, calls, prov.queryCalls, "asset lookup stays local")
	require.Empty(t, ask("xyzqv nonexistent"))
	_, ids, err = e.RankEligible(ctx, g.ID, "large TV", []uuid.UUID{smallTV.ID, cross.ID})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{smallTV.ID}, ids)
	// Strong constraints cannot cause an excluded/other-tenant item to enter.
	_, ids, err = e.RankEligible(ctx, g.ID, "cables in the dining room", []uuid.UUID{otherCable.ID})
	require.NoError(t, err)
	require.Empty(t, ids)
}

func TestGroundedRegionIgnoresUnrelatedCrop(t *testing.T) {
	// The central target and incidental background object are orthogonal.
	// Grounding always selects the target before the user's query exists.
	idx, ok := groundedRegion([]float32{1, 0}, [][]float32{{.5, .5}, {0, 1}, {1, 0}}, .25)
	require.True(t, ok)
	require.Equal(t, 2, idx)
	_, ok = groundedRegion([]float32{1, 0}, [][]float32{{0, 1}}, .25)
	require.False(t, ok)
}

func TestGroundedVectorPersistenceAndCascade(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("Target").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	photo, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("photo").SetPath("fixture").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3}
	cfg := config.EmbeddingConf{Experimental: true, ImageSearch: true}
	e := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	key := e.groundedKey(item.ID, photo.ID, "fixture", "Name: Target")
	require.NoError(t, e.persistGrounded(ctx, g.ID, item.ID, photo.ID, key, []float32{1, 0}))
	require.NoError(t, e.Close())
	// New engine proves this is persistent, not an in-memory cache hit.
	e2 := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	t.Cleanup(func() { _ = e2.Close() })
	vec, ok, err := e2.persistedGrounded(ctx, g.ID, key)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, []float32{1, 0}, vec)
	_, ok, err = e2.persistedGrounded(ctx, uuid.New(), key)
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, db.Attachment.DeleteOne(photo).Exec(ctx))
	// Verify cascade directly in the DB; a cached row can never be selected
	// by subsequent group-scoped attachment enumeration after deletion.
	var count int
	require.NoError(t, db.Sql().QueryRowContext(ctx, "SELECT COUNT(*) FROM grounded_photo_vectors").Scan(&count))
	require.Zero(t, count)
}

func TestOptionalRerankerRejectsInvalidAndSupportsAbstention(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	var invalid atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query     string
			Documents []string
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Query != "test query" || len(body.Documents) != 2 {
			http.Error(w, "bad request", 400)
			return
		}
		out := `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}]}`
		if invalid.Load() {
			out = `{"results":[{"index":1,"relevance_score":0.9},{"index":1,"relevance_score":0.5}]}`
		}
		_, _ = w.Write([]byte(out))
	}))
	defer server.Close()
	c := newRerankClient(config.EmbeddingConf{Experimental: true, RobustRerankEndpoint: server.URL, RobustRerankModel: "test", RobustRerankMinScore: .5, QueryTimeout: time.Second})
	require.NotNil(t, c)
	docs := map[uuid.UUID]experimentalDoc{a: {identity: "Unrelated"}, b: {identity: "Target"}}
	ids, err := c.rank(context.Background(), "test query", []uuid.UUID{a, b}, docs)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b}, ids)
	invalid.Store(true)
	_, err = c.rank(context.Background(), "test query", []uuid.UUID{a, b}, docs)
	require.Error(t, err)
}

type groundedMockProvider struct{ calls atomic.Int32 }

func (p *groundedMockProvider) EmbedText(context.Context, string) ([]float32, error) {
	p.calls.Add(1)
	return []float32{1, 0}, nil
}
func (p *groundedMockProvider) EmbedImage(context.Context, []byte) ([]float32, error) {
	p.calls.Add(1)
	return []float32{1, 0}, nil
}
func (p *groundedMockProvider) EmbedJoint(context.Context, string, []byte) ([]float32, error) {
	p.calls.Add(1)
	return []float32{0, 1}, nil
}

func TestGroundedColdReadNeverCallsProvider(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("Target Object").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	photo, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("image").SetPath("fixture-image").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3}
	cfg := config.EmbeddingConf{Experimental: true, ImageSearch: true, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1, ImageTextMinScore: .25}
	e := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	mock := &groundedMockProvider{}
	e.imageProvider = mock
	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	loads := 0
	load := func() ([]byte, error) { loads++; return data.Bytes(), nil }
	_, err = e.GroundedPhotoVector(ctx, g.ID, item.ID, photo.ID, photo.Path, "Name: Target Object", false, load)
	require.ErrorIs(t, err, ErrGroundedIndexIncomplete)
	require.Zero(t, mock.calls.Load())
	require.Zero(t, loads)
	v, err := e.GroundedPhotoVector(ctx, g.ID, item.ID, photo.ID, photo.Path, "Name: Target Object", true, load)
	require.NoError(t, err)
	require.Equal(t, []float32{0, 1}, v)
	require.EqualValues(t, 3, mock.calls.Load())
	require.Equal(t, 1, loads)
	require.NoError(t, e.Close())
	e2 := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	e2.imageProvider = mock
	t.Cleanup(func() { _ = e2.Close() })
	v, err = e2.GroundedPhotoVector(ctx, g.ID, item.ID, photo.ID, photo.Path, "Name: Target Object", false, load)
	require.NoError(t, err)
	require.Equal(t, []float32{0, 1}, v)
	require.EqualValues(t, 3, mock.calls.Load())
	require.Equal(t, 1, loads)
	_, err = e2.GroundedPhotoVector(ctx, g.ID, item.ID, photo.ID, photo.Path, "Name: Renamed Target", false, load)
	require.ErrorIs(t, err, ErrGroundedIndexIncomplete)
}

// Review regressions: do not require the photo modality for confident semantic
// text matches, lose private/local fields during rank fusion, or veto a camera
// accessory when the accessory itself is what was requested.
func TestRobustTextAndExplicitAccessoryRecall(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	camera, err := db.Entity.Create().SetName("Canon EOS R6").SetDescription("Mirrorless digital camera").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	modelOnly, err := db.Entity.Create().SetName("Canon RP").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	lens, err := db.Entity.Create().SetName("Canon EF Lens").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	private, err := db.Entity.Create().SetName("Unmarked item").SetNotes("Frobnicating").SetPurchaseFrom("AcmeRetailer").SetDescription("Zirconium").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "review", dims: 2, maxBatch: 16, minScore: .3, vecFor: func(s string) []float32 {
		if strings.Contains(s, "camera") || strings.Contains(s, "Canon") {
			return []float32{1, 0}
		}
		return []float32{0, 1}
	}}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, SemanticWeight: 2, MinScore: .3, MaxHits: 100}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	_, ids, err := e.RankEligible(ctx, g.ID, "camera", nil)
	require.NoError(t, err)
	require.Contains(t, ids, camera.ID)
	require.Contains(t, ids, modelOnly.ID, "strong semantic text alone must be sufficient for a simple object class")
	require.NotContains(t, ids, lens.ID)
	_, ids, err = e.RankEligible(ctx, g.ID, "Canon camera lens", nil)
	require.NoError(t, err)
	require.NotEmpty(t, ids)
	require.Equal(t, lens.ID, ids[0])
	// Simulate the provider being offline; lexical recall works without
	// sending the stored notes or purchase-source document to it.
	prov.failQueryErr = context.DeadlineExceeded
	for _, query := range []string{"frobnicating", "AcmeRetailer", "zirconium"} {
		_, ids, err = e.RankEligible(ctx, g.ID, query, nil)
		require.NoError(t, err)
		require.Contains(t, ids, private.ID, query)
	}
	require.NotContains(t, strings.Join(prov.docTexts, " "), "Frobnicating")
}

// Review regression: accessory modifiers must not override the requested
// device, nor make a product's empty carton an accessory result.
func TestRobustAccessoryModifiersAndPackaging(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	add := func(name string) *ent.Entity {
		t.Helper()
		row, err := db.Entity.Create().SetName(name).SetGroup(g).SetEntityType(et).Save(ctx)
		require.NoError(t, err)
		return row
	}
	camera := add("Compact Camera")
	bundle := add("Canon Camera with Lens")
	lens := add("Canon Camera Lens")
	box := add("Camera Lens Empty Box")
	manual := add("Camera Lens Operating Manual")
	prov := &fakeEmbedProvider{name: "fake", model: "review", dims: 2, maxBatch: 16, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	e := newEmbeddingEngineWithProvider(prov, config.EmbeddingConf{Experimental: true, SemanticWeight: 2, MinScore: .3, MaxHits: 100}, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	prov.failQueryErr = context.DeadlineExceeded
	for _, query := range []string{"camera without lens", "camera with a lens", "camera not lens"} {
		_, ids, err := e.RankEligible(ctx, g.ID, query, nil)
		require.NoError(t, err)
		require.NotEmpty(t, ids, query)
		require.Contains(t, ids, camera.ID, query)
		require.Contains(t, ids, bundle.ID, query)
		require.NotContains(t, ids, lens.ID, query)
	}
	for _, query := range []string{"camera lens", "lens for camera"} {
		_, ids, err := e.RankEligible(ctx, g.ID, query, nil)
		require.NoError(t, err)
		require.NotEmpty(t, ids, query)
		require.Equal(t, lens.ID, ids[0], query)
		require.NotContains(t, ids, bundle.ID, query)
		require.NotContains(t, ids, box.ID, query)
		require.NotContains(t, ids, manual.ID, query)
	}
	for query, id := range map[string]uuid.UUID{"camera lens empty box": box.ID, "camera lens manual": manual.ID} {
		_, ids, err := e.RankEligible(ctx, g.ID, query, nil)
		require.NoError(t, err)
		require.NotEmpty(t, ids, query)
		require.Equal(t, id, ids[0], query)
	}
}

type rerankRoundTripper func(*http.Request) (*http.Response, error)

func (f rerankRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestRobustOpenRouterRerankRequestPrivacy(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	client := newRerankClient(config.EmbeddingConf{Provider: "openrouter", Experimental: true, APIKey: "test-key"})
	require.NotNil(t, client)
	client.client.Transport = rerankRoundTripper(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, config.OpenRouterRerankEndpoint, r.URL.String())
		require.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		var body rerankRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, config.OpenRouterRerankModel, body.Model)
		require.Equal(t, 2, body.TopN)
		require.Equal(t, "camera lens", body.Query)
		require.Equal(t, &rerankProviderPrivacy{DataCollection: "deny", ZDR: true}, body.Provider)
		rec := httptest.NewRecorder()
		_, _ = rec.WriteString(`{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}]}`)
		return rec.Result(), nil
	})
	ids, err := client.rank(context.Background(), "camera lens", []uuid.UUID{a, b}, map[uuid.UUID]experimentalDoc{a: {identity: "Unrelated"}, b: {identity: "Lens"}})
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b, a}, ids)
}

type workersInferenceFunc func(context.Context, any, any) error

func (f workersInferenceFunc) Call(ctx context.Context, in, out any) error {
	return f(ctx, in, out)
}

func TestWorkersAIRerankerLogitsAndValidation(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	c := config.EmbeddingConf{Experimental: true, RobustRerankProvider: config.WorkersAIProvider, RobustRerankAllowRemote: true, WorkersAIAccountID: "0123456789abcdef0123456789abcdef", WorkersAIAPIKey: "test-only"}
	client := newRerankClient(c)
	require.NotNil(t, client)
	require.NotNil(t, client.workersAI)
	invalid := false
	client.workersAI = workersInferenceFunc(func(_ context.Context, in, out any) error {
		req := in.(map[string]any)
		require.Equal(t, "camera lens", req["query"])
		require.Equal(t, 2, req["top_k"])
		require.Len(t, req["contexts"], 2)
		resp := `{"response":[{"id":1,"score":4},{"id":0,"score":-4}]}`
		if invalid {
			resp = `{"response":[{"id":1,"score":4},{"id":1,"score":-4}]}`
		}
		return json.Unmarshal([]byte(resp), out)
	})
	docs := map[uuid.UUID]experimentalDoc{a: {identity: "Unrelated"}, b: {identity: "Lens"}}
	ids, err := client.rank(context.Background(), "camera lens", []uuid.UUID{a, b}, docs)
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{b, a}, ids)
	invalid = true
	_, err = client.rank(context.Background(), "camera lens", ids, docs)
	require.Error(t, err)
	c.RobustRerankAllowRemote = false
	require.Nil(t, newRerankClient(c))
}

func TestWorkersAIGroundedCacheIdentity(t *testing.T) {
	cfg := config.EmbeddingConf{Experimental: true, ImageSearch: true, ImageAllowRemote: true}
	original := groundedConfigFingerprint(cfg)
	cfg.WorkersAIAPIKey = "not-in-fingerprint"
	require.Equal(t, original, groundedConfigFingerprint(cfg))
	cfg.ImageRegionProvider = config.WorkersAIProvider
	region := groundedConfigFingerprint(cfg)
	require.NotEqual(t, original, region)
	cfg.ImageProvider = config.WorkersAIProvider
	require.NotEqual(t, region, groundedConfigFingerprint(cfg))
}
