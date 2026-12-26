package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/migrations"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestMCPRobustSearchUsesSameRankerAndScope(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	installSearchFixtureMigrations(t, o)
	// OpenAI-compatible synthetic local provider creates intentionally equal
	// semantic vectors; the new constraint-aware stage must resolve ties.
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Input json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		var texts []string
		if err := json.Unmarshal(q.Input, &texts); err != nil {
			var one string
			if err = json.Unmarshal(q.Input, &one); err != nil {
				http.Error(w, "bad input", 400)
				return
			}
			texts = []string{one}
		}
		data := make([]map[string]any, len(texts))
		for j, text := range texts {
			vec := []float32{1, 0}
			if strings.Contains(text, "xyzqv") {
				vec = []float32{0, 1}
			}
			data[j] = map[string]any{"index": j, testEmbeddingKey: vec}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer mock.Close()
	engine, err := search.NewEmbeddingEngine(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL + "/v1", Model: "local-test", Dimensions: 2, Experimental: true, SemanticWeight: 2, LexicalWeight: 1.2, MinScore: .3, MaxHits: 100, QueryTimeout: 2 * time.Second}, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	o.r = chi.NewMux()
	o.a.mountMCPRoutes(o.r, false)
	root := o.location("Test Home", uuid.Nil)
	room := o.location("Dining Room", root)
	table := o.location("Dining Table", room)
	garage := o.location("Garage", root)
	cable := o.item("Ethernet Cable", table)
	other := o.item("Ethernet Cable", garage)
	furniture := o.item("Dining Table", table)
	require.NoError(t, engine.ReindexGroup(ctx, o.gid))
	query := map[string]any{"q": "cables in the dining room", "isLocation": false, "pageSize": 10}
	first := func(tool string, args map[string]any) map[string]any {
		t.Helper()
		var result map[string]any
		require.NoError(t, json.Unmarshal([]byte(o.ok(tool, args)), &result))
		items := result["items"].([]any)
		require.NotEmpty(t, items)
		for _, r := range items {
			require.NotEqual(t, other.String(), r.(map[string]any)["id"])
		}
		return items[0].(map[string]any)
	}
	require.Equal(t, cable.String(), first("items_list", query)["id"])
	require.Equal(t, cable.String(), first("inventory_query", query)["id"])
	require.Equal(t, cable.String(), first("items_list", map[string]any{"q": "cable", "parentIds": []string{room.String()}})["id"])
	asset := o.entity(furniture).AssetID.String()
	require.NotEmpty(t, asset)
	require.Equal(t, furniture.String(), first("items_list", map[string]any{"q": "#" + asset})["id"])
	require.Equal(t, furniture.String(), first("inventory_query", map[string]any{"q": "#" + asset})["id"])
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{"q": "cables in the dining room", "searchMode": "lexical"})), &result))
	require.Empty(t, result["items"])
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_list", map[string]any{"q": "xyzqv nonexistent"})), &result))
	require.Empty(t, result["items"])
}

func installSearchFixtureMigrations(t *testing.T, o *mcpOwner) {
	t.Helper()
	migrationFS, err := migrations.Migrations(config.DriverSqlite3)
	require.NoError(t, err)
	for _, path := range []string{"sqlite3/20261225000000_add_entity_embeddings.sql", "sqlite3/20261230000001_add_grounded_photo_vectors.sql"} {
		raw, err := fs.ReadFile(migrationFS, path)
		require.NoError(t, err)
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		_, err = o.a.db.Sql().ExecContext(context.Background(), up)
		require.NoError(t, err)
	}
}

func TestMCPRobustGroundedIndexColdToWarm(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	installSearchFixtureMigrations(t, o)
	// All text-only candidates are deliberately orthogonal to the query.
	// The learned-image mock uses dominant red/blue color as a deterministic
	// stand-in for object grounding; it makes incidental red clutter tempting.
	var imageCalls atomic.Int32
	parallel := make(chan struct{})
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/image" {
			var input map[string]string
			if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
				http.Error(w, "bad request", 400)
				return
			}
			v := []float32{0, 1}
			if input["imageBase64"] == "" {
				if strings.Contains(input["text"], "Mug A") || strings.Contains(input["text"], "crimson") {
					v = []float32{1, 0}
				}
			} else {
				switch imageCalls.Add(1) {
				case 1:
					// The first photo waits for another photo to reach the
					// image model before either can finish warming.
					select {
					case <-parallel:
					case <-r.Context().Done():
						return
					}
				case 2:
					close(parallel)
				}
				raw, err := base64.StdEncoding.DecodeString(input["imageBase64"])
				if err != nil {
					http.Error(w, "bad image", 400)
					return
				}
				im, _, err := image.Decode(bytes.NewReader(raw))
				if err != nil {
					http.Error(w, "bad image", 400)
					return
				}
				var red, blue uint64
				b := im.Bounds()
				for y := b.Min.Y; y < b.Max.Y; y++ {
					for x := b.Min.X; x < b.Max.X; x++ {
						r, _, b, _ := im.At(x, y).RGBA()
						red += uint64(r)
						blue += uint64(b)
					}
				}
				if red > blue {
					v = []float32{1, 0}
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "shared", testEmbeddingKey: v})
			return
		}
		var q struct{ Input json.RawMessage }
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		var texts []string
		if err := json.Unmarshal(q.Input, &texts); err != nil {
			var one string
			if err = json.Unmarshal(q.Input, &one); err != nil {
				http.Error(w, "bad input", 400)
				return
			}
			texts = []string{one}
		}
		data := make([]map[string]any, len(texts))
		for j, text := range texts {
			v := []float32{0, 1}
			if strings.Contains(text, "crimson") {
				v = []float32{1, 0}
			}
			data[j] = map[string]any{"index": j, testEmbeddingKey: v}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer mock.Close()
	cfg := config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL + "/v1", Model: "local-text", Dimensions: 2,
		Experimental: true, SemanticWeight: 2, LexicalWeight: 1.2, MinScore: .3, MaxHits: 100, QueryTimeout: 2 * time.Second,
		ImageSearch: true, ImageEndpoint: mock.URL + "/image", ImageModel: "shared", ImageDimensions: 2, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1, ImageTextMinScore: .25, ImageRegions: true, ImageMaxRegions: 3}
	engine, err := search.NewEmbeddingEngine(cfg, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	dir, err := os.MkdirTemp(os.TempDir(), "homebox-grounded-warmup-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "file://" + dir}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	o.r = chi.NewMux()
	o.a.mountMCPRoutes(o.r, false)
	room := o.location("Room", uuid.Nil)
	target := o.item("Mug A", room)
	distractor := o.item("Mug B", room)
	clutter := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			c := color.RGBA{0, 0, 255, 255}
			if x < 32 {
				c = color.RGBA{255, 0, 0, 255}
			}
			clutter.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, clutter))
	_, err = o.a.repos.Attachments.Create(ctx, target, repo.ItemCreateAttachment{Title: "target.png", Content: bytes.NewReader(makeTestPNG(t, color.RGBA{255, 0, 0, 255}))}, attachment.TypePhoto, true)
	require.NoError(t, err)
	_, err = o.a.repos.Attachments.Create(ctx, distractor, repo.ItemCreateAttachment{Title: "clutter.png", Content: bytes.NewReader(b.Bytes())}, attachment.TypePhoto, true)
	require.NoError(t, err)
	require.NoError(t, engine.ReindexGroup(ctx, o.gid))
	args := map[string]any{"q": "crimson object", "parentIds": []string{room.String()}, "pageSize": 10}
	query := func() []string {
		t.Helper()
		var result struct{ Items []struct{ ID string } }
		require.NoError(t, json.Unmarshal([]byte(o.ok("items_list", args)), &result))
		ids := []string{}
		for _, item := range result.Items {
			ids = append(ids, item.ID)
		}
		return ids
	}
	require.Empty(t, query(), "cold visual search must not return a partial scan")
	var ids []string
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); {
		time.Sleep(100 * time.Millisecond)
		ids = query()
		if len(ids) > 0 {
			break
		}
	}
	require.GreaterOrEqual(t, imageCalls.Load(), int32(2), "photo inference must overlap")
	require.Equal(t, []string{target.String()}, ids, "grounding must exclude red background on blue mug")
	require.Equal(t, ids, query(), "completed visual hits should be repeatable")
}
