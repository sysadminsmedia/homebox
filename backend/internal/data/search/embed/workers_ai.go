package embed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// WorkersAIClient uses a fixed account/model endpoint and Cloudflare's
// result envelope. No raw error text, photo or query is logged.
type WorkersAIClient struct {
	endpoint, key, model string
	client               *http.Client
	mu                   sync.Mutex
	blockedUntil         time.Time
}

var errWorkersAICooldown = errors.New("workers AI quota/capacity cooldown")

func NewWorkersAIClient(cfg config.EmbeddingConf, model string, timeout time.Duration) (*WorkersAIClient, error) {
	endpoint, key, err := cfg.WorkersAIEndpoint(model)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return &WorkersAIClient{endpoint: endpoint, key: key, model: model, client: httputil.NewHardenedClient(endpoint, timeout, config.IsLocalNetworkIP)}, nil
}

func (c *WorkersAIClient) Call(ctx context.Context, input, output any) error {
	c.mu.Lock()
	blocked := time.Now().Before(c.blockedUntil)
	c.mu.Unlock()
	if blocked && !BackgroundInference(ctx) {
		return errWorkersAICooldown
	}
	body, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("workers AI request encoding failed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("workers AI request construction failed")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.key)
	_, err = runInference(ctx, c.endpoint, c.key, c.model, errWorkersAICooldown, func() (struct{}, error) {
		return struct{}{}, c.send(copyInferenceRequest(req), output)
	})
	return err
}

func (c *WorkersAIClient) send(req *http.Request, output any) error {
	resp, err := c.client.Do(req)
	if err != nil {
		return inferenceTransportError(fmt.Errorf("workers AI request failed"), err)
	}
	defer func() { _ = resp.Body.Close() }()
	const maxReply = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if resp.StatusCode == http.StatusTooManyRequests {
		daily := dailyQuotaReached(data)
		limitErr := inferenceHTTPError(resp, errWorkersAICooldown, daily, false)
		until := time.Now().Add(time.Minute)
		if daily {
			until = RetryAt(limitErr)
		}
		c.mu.Lock()
		if until.After(c.blockedUntil) {
			c.blockedUntil = until
		}
		c.mu.Unlock()
		return limitErr
	}
	if err != nil || len(data) > maxReply {
		return inferenceHTTPError(resp, inferenceTransportError(fmt.Errorf("workers AI invalid response size"), err), false, false)
	}
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	err = json.Unmarshal(data, &envelope)
	if resp.StatusCode != http.StatusOK || err != nil || !envelope.Success || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return inferenceHTTPError(resp, fmt.Errorf("workers AI inference failed (HTTP %d)", resp.StatusCode), false, false)
	}
	if err = json.Unmarshal(envelope.Result, output); err != nil {
		return fmt.Errorf("workers AI invalid result")
	}
	return nil
}

func workersAIImageURI(data []byte) (string, error) {
	im, err := decodeBoundedImage(data)
	if err != nil {
		return "", err
	}
	var jpegData bytes.Buffer
	if err = jpeg.Encode(&jpegData, im, &jpeg.Options{Quality: 85}); err != nil || jpegData.Len() > MaxImageBytes {
		return "", fmt.Errorf("workers AI image encoding failed")
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegData.Bytes()), nil
}

// WorkersAIRegionProvider uses Moondream's native open-vocabulary detect skill.
type WorkersAIRegionProvider struct{ inference *WorkersAIClient }

func NewWorkersAIRegionProvider(cfg config.EmbeddingConf) *WorkersAIRegionProvider {
	if !cfg.RobustSearch() || !cfg.ImageSearch || !cfg.ImageRegions || !cfg.ImageAllowRemote || cfg.ImageRegionProvider != config.WorkersAIProvider {
		return nil
	}
	p, err := NewWorkersAIClient(cfg, config.WorkersAIGroundingModel, cfg.IndexTimeout)
	if err != nil {
		return nil
	}
	return &WorkersAIRegionProvider{inference: p}
}

// Moondream cannot perform identity-independent detection. Do not submit
// uploaded query photos to this provider without an item identity.
func (p *WorkersAIRegionProvider) Regions(context.Context, []byte) ([]Region, error) {
	return nil, nil
}

func (p *WorkersAIRegionProvider) RegionsForIdentity(ctx context.Context, data []byte, identity string) ([]Region, error) {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return nil, nil
	}
	if len(identity) > 512 {
		return nil, fmt.Errorf("invalid grounding identity length")
	}
	uri, err := workersAIImageURI(data)
	if err != nil {
		return nil, err
	}
	const maxObjects = 16
	type detection struct {
		Objects *[]struct {
			XMin *float64 `json:"x_min"`
			YMin *float64 `json:"y_min"`
			XMax *float64 `json:"x_max"`
			YMax *float64 `json:"y_max"`
		} `json:"objects"`
	}
	var response struct {
		detection
		// The REST endpoint actually returns {result:{result:{objects:...},usage:...}}.
		// Also accept the documented direct result form.
		Result *detection `json:"result"`
	}
	if err = p.inference.Call(ctx, map[string]any{"task": "detect", "image": uri, "target": identity, "max_objects": maxObjects, "stream": false}, &response); err != nil {
		return nil, err
	}
	if response.Result != nil {
		if response.Objects != nil {
			return nil, fmt.Errorf("ambiguous Workers AI detection response")
		}
		response.detection = *response.Result
	}
	if response.Objects == nil || len(*response.Objects) > maxObjects {
		return nil, fmt.Errorf("invalid Workers AI detection response")
	}
	regions := []Region{}
	validCoordinates := 0
	for _, b := range *response.Objects {
		if b.XMin == nil || b.YMin == nil || b.XMax == nil || b.YMax == nil || *b.XMax > 1 || *b.YMax > 1 {
			continue
		}
		// Moondream supplies no confidence. Give detected boxes the same
		// prior, ahead of geometry; learned identity similarity selects crops.
		r := Region{X: *b.XMin, Y: *b.YMin, Width: *b.XMax - *b.XMin, Height: *b.YMax - *b.YMin, Score: 2}
		if !validMoondreamCoordinates(r) {
			continue
		}
		validCoordinates++
		if r.Valid() {
			regions = append(regions, r)
		}
	}
	// A successful detection smaller than the minimum crop size isn't a
	// provider error. Allow geometry/whole-photo fallback and cache completion.
	if len(*response.Objects) > 0 && validCoordinates == 0 {
		return nil, fmt.Errorf("invalid workers AI boxes")
	}
	return regions, nil
}

func validMoondreamCoordinates(r Region) bool {
	for _, v := range []float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return r.X >= 0 && r.Y >= 0 && r.Width > 0 && r.Height > 0 && r.X+r.Width <= 1.000001 && r.Y+r.Height <= 1.000001
}

// WorkersAIImageProvider uses one EmbeddingGemma 2 space for identity text,
// images and joint text/image documents.
type WorkersAIImageProvider struct {
	inference  *WorkersAIClient
	dimensions int
}

func NewWorkersAIImageProvider(cfg config.EmbeddingConf) *WorkersAIImageProvider {
	if !cfg.RobustSearch() || !cfg.ImageSearch || !cfg.ImageAllowRemote || cfg.ImageProvider != config.WorkersAIProvider {
		return nil
	}
	p, err := NewWorkersAIClient(cfg, config.WorkersAIImageModel, cfg.IndexTimeout)
	if err != nil {
		return nil
	}
	return &WorkersAIImageProvider{inference: p, dimensions: cfg.ImageDimensions}
}

func (p *WorkersAIImageProvider) EmbedText(ctx context.Context, text string) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid Workers AI embedding text")
	}
	return p.embed(ctx, map[string]any{"input": []string{text}})
}

func (p *WorkersAIImageProvider) EmbedImage(ctx context.Context, data []byte) ([]float32, error) {
	return p.embedImage(ctx, "", data)
}

func (p *WorkersAIImageProvider) EmbedJoint(ctx context.Context, text string, data []byte) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid Workers AI joint text")
	}
	return p.embedImage(ctx, text, data)
}

func (p *WorkersAIImageProvider) embedImage(ctx context.Context, text string, data []byte) ([]float32, error) {
	uri, err := workersAIImageURI(data)
	if err != nil {
		return nil, err
	}
	parts := []map[string]any{}
	if text != "" {
		parts = append(parts, map[string]any{"type": "text", "text": text})
	}
	parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": uri}})
	return p.embed(ctx, map[string]any{"messages": [][]map[string]any{{{"role": "user", "content": parts}}}})
}

func (p *WorkersAIImageProvider) embed(ctx context.Context, input map[string]any) ([]float32, error) {
	input["dimensions"] = p.dimensions
	input["encoding_format"] = "float"
	var result struct {
		Model string `json:"model"`
		Data  []struct {
			Index     *int      `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := p.inference.Call(ctx, input, &result); err != nil {
		return nil, err
	}
	if len(result.Data) != 1 || result.Data[0].Index == nil || *result.Data[0].Index != 0 || len(result.Data[0].Embedding) != p.dimensions || (result.Model != "" && result.Model != config.WorkersAIImageModel) {
		return nil, fmt.Errorf("invalid Workers AI embedding shape")
	}
	vec := result.Data[0].Embedding
	var norm float64
	for _, v := range vec {
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("invalid Workers AI vector")
		}
		norm += f * f
	}
	if norm == 0 {
		return nil, fmt.Errorf("zero Workers AI vector")
	}
	return Normalize(vec), nil
}
