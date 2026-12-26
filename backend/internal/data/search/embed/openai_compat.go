package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

const (
	// maxResponseBytes caps HTTP response reads from embedding endpoints.
	maxResponseBytes = 16 << 20 // 16 MiB
)

type openAICompatOptions struct {
	name             string
	endpoint         string
	apiKey           string
	model            string
	dimensions       int
	requestDims      bool
	maxBatchSize     int
	defaultMinScore  float64
	supportsMRL      bool
	queryInstruction string
	referer          string
	title            string
	timeout          time.Duration
	queryTimeout     time.Duration
	sendDataDeny     bool
	zdr              bool
}

type openAICompatProvider struct {
	opts        openAICompatOptions
	indexClient *http.Client
	queryClient *http.Client
}

func newOpenAICompatProvider(opts openAICompatOptions) *openAICompatProvider {
	indexTimeout := opts.timeout
	if indexTimeout <= 0 {
		indexTimeout = 30 * time.Second
	}
	queryTimeout := opts.queryTimeout
	if queryTimeout <= 0 {
		queryTimeout = 2 * time.Second
	}
	return &openAICompatProvider{
		opts:        opts,
		indexClient: httputil.NewHardenedClient(opts.endpoint, indexTimeout, config.IsLocalNetworkIP),
		queryClient: httputil.NewHardenedClient(opts.endpoint, queryTimeout, config.IsLocalNetworkIP),
	}
}

func (p *openAICompatProvider) Name() string             { return p.opts.name }
func (p *openAICompatProvider) Model() string            { return p.opts.model }
func (p *openAICompatProvider) Dimensions() int          { return p.opts.dimensions }
func (p *openAICompatProvider) MaxBatchSize() int        { return p.opts.maxBatchSize }
func (p *openAICompatProvider) DefaultMinScore() float64 { return p.opts.defaultMinScore }
func (p *openAICompatProvider) SupportsMRL() bool        { return p.opts.supportsMRL }

func (p *openAICompatProvider) EmbedQuery(ctx context.Context, query string) ([]float32, error) {
	input := query
	if p.opts.queryInstruction != "" {
		input = p.opts.queryInstruction + query
	}
	vecs, err := p.embed(ctx, p.queryClient, []string{input})
	if err != nil {
		return nil, err
	}
	return vecs[0], nil
}

func (p *openAICompatProvider) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	return p.embed(ctx, p.indexClient, texts)
}

type openAIEmbedRequest struct {
	Model      string                    `json:"model"`
	Input      []string                  `json:"input"`
	Dimensions int                       `json:"dimensions,omitempty"`
	Provider   *openRouterProviderConfig `json:"provider,omitempty"`
}

type openRouterProviderConfig struct {
	DataCollection string `json:"data_collection,omitempty"`
	ZDR            bool   `json:"zdr,omitempty"`
}

type openAIEmbedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
}

func (p *openAICompatProvider) embed(ctx context.Context, client *http.Client, texts []string) ([][]float32, error) {
	reqBody := openAIEmbedRequest{
		Model: p.opts.model,
		Input: texts,
	}
	if p.opts.requestDims && p.opts.dimensions > 0 {
		reqBody.Dimensions = p.opts.dimensions
	}
	if p.opts.sendDataDeny {
		reqBody.Provider = &openRouterProviderConfig{DataCollection: "deny", ZDR: p.opts.zdr}
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("embed(%s): marshal request: %w", p.opts.name, err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.opts.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("embed(%s): build request: %w", p.opts.name, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if p.opts.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.opts.apiKey)
	}
	if p.opts.name == ProviderOpenRouter {
		if p.opts.referer != "" {
			req.Header.Set("HTTP-Referer", p.opts.referer)
		}
		if p.opts.title != "" {
			req.Header.Set("X-Title", p.opts.title)
		}
	}

	return runInference(ctx, p.opts.endpoint, p.opts.apiKey, p.opts.model, fmt.Errorf("embed(%s): provider cooling down", p.opts.name), func() ([][]float32, error) {
		return p.send(client, copyInferenceRequest(req), len(texts))
	})
}

func (p *openAICompatProvider) send(client *http.Client, req *http.Request, count int) ([][]float32, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("embed(%s): request failed: %w", p.opts.name, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, inferenceHTTPError(resp, inferenceTransportError(fmt.Errorf("embed(%s): read response failed", p.opts.name), err), false, false)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Never log arbitrary response bodies: providers may echo submitted
		// inventory text, queries, or credentials. Extract only structured type/code.
		code := sanitizedErrorCode(body)
		cause := fmt.Errorf("embed(%s): HTTP %d", p.opts.name, resp.StatusCode)
		if code != "" {
			cause = fmt.Errorf("%w (%s)", cause, code)
		}
		daily := inferenceKey(p.opts.endpoint, "", p.opts.model).account != "" && dailyQuotaReached(body)
		return nil, inferenceHTTPError(resp, cause, daily, strings.Contains(code, "insufficient_quota"))
	}

	var parsed openAIEmbedResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("embed(%s): decode response: %w", p.opts.name, err)
	}
	if len(parsed.Data) != count {
		return nil, fmt.Errorf("embed(%s): expected %d vectors, got %d", p.opts.name, count, len(parsed.Data))
	}

	out := make([][]float32, count)
	seen := make([]bool, count)
	targetDims := p.opts.dimensions
	for _, item := range parsed.Data {
		if item.Index < 0 || item.Index >= count {
			return nil, fmt.Errorf("embed(%s): invalid vector index %d", p.opts.name, item.Index)
		}
		if seen[item.Index] {
			return nil, fmt.Errorf("embed(%s): duplicate vector index %d", p.opts.name, item.Index)
		}
		seen[item.Index] = true

		vec := item.Embedding
		if targetDims > 0 && len(vec) != targetDims {
			if len(vec) > targetDims && p.opts.supportsMRL {
				vec = TruncateAndNormalize(vec, targetDims)
			} else {
				return nil, fmt.Errorf("embed(%s): vector dimension mismatch: got %d, want %d", p.opts.name, len(vec), targetDims)
			}
		} else {
			vec = Normalize(vec)
		}
		out[item.Index] = vec
	}
	return out, nil
}

// sanitizedErrorCode extracts an optional short error type/code from a JSON
// error envelope without exposing arbitrary response body content.
func sanitizedErrorCode(body []byte) string {
	var env struct {
		Error struct {
			Type string `json:"type"`
			Code any    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return ""
	}
	parts := make([]string, 0, 2)
	if t := sanitizeToken(env.Error.Type); t != "" {
		parts = append(parts, t)
	}
	if env.Error.Code != nil {
		if c := sanitizeToken(fmt.Sprint(env.Error.Code)); c != "" {
			parts = append(parts, c)
		}
	}
	return strings.Join(parts, ":")
}

func sanitizeToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 48 {
		return ""
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.'
		if !ok {
			return ""
		}
	}
	return s
}
