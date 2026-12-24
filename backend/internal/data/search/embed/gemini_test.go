package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type geminiRoundTrip func(*http.Request) (*http.Response, error)

func (f geminiRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGeminiJointRequest(t *testing.T) {
	cfg := config.EmbeddingConf{Experimental: true, ExperimentalStrategy: "recommended", Provider: "openrouter", APIKey: "test-only", ImageSearch: true, ImageAllowRemote: true, GeminiDimensions: 2}
	require.True(t, cfg.GeminiEnabled())
	p := NewGeminiImageProvider(cfg)
	calls := 0
	p.client.Transport = geminiRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, geminiEndpoint, req.URL.String())
		require.Equal(t, "Bearer test-only", req.Header.Get("Authorization"))
		var request map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
		require.Equal(t, geminiModel, request["model"])
		require.Equal(t, map[string]any{"data_collection": "deny", "zdr": true}, request["provider"])
		if calls == 1 {
			inputs, ok := request["input"].([]any)
			require.True(t, ok)
			require.Len(t, inputs, 1)
			parts := inputs[0].(map[string]any)["content"].([]any)
			require.Len(t, parts, 2)
			require.Equal(t, "camera name", parts[0].(map[string]any)["text"])
			require.True(t, strings.HasPrefix(parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string), "data:image/jpeg;base64,"))
		} else {
			require.Equal(t, "object query", request["input"])
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":[{"index":0,"embedding":[3,4]}]}`))}, nil
	})
	var imageBytes bytes.Buffer
	require.NoError(t, png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	vec, err := p.EmbedJoint(context.Background(), "camera name", imageBytes.Bytes())
	require.NoError(t, err)
	require.InDelta(t, .6, vec[0], .001)
	_, err = p.EmbedText(context.Background(), "object query")
	require.NoError(t, err)
	cfg.ImageAllowRemote = false
	require.False(t, cfg.GeminiEnabled())
	cfg.ImageAllowRemote = true
	cfg.Provider = "openai"
	require.False(t, cfg.GeminiEnabled())
	cfg.Provider = "openrouter"
	cfg.BaseURL = "https://custom.example"
	require.False(t, cfg.GeminiEnabled())
}
func TestRecommendedTextProvider(t *testing.T) {
	cfg := config.EmbeddingConf{Experimental: true, ExperimentalStrategy: "recommended", Provider: "openrouter"}
	p, err := NewProvider(cfg)
	require.NoError(t, err)
	require.Equal(t, "openai/text-embedding-3-large", p.Model())
	require.Equal(t, 3072, p.Dimensions())
	_, err = p.EmbedQuery(context.Background(), "no key")
	require.Error(t, err)
	cfg.Model = "text-embedding-3-small"
	p, err = NewProvider(cfg)
	require.NoError(t, err)
	require.Equal(t, cfg.Model, p.Model())
}
