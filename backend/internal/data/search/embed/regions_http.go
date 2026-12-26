package embed

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type HTTPRegionProvider struct{ transport *HTTPImageProvider }

// The detector is independently configured but uses the exact same static
// endpoint/local-network/redirect rules as learned image inference.
func NewHTTPRegionProvider(cfg config.EmbeddingConf) *HTTPRegionProvider {
	cfg.ImageEndpoint = cfg.ImageRegionEndpoint
	cfg.ImageModel = cfg.ImageRegionModel
	cfg.ImageAPIKey = cfg.ImageRegionAPIKey
	return &HTTPRegionProvider{NewHTTPImageProvider(cfg)}
}
func (p *HTTPRegionProvider) Regions(ctx context.Context, data []byte) ([]Region, error) {
	return p.regions(ctx, data, "")
}
func (p *HTTPRegionProvider) RegionsForIdentity(ctx context.Context, data []byte, identity string) ([]Region, error) {
	if len(identity) > 512 {
		return nil, fmt.Errorf("invalid grounding identity length")
	}
	return p.regions(ctx, data, identity)
}
func (p *HTTPRegionProvider) regions(ctx context.Context, data []byte, identity string) ([]Region, error) {
	if _, err := decodeBoundedImage(data); err != nil {
		return nil, err
	}
	t := p.transport
	input := map[string]string{requestModelKey: t.model, "imageBase64": base64.StdEncoding.EncodeToString(data)}
	if identity != "" {
		input["text"] = identity
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid region provider")
	}
	req.Header.Set("Content-Type", "application/json")
	if t.key != "" {
		req.Header.Set("Authorization", "Bearer "+t.key)
	}
	return runInference(ctx, t.endpoint, t.key, t.model, fmt.Errorf("region provider cooling down"), func() ([]Region, error) {
		return p.send(copyInferenceRequest(req))
	})
}

func (p *HTTPRegionProvider) send(req *http.Request) ([]Region, error) {
	t := p.transport
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, inferenceTransportError(fmt.Errorf("region provider unavailable"), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, inferenceHTTPError(resp, fmt.Errorf("region provider HTTP %d", resp.StatusCode), false, false)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil {
		return nil, err
	}
	var result struct {
		Model string   `json:"model"`
		Boxes []Region `json:"boxes"`
	}
	if err := json.Unmarshal(b, &result); err != nil || result.Model != t.model || len(result.Boxes) > 128 {
		return nil, fmt.Errorf("invalid region provider output")
	}
	valid := []Region{}
	for _, r := range result.Boxes {
		if r.Valid() {
			r.Score = 1 + max(0, min(1, r.Score))
			valid = append(valid, r)
		}
	}
	return valid, nil
}
