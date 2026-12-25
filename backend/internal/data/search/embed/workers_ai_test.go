package embed

import (
	"context"
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const workersTestAccount = "0123456789abcdef0123456789abcdef"
const workersTestToken = "worker-only-token"

func workersFixtureConfig() config.EmbeddingConf {
	return config.EmbeddingConf{Provider: ProviderOpenRouter, APIKey: "never-send-openrouter-key", Experimental: true,
		ImageSearch: true, ImageRegions: true, ImageAllowRemote: true, ImageProvider: config.WorkersAIProvider,
		ImageRegionProvider: config.WorkersAIProvider, ImageDimensions: 128, WorkersAIAccountID: workersTestAccount,
		WorkersAIAPIKey: workersTestToken}
}

func TestWorkersAIGroundingRequest(t *testing.T) {
	cfg := workersFixtureConfig()
	p := NewWorkersAIRegionProvider(cfg)
	require.NotNil(t, p)
	calls := 0
	p.inference.client.Transport = geminiRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://api.cloudflare.com/client/v4/accounts/"+workersTestAccount+"/ai/run/"+config.WorkersAIGroundingModel, req.URL.String())
		require.Equal(t, "Bearer "+workersTestToken, req.Header.Get("Authorization"))
		var input map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&input))
		require.Equal(t, "detect", input["task"])
		require.Equal(t, "blue mug", input["target"])
		require.InDelta(t, 16, input["max_objects"], 1e-8)
		require.True(t, strings.HasPrefix(input["image"].(string), "data:image/jpeg;base64,"))
		rec := httptest.NewRecorder()
		body := `{"success":true,"errors":[],"messages":[],"result":{"result":{"answer":null,"caption":null,"finish_reason":"stop","metrics":{"input_tokens":737,"output_tokens":4},"objects":[{"x_min":0.1,"y_min":0.2,"x_max":0.7,"y_max":0.8},{"x_min":0.2,"y_min":0.1,"x_max":2,"y_max":0.9},{"y_min":0.1,"x_max":0.9,"y_max":0.9}],"points":null,"reasoning":null},"usage":{"prompt_tokens":737,"completion_tokens":4,"total_tokens":741,"neurons":20.46}}}`
		if calls == 2 {
			body = `{"success":true,"result":{"objects":[{"x_min":0.1,"y_min":0.2,"x_max":0.11,"y_max":0.8}]}}`
		}
		_, _ = rec.WriteString(body)
		return rec.Result(), nil
	})
	data := fixtureImage(t, color.RGBA{B: 255, A: 255})
	_, err := p.Regions(context.Background(), data)
	require.NoError(t, err)
	require.Zero(t, calls, "queries without identity must stay local")
	regions, err := p.RegionsForIdentity(context.Background(), data, "blue mug")
	require.NoError(t, err)
	require.Len(t, regions, 1)
	require.InDelta(t, .6, regions[0].Width, 1e-8)
	require.InDelta(t, .6, regions[0].Height, 1e-8)
	require.Equal(t, 1, calls)
	_, err = p.RegionsForIdentity(context.Background(), []byte("invalid image"), "blue mug")
	require.Error(t, err)
	require.Equal(t, 1, calls)
	regions, err = p.RegionsForIdentity(context.Background(), data, "blue mug")
	require.NoError(t, err, "valid tiny detection permits geometry fallback instead of retrying forever")
	require.Empty(t, regions)
	require.Equal(t, 2, calls)
	cfg.ImageAllowRemote = false
	require.Nil(t, NewWorkersAIRegionProvider(cfg))
	require.Nil(t, NewWorkersAIImageProvider(cfg))
}

func TestWorkersAIEmbeddingModalities(t *testing.T) {
	p := NewWorkersAIImageProvider(workersFixtureConfig())
	require.NotNil(t, p)
	calls := 0
	p.inference.client.Transport = geminiRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "https://api.cloudflare.com/client/v4/accounts/"+workersTestAccount+"/ai/run/"+config.WorkersAIImageModel, req.URL.String())
		require.Equal(t, "Bearer "+workersTestToken, req.Header.Get("Authorization"))
		var input map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&input))
		require.InDelta(t, 128, input["dimensions"], 1e-8)
		if calls == 1 {
			require.Equal(t, []any{"blue mug"}, input["input"])
		} else {
			parts := input["messages"].([]any)[0].([]any)[0].(map[string]any)["content"].([]any)
			require.Len(t, parts, calls-1)
			if calls == 3 {
				require.Equal(t, "blue mug", parts[0].(map[string]any)["text"])
			}
			img := parts[len(parts)-1].(map[string]any)["image_url"].(map[string]any)["url"]
			require.True(t, strings.HasPrefix(img.(string), "data:image/jpeg;base64,"))
		}
		vec := make([]float32, 128)
		vec[0] = 2
		rec := httptest.NewRecorder()
		require.NoError(t, json.NewEncoder(rec).Encode(map[string]any{"success": true, "result": map[string]any{"model": config.WorkersAIImageModel, "data": []any{map[string]any{testIndexKey: 0, "embedding": vec}}}}))
		return rec.Result(), nil
	})
	ctx := context.Background()
	data := fixtureImage(t, color.White)
	v, err := p.EmbedText(ctx, "blue mug")
	require.NoError(t, err)
	require.Len(t, v, 128)
	require.InDelta(t, 1, v[0], 1e-8)
	_, err = p.EmbedImage(ctx, data)
	require.NoError(t, err)
	_, err = p.EmbedJoint(ctx, "blue mug", data)
	require.NoError(t, err)
	require.Equal(t, 3, calls)
}

func TestWorkersAIQuotaPreservesPendingGrounding(t *testing.T) {
	p := NewWorkersAIRegionProvider(workersFixtureConfig())
	require.NotNil(t, p)
	calls := 0
	p.inference.client.Transport = geminiRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusTooManyRequests)
		_, _ = rec.WriteString(`{"success":false,"errors":[{"code":3036}]}`)
		return rec.Result(), nil
	})
	detector := WithIdentityRegions(p, "mug")
	data := fixtureImage(t, color.White)
	_, err := PersistentRegionImages(context.Background(), data, 3, detector)
	require.ErrorIs(t, err, errWorkersAICooldown)
	require.True(t, p.inference.blockedUntil.Equal(time.Now().UTC().Truncate(24*time.Hour).Add(24*time.Hour)))
	_, err = PersistentRegionImages(context.Background(), data, 3, detector)
	require.ErrorIs(t, err, errWorkersAICooldown)
	require.Equal(t, 1, calls, "avoid retrying the exhausted free quota")
}

func TestWorkersAIGroundingResponseShapes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		result    string
		wantError bool
		wantCount int
	}{
		{"direct", `{"objects":[{"x_min":0.15,"y_min":0.21,"x_max":0.83,"y_max":0.81}]}`, false, 1},
		{"live wrapped", `{"result":{"objects":[{"x_min":0.15,"y_min":0.21,"x_max":0.83,"y_max":0.81}]},"usage":{"neurons":20.46}}`, false, 1},
		{"wrapped empty", `{"result":{"objects":[]},"usage":{"neurons":20.46}}`, false, 0},
		{"wrapped missing", `{"result":{"answer":"unexpected"}}`, true, 0},
		{"wrapped null", `{"result":{"objects":null}}`, true, 0},
		{"wrapped malformed coordinates", `{"result":{"objects":[{"x_min":0.2,"y_min":0.1,"x_max":2,"y_max":0.9}]}}`, true, 0},
		{"ambiguous", `{"objects":[],"result":{"objects":[]}}`, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := NewWorkersAIRegionProvider(workersFixtureConfig())
			p.inference.client.Transport = geminiRoundTrip(func(_ *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				_, _ = rec.WriteString(`{"success":true,"result":` + tc.result + `}`)
				return rec.Result(), nil
			})
			regions, err := p.RegionsForIdentity(context.Background(), fixtureImage(t, color.White), "red rectangle")
			if tc.wantError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Len(t, regions, tc.wantCount)
			}
		})
	}
}

func TestWorkersAIRerankerDefaultsToReachableModel(t *testing.T) {
	cfg := workersFixtureConfig()
	require.Equal(t, "@cf/baai/bge-reranker-base", cfg.WorkersAIRerankerModel())
	_, _, err := cfg.WorkersAIEndpoint(cfg.WorkersAIRerankerModel())
	require.NoError(t, err)
	cfg.RobustRerankModel = "@cf/baai/bge-reranker-base-v2"
	_, _, err = cfg.WorkersAIEndpoint(cfg.WorkersAIRerankerModel())
	require.NoError(t, err, "explicit v2 remains supported where available")
}
