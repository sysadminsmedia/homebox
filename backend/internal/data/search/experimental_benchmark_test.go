package search

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type benchItem struct{ ID, Name, Description, Manufacturer, Model string }
type benchQuery struct {
	Query    string
	Relevant []string
	Eligible []string
}
type benchFixture struct {
	Items   []benchItem
	Queries []benchQuery
	Photos  map[string]string
}

func syntheticFixture() benchFixture {
	return benchFixture{
		Items: []benchItem{
			{"a", "Portable MiniDisc recorder", "Plays and records optical audio discs", "Sony", "MD-42"},
			{"b", "Water cooled graphics card", "GPU rendering video games", "Acme", "WC-1070"},
			{"c", "Cordless drill", "Power tool with rechargeable battery", "Acme", "DR-12"},
			{"d", "Oak dining table", "Wood furniture", "Generic", ""},
			{"e", "Compact cassette recorder", "Plays magnetic tape", "Acme", "CT-12"},
			{"f", "Graphics card packaging", "Empty cardboard box for graphics card", "Acme", ""},
			{"g", "Disc cleaning kit", "Maintenance supplies for optical discs", "Generic", ""},
			{"h", "Spare portable MiniDisc player", "Music playback portable player", "Sony", "MD-43"},
			{"i", "Unknown object", "Unidentified household item", "", ""},
		},
		Photos: map[string]string{"a": "portable minidisc recorder", "b": "graphics card water cooled", "c": "cordless drill", "d": "oak dining table", "e": "cassette recorder", "f": "cardboard packaging", "g": "disc cleaning kit", "h": "portable minidisc player", "i": "red ceramic mug"},
		Queries: []benchQuery{
			{"MD-42", []string{"a"}, nil}, {"Minidisc", []string{"a", "h"}, nil}, {strings.Replace("graphics card", "a", "", 1), []string{"b"}, nil},
			{"something to play magnetic tape", []string{"e"}, nil}, {"water cooled GPU", []string{"b"}, nil},
			{"portable minidisc", []string{"h"}, []string{"h", "d"}}, {"oak dining table", []string{"d"}, nil},
			{"red ceramic mug", []string{"i"}, nil},
			{"no such refrigerator", nil, nil},
		},
	}
}

// A deterministic, intentionally simple lexical/concept vector is useful for
// reproducible CI plumbing and candidate/filter assertions, not as evidence of
// production neural ranking quality.
func fixtureVector(s string) []float32 {
	s = strings.ToLower(s)
	tokens := strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	buckets := [][]string{{"minidisc", "minidiscs", "optical", "disc"}, {"graphics", "gpu", "rendering", "video"}, {"drill", "tool", "power"}, {"table", "oak", "furniture"}, {"cassette", "tape", "magnetic"}, {"packaging", "cardboard", "empty"}, {"cleaning", "maintenance", "supplies"}, {"water", "cooled"}, {"portable", "player", "play", "playback", "recorder", "records"}, {"battery", "cordless", "rechargeable"}, {"red", "ceramic", "mug"}}
	v := make([]float32, len(buckets))
	for i, words := range buckets {
		for _, token := range tokens {
			for _, w := range words {
				if token == w {
					v[i]++
				}
			}
		}
	}
	return embed.Normalize(v)
}

type measuredProvider struct {
	embed.Provider
	queries, documents, chars int
}

func (p *measuredProvider) EmbedQuery(ctx context.Context, q string) ([]float32, error) {
	p.queries++
	p.chars += len(q)
	return p.Provider.EmbedQuery(ctx, q)
}
func (p *measuredProvider) EmbedDocuments(ctx context.Context, docs []string) ([][]float32, error) {
	p.documents += len(docs)
	for _, d := range docs {
		p.chars += len(d)
	}
	return p.Provider.EmbedDocuments(ctx, docs)
}

// Synthetic concept strings stand in for paired model photo features. No photo
// or text leaves the test process; actual HTTP modality wiring is tested in
// the API integration suite with generated images.
type benchSharedProvider struct{}

func (benchSharedProvider) EmbedImage(_ context.Context, b []byte) ([]float32, error) {
	return fixtureVector(string(b)), nil
}
func (benchSharedProvider) EmbedText(_ context.Context, s string) ([]float32, error) {
	return fixtureVector(s), nil
}
func (benchSharedProvider) EmbedJoint(_ context.Context, s string, b []byte) ([]float32, error) {
	a, v := fixtureVector(s), fixtureVector(string(b))
	for i := range a {
		a[i] += v[i]
	}
	return embed.Normalize(a), nil
}

const benchmarkJointOnly = "joint-only"

//nolint:gocyclo // Benchmark compares multiple configurations.
func TestExperimentalBenchmark(t *testing.T) {
	fixture := syntheticFixture()
	if path := os.Getenv("HBOX_BENCH_FIXTURE"); path != "" {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(b, &fixture))
	}
	require.NotEmpty(t, fixture.Items)
	require.NotEmpty(t, fixture.Queries)
	for _, variant := range []string{"baseline", "lexical", "rrf-text-only", "rrf+rerank", "image-only", "late-fusion", benchmarkJointOnly, "rrf+joint"} {
		t.Run(variant, func(t *testing.T) {
			ctx := context.Background()
			db := openMigratedTestDB(t)
			g, et := newTestFixture(t, db)
			ids := map[string]uuid.UUID{}
			names := map[uuid.UUID]string{}
			for _, it := range fixture.Items {
				row, err := db.Entity.Create().SetName(it.Name).SetDescription(it.Description).SetModelNumber(it.Model).SetManufacturer(it.Manufacturer).SetGroup(g).SetEntityType(et).Save(ctx)
				require.NoError(t, err)
				ids[it.ID] = row.ID
				names[row.ID] = it.ID
			}
			fake := &fakeEmbedProvider{name: "fixture", model: "synthetic-v1", dims: 11, maxBatch: 16, minScore: .3, vecFor: fixtureVector}
			provider := &measuredProvider{Provider: fake}
			cfg := config.EmbeddingConf{Experimental: variant != "baseline", Hybrid: true, MinScore: -1, MaxHits: 10, LexicalWeight: 1.2, SemanticWeight: 1, IdentityWeight: .65}
			if variant == "lexical" {
				cfg.SemanticWeight = 0
			}
			if variant == "rrf+rerank" {
				cfg.RerankWeight = .3
			}
			photoEnabled := variant == "image-only" || variant == "late-fusion" || variant == benchmarkJointOnly || variant == "rrf+joint"
			jointEnabled := variant == benchmarkJointOnly || variant == "rrf+joint"
			cfg.ImageSearch = photoEnabled
			cfg.ImageCrossModal = photoEnabled
			cfg.ImageSemanticWeight = 1
			cfg.ImageJoint = jointEnabled
			cfg.ImageJointWeight = 1
			engine := newEmbeddingEngineWithProvider(provider, cfg, db, nil, false)
			if photoEnabled {
				engine.imageProvider = benchSharedProvider{}
			}
			if variant == "image-only" || variant == benchmarkJointOnly {
				engine.lexicalWeight = 0
				engine.semanticWeight = 0
			}
			if variant == benchmarkJointOnly {
				engine.imageSemanticWeight = 1
			} // callback supplies joint list only
			var imageQueries, imageDocs, jointDocs int
			defer func() { _ = engine.Close() }()
			if variant != "lexical" && variant != "image-only" && variant != benchmarkJointOnly {
				require.NoError(t, engine.ReindexGroup(ctx, g.ID))
			}
			var recall, mrr, ndcg float64
			positive, negative, correctEmpty := 0, 0, 0
			latencies := []float64{}
			for _, q := range fixture.Queries {
				var eligible []uuid.UUID
				if q.Eligible != nil {
					eligible = []uuid.UUID{}
					for _, id := range q.Eligible {
						eligible = append(eligible, ids[id])
					}
				}
				start := time.Now()
				var ranked []uuid.UUID
				var err error
				if variant == "baseline" {
					_, ranked, err = engine.Rank(ctx, g.ID, q.Query)
					if eligible != nil {
						allow := map[uuid.UUID]bool{}
						for _, id := range eligible {
							allow[id] = true
						}
						filtered := []uuid.UUID{}
						for _, id := range ranked {
							if allow[id] {
								filtered = append(filtered, id)
							}
						}
						ranked = filtered
					}
				} else {
					_, ranked, err = engine.RankEligibleWithImages(ctx, g.ID, q.Query, eligible, func(ctx context.Context, text string, identities map[uuid.UUID]string) (PhotoRankings, error) {
						if !photoEnabled {
							return PhotoRankings{}, nil
						}
						imageQueries++
						p := benchSharedProvider{}
						qvec, _ := p.EmbedText(ctx, text)
						allowed := map[uuid.UUID]bool{}
						for _, id := range eligible {
							allowed[id] = true
						}
						var independent, joint []rankedScore
						for id, concept := range fixture.Photos {
							uuid, ok := ids[id]
							if !ok || (eligible != nil && !allowed[uuid]) {
								continue
							}
							if variant != benchmarkJointOnly {
								imageDocs++
								v, _ := p.EmbedImage(ctx, []byte(concept))
								score, _ := embed.Dot(qvec, v)
								if score >= .3 {
									independent = append(independent, rankedScore{uuid, float64(score)})
								}
							}
							if jointEnabled {
								jointDocs++
								v, _ := p.EmbedJoint(ctx, identities[uuid], []byte(concept))
								score, _ := embed.Dot(qvec, v)
								if score >= .3 {
									joint = append(joint, rankedScore{uuid, float64(score)})
								}
							}
						}
						return PhotoRankings{Independent: descending(independent), Joint: descending(joint)}, nil
					})
				}
				require.NoError(t, err)
				latencies = append(latencies, float64(time.Since(start).Microseconds())/1000)
				if len(q.Relevant) == 0 {
					negative++
					if len(ranked) == 0 {
						correctEmpty++
					}
					continue
				}
				positive++
				relevant := map[string]bool{}
				for _, id := range q.Relevant {
					relevant[id] = true
				}
				hit, rr, dcg := 0, 0.0, 0.0
				for i, id := range ranked {
					if i >= 10 {
						break
					}
					if relevant[names[id]] {
						hit++
						if rr == 0 {
							rr = 1 / float64(i+1)
						}
						dcg += 1 / math.Log2(float64(i+2))
					}
				}
				ideal := 0.0
				for i := 0; i < min(10, len(relevant)); i++ {
					ideal += 1 / math.Log2(float64(i+2))
				}
				recall += float64(hit) / float64(len(relevant))
				mrr += rr
				ndcg += dcg / ideal
			}
			sort.Float64s(latencies)
			t.Logf("queries=%d Recall@10=%.3f MRR@10=%.3f nDCG@10=%.3f empty_no_match=%d/%d p95_ms=%.3f provider_query_calls=%d documents=%d submitted_chars=%d photo_query_calls=%d photo_document_calls=%d joint_document_calls=%d actual_provider_spend=$0 (synthetic provider)", len(fixture.Queries), recall/float64(max(positive, 1)), mrr/float64(max(positive, 1)), ndcg/float64(max(positive, 1)), correctEmpty, negative, latencies[int(math.Ceil(.95*float64(len(latencies))))-1], provider.queries, provider.documents, provider.chars, imageQueries, imageDocs, jointDocs)
		})
	}
}
