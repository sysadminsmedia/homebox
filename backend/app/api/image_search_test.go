package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/hay-kot/httpkit/errchain"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/web/mid"
)

const testImageModelPath = "/image"
const testImageSearchPath = "/entities/search/image"
const testImageModelKey = "model"
const testEmbeddingKey = "embedding"

func testImage(t *testing.T, c color.Color) []byte {
	im := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for x := 0; x < 32; x++ {
		for y := 0; y < 32; y++ {
			im.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, im))
	return b.Bytes()
}

func TestExperimentalImageSearchAPI(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	require.Equal(t, http.StatusOK, o.rest(http.MethodGet, testImageSearchPath, o.token, nil).Code)
	require.Contains(t, o.rest(http.MethodGet, testImageSearchPath, o.token, nil).Body.String(), "\"enabled\":false")
	// Local-only mock text provider. Image search uses the independent local
	// provider; no household or remote traffic is involved.
	red := testImage(t, color.RGBA{255, 0, 0, 255})
	blue := testImage(t, color.RGBA{0, 0, 255, 255})
	var photoQueries, jointCalls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != testImageModelPath {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var input map[string]string
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(400)
			return
		}
		var vector []float32
		if input["text"] != "" && input["imageBase64"] == "" {
			photoQueries.Add(1)
			if input["text"] == "crimson ceramic object" {
				vector = []float32{1, 0}
			} else {
				vector = []float32{0, 1}
			}
		} else {
			if input["text"] != "" {
				jointCalls.Add(1)
			}
			raw, _ := base64.StdEncoding.DecodeString(input["imageBase64"])
			hash := sha256.Sum256(raw)
			blueHash := sha256.Sum256(blue)
			if hash == blueHash {
				vector = []float32{0, 1}
			} else {
				vector = []float32{1, 0}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{testImageModelKey: "shared-mock", testEmbeddingKey: vector})
	}))
	defer mock.Close()
	engine, err := search.NewEmbeddingEngine(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL, Experimental: true, ExperimentalStrategy: "legacy", ImageSearch: true, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1, ImageSemanticWeight: 1, ImageTextMinScore: .25, ImageEndpoint: mock.URL + testImageModelPath, ImageModel: "shared-mock", ImageDimensions: 2, Hybrid: true, MinScore: -1}, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	storageDir, err := os.MkdirTemp(os.TempDir(), "homebox-image-search-")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(storageDir) }()
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "file://" + storageDir}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	room := o.location("Room", uuid.Nil)
	otherRoom := o.location("Other room", uuid.Nil)
	a := o.item("Red mug", room)
	b := o.item("Blue mug", room)
	c := o.item("Red duplicate", otherRoom)
	for _, it := range []struct {
		id    uuid.UUID
		photo []byte
	}{{a, red}, {b, blue}, {c, red}} {
		_, err := o.a.repos.Attachments.Create(ctx, it.id, repo.ItemCreateAttachment{Title: "fixture.png", Content: bytes.NewReader(it.photo)}, attachment.TypePhoto, true)
		require.NoError(t, err)
	}
	// Another tenant with the same photo must not appear.
	other, err := o.a.repos.Groups.GroupCreate(ctx, "Other household", uuid.Nil)
	require.NoError(t, err)
	et, err := o.a.repos.EntityTypes.GetDefault(ctx, other.ID, false)
	require.NoError(t, err)
	d, err := o.a.repos.Entities.Create(ctx, other.ID, repo.EntityCreate{Name: "Private red mug", EntityTypeID: et.ID})
	require.NoError(t, err)
	_, err = o.a.repos.Attachments.Create(ctx, d.ID, repo.ItemCreateAttachment{Title: "fixture.png", Content: bytes.NewReader(red)}, attachment.TypePhoto, true)
	require.NoError(t, err)
	router := chi.NewMux()
	o.a.mountRoutes(router, errchain.New(mid.Errors(log.Logger)), o.a.repos)
	post := func(token, query string, data []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		part, err := writer.CreateFormFile("file", "query.png")
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
		require.NoError(t, writer.Close())
		req := httptest.NewRequest(http.MethodPost, "/api/v1/entities/search/image"+query, &buf)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, http.StatusUnauthorized, post("", "", red).Code)
	require.Equal(t, http.StatusBadRequest, post(o.token, "", []byte("not a photo")).Code)
	require.Equal(t, http.StatusBadRequest, post(o.token, "", make([]byte, 8<<20+1)).Code)
	rec := post(o.token, "?parentIds="+room.String(), red)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var result repo.EntityListResult
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Len(t, result.Items, 1, rec.Body.String())
	require.Equal(t, a, result.Items[0].ID)
	rec = post(o.token, "", red)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Len(t, result.Items, 2)
	for _, item := range result.Items {
		require.NotEqual(t, d.ID, item.ID)
	}
	textResult := func(q string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/entities?parentIds="+room.String()+"&q="+url.QueryEscape(q), nil)
		req.Header.Set("Authorization", "Bearer "+o.token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	rec = textResult("crimson ceramic object")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Len(t, result.Items, 1, rec.Body.String())
	require.Equal(t, a, result.Items[0].ID)
	require.Positive(t, photoQueries.Load(), "learned text-to-photo query should execute")
	require.Positive(t, jointCalls.Load(), "joint modality should receive sanitized identity and image together")
	n := photoQueries.Load()
	rec = textResult("999000888")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, n, photoQueries.Load(), "identifier-like query must remain local")
}

// The replacement experimental mode searches items without photos through the
// ordinary rich-text index; no joint document or photo call is needed.
func TestExperimentalNoPhotoTextSearchAPI(t *testing.T) {
	o := newMCPOwner(t)
	require.Equal(t, http.StatusOK, o.rest(http.MethodGet, testImageSearchPath, o.token, nil).Code)
	installSearchFixtureMigrations(t, o)
	var imageDocumentCalls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == testImageModelPath {
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if input["text"] != "violet glass object" {
				imageDocumentCalls.Add(1)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{testImageModelKey: "shared-mock", testEmbeddingKey: []float32{1, 0}})
			return
		}
		var input struct{ Input []string }
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		data := make([]map[string]any, len(input.Input))
		for i := range input.Input {
			data[i] = map[string]any{"index": i, testEmbeddingKey: []float32{1, 0}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer mock.Close()
	engine, err := search.NewEmbeddingEngine(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL + "/v1", Model: "text-mock", Dimensions: 2, Experimental: true, SemanticWeight: 2, ImageSearch: true, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1, ImageTextMinScore: .25, ImageEndpoint: mock.URL + testImageModelPath, ImageModel: "shared-mock", ImageDimensions: 2, QueryTimeout: time.Second, IndexTimeout: 5 * time.Second, Hybrid: true, MinScore: .3}, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "file://" + t.TempDir()}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	room := o.location("Isolated location", uuid.Nil)
	id := o.item("Mystery container", room)
	require.NoError(t, engine.ReindexGroup(context.Background(), o.gid))
	router := chi.NewMux()
	o.a.mountRoutes(router, errchain.New(mid.Errors(log.Logger)), o.a.repos)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/entities?parentIds="+room.String()+"&q="+url.QueryEscape("violet glass object"), nil)
	req.Header.Set("Authorization", "Bearer "+o.token)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var result repo.EntityListResult
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &result))
	require.Len(t, result.Items, 1)
	require.Equal(t, id, result.Items[0].ID)
	require.Zero(t, imageDocumentCalls.Load())
}

func TestExperimentalUploadedImageWarmupAPI(t *testing.T) {
	for _, mode := range []string{"upload", "independent"} {
		t.Run(mode, func(t *testing.T) { testVisualWarmup(t, mode == "upload") })
	}
}
func testVisualWarmup(t *testing.T, uploaded bool) {
	o := newMCPOwner(t)
	require.Equal(t, http.StatusOK, o.rest(http.MethodGet, testImageSearchPath, o.token, nil).Code)
	red := testImage(t, color.RGBA{255, 0, 0, 255})
	var calls atomic.Int32
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != testImageModelPath {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		var input map[string]string
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if calls.Add(1) == 2 {
			select {
			case <-r.Context().Done():
			case <-time.After(time.Second):
			}
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{testImageModelKey: "upload-mock", testEmbeddingKey: []float32{1, 0}})
	}))
	defer mock.Close()
	engine, err := search.NewEmbeddingEngine(config.EmbeddingConf{Provider: embed.ProviderOpenAI, BaseURL: mock.URL, Experimental: true, ExperimentalStrategy: "legacy", ImageSearch: true, ImageCrossModal: true, ImageSemanticWeight: 1, ImageTextMinScore: .25, ImageEndpoint: mock.URL + testImageModelPath, ImageModel: "upload-mock", ImageDimensions: 2, QueryTimeout: 200 * time.Millisecond, IndexTimeout: 5 * time.Second, MinScore: -1}, o.a.db, nil)
	require.NoError(t, err)
	defer func() { _ = engine.Close() }()
	dir, err := os.MkdirTemp(os.TempDir(), "homebox-upload-warmup-")
	require.NoError(t, err)
	defer func() { _ = os.RemoveAll(dir) }()
	o.a.repos = repo.New(o.a.db, o.a.bus, config.Storage{ConnString: "file://" + dir}, "mem://{{ .Topic }}", config.Thumbnail{}, engine)
	room := o.location("Photo room", uuid.Nil)
	id := o.item("Red item", room)
	_, err = o.a.repos.Attachments.Create(context.Background(), id, repo.ItemCreateAttachment{Title: "fixture.png", Content: bytes.NewReader(red)}, attachment.TypePhoto, true)
	require.NoError(t, err)
	router := chi.NewMux()
	o.a.mountRoutes(router, errchain.New(mid.Errors(log.Logger)), o.a.repos)
	post := func() *httptest.ResponseRecorder {
		if !uploaded {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/entities?parentIds="+room.String()+"&q="+url.QueryEscape("round shiny object"), nil)
			req.Header.Set("Authorization", "Bearer "+o.token)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			return rec
		}
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", "query.png")
		if err != nil {
			return httptest.NewRecorder()
		}
		if _, err = part.Write(red); err != nil {
			return httptest.NewRecorder()
		}
		if err = writer.Close(); err != nil {
			return httptest.NewRecorder()
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/entities/search/image?parentIds="+room.String(), &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+o.token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, http.StatusOK, post().Code)
	require.Eventually(t, func() bool { return calls.Load() >= 3 }, 5*time.Second, 20*time.Millisecond, "cold image scan must warm asynchronously")
	require.Eventually(t, func() bool {
		rec := post()
		var result repo.EntityListResult
		return rec.Code == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &result) == nil && len(result.Items) == 1 && result.Items[0].ID == id
	}, 5*time.Second, 50*time.Millisecond)
}
