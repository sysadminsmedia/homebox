package embed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

const requestModelKey = "model"
const geminiModel = "google/gemini-embedding-2"
const geminiEndpoint = "https://openrouter.ai/api/v1/embeddings"

// GeminiImageProvider uses the same zero-retention OpenRouter route and model
// as the evaluated strategy. The destination is fixed, never user-controlled.
type GeminiImageProvider struct {
	key        string
	dimensions int
	client     *http.Client
}

func NewGeminiImageProvider(cfg config.EmbeddingConf) *GeminiImageProvider {
	dims := cfg.GeminiDimensions
	if dims <= 0 {
		dims = 3072
	}
	timeout := cfg.IndexTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &GeminiImageProvider{key: cfg.GeminiKey(), dimensions: dims, client: httputil.NewHardenedClient(geminiEndpoint, timeout, config.IsLocalNetworkIP)}
}

func (p *GeminiImageProvider) EmbedText(ctx context.Context, text string) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid Gemini text length")
	}
	return p.embed(ctx, text)
}
func (p *GeminiImageProvider) EmbedImage(ctx context.Context, data []byte) ([]float32, error) {
	return p.embedImage(ctx, "", data)
}
func (p *GeminiImageProvider) EmbedJoint(ctx context.Context, text string, data []byte) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid Gemini joint text length")
	}
	return p.embedImage(ctx, text, data)
}
func (p *GeminiImageProvider) embedImage(ctx context.Context, text string, data []byte) ([]float32, error) {
	if _, err := (LocalImageProvider{}).EmbedImage(ctx, data); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid image")
	}
	var jpegData bytes.Buffer
	if err = jpeg.Encode(&jpegData, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, err
	}
	if jpegData.Len() > MaxImageBytes {
		return nil, fmt.Errorf("encoded image exceeds limit")
	}
	parts := []map[string]any{}
	if text != "" {
		parts = append(parts, map[string]any{"type": "text", "text": text})
	}
	parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegData.Bytes())}})
	return p.embed(ctx, []map[string]any{{"content": parts}})
}
func (p *GeminiImageProvider) embed(ctx context.Context, input any) ([]float32, error) {
	if p.key == "" {
		return nil, fmt.Errorf("%w: Gemini credentials unavailable", ErrImageProvider)
	}
	payload, err := json.Marshal(map[string]any{requestModelKey: geminiModel, "input": input, "encoding_format": "float", "dimensions": p.dimensions, "provider": openRouterProviderConfig{DataCollection: "deny", ZDR: true}})
	if err != nil {
		return nil, fmt.Errorf("%w: encode Gemini request", ErrImageProvider)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, geminiEndpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("%w: build Gemini request", ErrImageProvider)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.key)
	return runInference(ctx, geminiEndpoint, p.key, geminiModel, ErrImageProvider, func() ([]float32, error) {
		return p.send(copyInferenceRequest(req))
	})
}

func (p *GeminiImageProvider) send(req *http.Request) ([]float32, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, inferenceTransportError(fmt.Errorf("%w: Gemini request failed", ErrImageProvider), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, inferenceHTTPError(resp, fmt.Errorf("%w: Gemini HTTP %d", ErrImageProvider, resp.StatusCode), false, false)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, inferenceTransportError(fmt.Errorf("%w: Gemini response read failed", ErrImageProvider), err)
	}
	var result openAIEmbedResponse
	if err = json.Unmarshal(raw, &result); err != nil || len(result.Data) != 1 || result.Data[0].Index != 0 || len(result.Data[0].Embedding) != p.dimensions {
		return nil, fmt.Errorf("%w: invalid Gemini response shape", ErrImageProvider)
	}
	vec := result.Data[0].Embedding
	var norm float64
	for _, v := range vec {
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("%w: invalid Gemini vector", ErrImageProvider)
		}
		norm += f * f
	}
	if norm == 0 {
		return nil, fmt.Errorf("%w: zero Gemini vector", ErrImageProvider)
	}
	return Normalize(vec), nil
}
