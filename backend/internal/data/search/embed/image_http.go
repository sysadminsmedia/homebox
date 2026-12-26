package embed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// HTTPImageProvider accepts a deliberately small explicit contract: an operator
// runs a compatible inference service wrapping CLIP/SigLIP or another image
// encoder, receives {model,imageBase64}, and returns {model,embedding}.
// The endpoint is static configuration, never supplied by search users.
var ErrImageProvider = errors.New("image embedding provider failed")

type HTTPImageProvider struct {
	endpoint, model, key string
	dimensions           int
	client               *http.Client
}

func NewHTTPImageProvider(cfg config.EmbeddingConf) *HTTPImageProvider {
	timeout := cfg.IndexTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	client := httputil.NewHardenedClient(cfg.ImageEndpoint, timeout, config.IsLocalNetworkIP)
	if !cfg.ImageAllowRemote {
		// Enforce local resolution for BOTH HTTP and HTTPS; no proxy can
		// forward private image content outside the configured local network.
		transport := client.Transport.(*http.Transport)
		dialer := &net.Dialer{Timeout: timeout, Control: httputil.RejectNonLocalNetwork(config.IsLocalNetworkIP)}
		transport.DialContext = dialer.DialContext
		transport.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	}
	return &HTTPImageProvider{endpoint: cfg.ImageEndpoint, model: cfg.ImageModel, key: cfg.ImageAPIKey, dimensions: cfg.ImageDimensions, client: client}
}

func (p *HTTPImageProvider) EmbedImage(ctx context.Context, data []byte) ([]float32, error) {
	// Also enforce byte and decoded pixel limits before transmitting.
	if _, err := (LocalImageProvider{}).EmbedImage(ctx, data); err != nil {
		return nil, err
	}
	return p.embed(ctx, map[string]string{requestModelKey: p.model, "imageBase64": base64.StdEncoding.EncodeToString(data)})
}

// EmbedText uses exactly the same configured model and projection dimensions.
func (p *HTTPImageProvider) EmbedText(ctx context.Context, text string) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid image text query length")
	}
	return p.embed(ctx, map[string]string{requestModelKey: p.model, "text": text})
}

func (p *HTTPImageProvider) EmbedJoint(ctx context.Context, text string, data []byte) ([]float32, error) {
	if len(text) == 0 || len(text) > 8192 {
		return nil, fmt.Errorf("invalid joint text length")
	}
	if _, err := (LocalImageProvider{}).EmbedImage(ctx, data); err != nil {
		return nil, err
	}
	return p.embed(ctx, map[string]string{requestModelKey: p.model, "text": text, "imageBase64": base64.StdEncoding.EncodeToString(data)})
}

func (p *HTTPImageProvider) embed(ctx context.Context, input map[string]string) ([]float32, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("%w: image provider request encoding failed", ErrImageProvider)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: image provider request configuration invalid", ErrImageProvider)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.key != "" {
		req.Header.Set("Authorization", "Bearer "+p.key)
	}
	return runInference(ctx, p.endpoint, p.key, p.model, ErrImageProvider, func() ([]float32, error) {
		return p.send(copyInferenceRequest(req))
	})
}

func (p *HTTPImageProvider) send(req *http.Request) ([]float32, error) {
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, inferenceTransportError(fmt.Errorf("%w: image provider request failed", ErrImageProvider), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, inferenceHTTPError(resp, fmt.Errorf("%w: HTTP %d", ErrImageProvider, resp.StatusCode), false, false)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, inferenceTransportError(fmt.Errorf("%w: image provider response failed", ErrImageProvider), err)
	}
	var result struct {
		Model     string    `json:"model"`
		Embedding []float32 `json:"embedding"`
	}
	if err = json.Unmarshal(raw, &result); err != nil || result.Model != p.model || len(result.Embedding) != p.dimensions {
		return nil, fmt.Errorf("%w: image provider response has invalid model or dimensions", ErrImageProvider)
	}
	var norm float64
	for _, v := range result.Embedding {
		x := float64(v)
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("%w: image provider returned non-finite vector", ErrImageProvider)
		}
		norm += x * x
	}
	if norm == 0 {
		return nil, fmt.Errorf("%w: image provider returned zero vector", ErrImageProvider)
	}
	return Normalize(result.Embedding), nil
}
