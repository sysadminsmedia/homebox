package embed

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const testEmbeddingKey = "embedding"

const testIndexKey = "index"

func TestOpenRouterProvider_QueryDocPrefixAndReordering(t *testing.T) {
	var lastAuth, lastReferer, lastTitle string
	var lastReq openAIEmbedRequest
	var decodeErr error

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/embeddings", r.URL.Path)
		lastAuth = r.Header.Get("Authorization")
		lastReferer = r.Header.Get("HTTP-Referer")
		lastTitle = r.Header.Get("X-Title")
		decodeErr = json.NewDecoder(r.Body).Decode(&lastReq)

		w.Header().Set("Content-Type", "application/json")
		if len(lastReq.Input) == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{testIndexKey: 0, testEmbeddingKey: []float32{3, 4, 0, 0}},
				},
			})
			return
		}
		// Return out of order to verify index reordering.
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{testIndexKey: 1, testEmbeddingKey: []float32{0, 2, 0, 0}},
				{testIndexKey: 0, testEmbeddingKey: []float32{2, 0, 0, 0}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	prov, err := NewProvider(config.EmbeddingConf{
		Provider:     ProviderOpenRouter,
		APIKey:       "sk-or-test",
		BaseURL:      srv.URL + "/api/v1",
		Dimensions:   2,
		BatchSize:    32,
		QueryTimeout: 2 * time.Second,
		IndexTimeout: 5 * time.Second,
		Referer:      "https://homebox.local",
		Title:        "Homebox Test",
	})
	require.NoError(t, err)
	assert.Equal(t, ProviderOpenRouter, prov.Name())
	assert.Equal(t, "qwen/qwen3-embedding-8b", prov.Model())
	assert.Equal(t, 2, prov.Dimensions())
	assert.True(t, prov.SupportsMRL())

	// Query gets Qwen3 instruction prefix and MRL truncation to 2 dims + re-normalization.
	qvec, err := prov.EmbedQuery(context.Background(), "cordless drill")
	require.NoError(t, err)
	require.NoError(t, decodeErr)
	assert.Equal(t, "Bearer sk-or-test", lastAuth)
	assert.Equal(t, "https://homebox.local", lastReferer)
	assert.Equal(t, "Homebox Test", lastTitle)
	assert.Equal(t, qwen3QueryInstruction+"cordless drill", lastReq.Input[0])
	assert.Equal(t, 2, lastReq.Dimensions)
	require.NotNil(t, lastReq.Provider)
	assert.Equal(t, "deny", lastReq.Provider.DataCollection)
	require.Len(t, qvec, 2)
	assert.InDelta(t, 0.6, qvec[0], 1e-5)
	assert.InDelta(t, 0.8, qvec[1], 1e-5)

	// Documents do NOT get the instruction prefix, and order matches input.
	dvecs, err := prov.EmbedDocuments(context.Background(), []string{"doc zero", "doc one"})
	require.NoError(t, err)
	assert.Equal(t, []string{"doc zero", "doc one"}, lastReq.Input)
	require.Len(t, dvecs, 2)
	assert.InDelta(t, 1.0, dvecs[0][0], 1e-5)
	assert.InDelta(t, 0.0, dvecs[0][1], 1e-5)
	assert.InDelta(t, 0.0, dvecs[1][0], 1e-5)
	assert.InDelta(t, 1.0, dvecs[1][1], 1e-5)
}

func TestCloudflareProvider_DefaultsAndBatchClamp(t *testing.T) {
	prov, err := NewProvider(config.EmbeddingConf{
		Provider:  ProviderCloudflare,
		AccountID: "acct-123",
		APIKey:    "cf-tok",
		BatchSize: 64, // higher than Cloudflare Qwen3's maxItems=32
	})
	require.NoError(t, err)
	assert.Equal(t, ProviderCloudflare, prov.Name())
	assert.Equal(t, "@cf/qwen/qwen3-embedding-0.6b", prov.Model())
	assert.Equal(t, 1024, prov.Dimensions())
	assert.Equal(t, 32, prov.MaxBatchSize())
	assert.False(t, prov.SupportsMRL())
}

func TestProvider_RejectsDimensionMismatchForNonMRL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{
				{testIndexKey: 0, testEmbeddingKey: []float32{1, 2, 3, 4}},
			},
		})
	}))
	t.Cleanup(srv.Close)

	prov, err := NewProvider(config.EmbeddingConf{
		Provider:   ProviderCloudflare,
		AccountID:  "acct-1",
		APIKey:     "cf-tok",
		BaseURL:    srv.URL + "/embeddings",
		Dimensions: 2,
	})
	require.NoError(t, err)

	_, err = prov.EmbedDocuments(context.Background(), []string{"hello"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "dimension mismatch")
}

func TestProvider_DisablesRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("redirect target must not be called")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(target.Close)

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(redirect.Close)

	prov, err := NewProvider(config.EmbeddingConf{
		Provider: ProviderOpenAI,
		BaseURL:  redirect.URL + "/v1",
		APIKey:   "sk-test",
	})
	require.NoError(t, err)

	_, err = prov.EmbedQuery(context.Background(), "drill")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "HTTP 307")
}

func TestProvider_RejectsPublicHTTP(t *testing.T) {
	prov, err := NewProvider(config.EmbeddingConf{
		Provider:     ProviderOpenAI,
		BaseURL:      "http://8.8.8.8:8080/v1",
		APIKey:       "sk-test",
		QueryTimeout: time.Second,
	})
	require.NoError(t, err)

	_, err = prov.EmbedQuery(context.Background(), "drill")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing insecure http connection")
}

func TestVectorCodecAndDot(t *testing.T) {
	in := []float32{0.5, -0.25, 1.0, float32(math.Sqrt2)}
	raw := EncodeVector(in)
	out, err := DecodeVector(raw)
	require.NoError(t, err)
	assert.Equal(t, in, out)

	_, err = DecodeVector([]byte{1, 2, 3})
	require.Error(t, err)

	norm := Normalize([]float32{3, 4})
	dot, err := Dot(norm, norm)
	require.NoError(t, err)
	assert.InDelta(t, 1.0, dot, 1e-6)

	_, err = Dot([]float32{1}, []float32{1, 2})
	require.Error(t, err)
}
