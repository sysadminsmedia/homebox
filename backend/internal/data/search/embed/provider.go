// Package embed provides pluggable text embedding providers backed by a
// shared OpenAI-compatible HTTP client (OpenRouter, Cloudflare Workers AI, and
// OpenAI / self-hosted servers).
package embed

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	// ProviderOpenRouter routes embeddings through OpenRouter's /api/v1/embeddings.
	ProviderOpenRouter = "openrouter"
	// ProviderCloudflare routes embeddings through Cloudflare Workers AI's
	// OpenAI-compatible /accounts/{account_id}/ai/v1/embeddings endpoint.
	ProviderCloudflare = "cloudflare"
	// ProviderOpenAI routes embeddings through OpenAI or any OpenAI-compatible
	// endpoint (Ollama, vLLM, LM Studio, etc.) via BaseURL.
	ProviderOpenAI = "openai"

	qwen3QueryInstruction = "Instruct: Given an inventory search query, retrieve matching household items\nQuery:"
)

// Provider generates dense vector embeddings for search queries and entity
// documents. Query and document methods are separate so instruction-aware
// models (such as Qwen3 Embedding) can apply query-only prefixes.
type Provider interface {
	Name() string
	Model() string
	Dimensions() int
	MaxBatchSize() int
	DefaultMinScore() float64
	SupportsMRL() bool
	EmbedQuery(ctx context.Context, query string) ([]float32, error)
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
}

// IndexDocuments keeps an attempt bound for non-HTTP providers. HTTP clients
// start their own timeout after admission so backoff does not spend it.
func IndexDocuments(ctx context.Context, provider Provider, timeout time.Duration, texts []string) ([][]float32, error) {
	if _, managed := provider.(*openAICompatProvider); !managed {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return provider.EmbedDocuments(ctx, texts)
}

type providerDefaults struct {
	endpoint         string
	model            string
	dimensions       int
	maxBatchSize     int
	minScore         float64
	supportsMRL      bool
	queryInstruction string
}

func defaultsFor(provider, accountID string) (providerDefaults, error) {
	switch provider {
	case ProviderOpenRouter:
		return providerDefaults{
			endpoint:         "https://openrouter.ai/api/v1/embeddings",
			model:            "qwen/qwen3-embedding-8b",
			dimensions:       1024,
			maxBatchSize:     64,
			minScore:         0.40,
			supportsMRL:      true,
			queryInstruction: qwen3QueryInstruction,
		}, nil
	case ProviderCloudflare:
		return providerDefaults{
			endpoint:         fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/ai/v1/embeddings", accountID),
			model:            "@cf/qwen/qwen3-embedding-0.6b",
			dimensions:       1024,
			maxBatchSize:     32,
			minScore:         0.40,
			supportsMRL:      false,
			queryInstruction: qwen3QueryInstruction,
		}, nil
	case ProviderOpenAI:
		return providerDefaults{
			endpoint:         "https://api.openai.com/v1/embeddings",
			model:            "text-embedding-3-small",
			dimensions:       1536,
			maxBatchSize:     64,
			minScore:         0.30,
			supportsMRL:      true,
			queryInstruction: "",
		}, nil
	default:
		return providerDefaults{}, fmt.Errorf("unsupported embedding provider: %q (supported: %s, %s, %s)",
			provider, ProviderOpenRouter, ProviderCloudflare, ProviderOpenAI)
	}
}

type modelCapabilities struct {
	defaultDims int
	supportsMRL bool
	minScore    float64
}

func knownModelCapabilities(model string) (modelCapabilities, bool) {
	low := strings.ToLower(strings.TrimSpace(model))
	switch {
	case strings.Contains(low, "qwen3-embedding-8b"):
		return modelCapabilities{defaultDims: 1024, supportsMRL: true, minScore: 0.40}, true
	case strings.Contains(low, "qwen3-embedding-0.6b"):
		return modelCapabilities{defaultDims: 1024, supportsMRL: false, minScore: 0.40}, true
	case strings.Contains(low, "text-embedding-3-small"):
		return modelCapabilities{defaultDims: 1536, supportsMRL: true, minScore: 0.30}, true
	case strings.Contains(low, "text-embedding-3-large"):
		return modelCapabilities{defaultDims: 3072, supportsMRL: true, minScore: 0.30}, true
	default:
		return modelCapabilities{}, false
	}
}

// NewProvider constructs the configured embeddings Provider.
func NewProvider(cfg config.EmbeddingConf) (Provider, error) {
	cfg = cfg.WithWorkersAITextCredentials()
	name := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if name == "" {
		name = ProviderOpenRouter
	}
	defs, err := defaultsFor(name, strings.TrimSpace(cfg.AccountID))
	if err != nil {
		return nil, err
	}

	endpoint := defs.endpoint
	if raw := strings.TrimSpace(cfg.BaseURL); raw != "" {
		endpoint, err = normalizeEmbeddingsURL(raw)
		if err != nil {
			return nil, err
		}
	}

	model := defs.model
	if cfg.RecommendedSearch() && cfg.BaseURL == "" {
		switch name {
		case ProviderOpenAI:
			model = "text-embedding-3-large"
		case ProviderOpenRouter:
			model = "openai/text-embedding-3-large"
		}
	}
	if m := strings.TrimSpace(cfg.Model); m != "" {
		model = m
	}

	// Resolve dimensions and MRL support from the selected model, not just the provider.
	caps, known := knownModelCapabilities(model)
	dims := 0
	supportsMRL := false
	minScore := defs.minScore
	if known {
		dims = caps.defaultDims
		supportsMRL = caps.supportsMRL
		minScore = caps.minScore
	}
	if cfg.Dimensions > 0 {
		dims = cfg.Dimensions
	}

	maxBatch := defs.maxBatchSize
	if cfg.BatchSize > 0 && cfg.BatchSize < maxBatch {
		maxBatch = cfg.BatchSize
	}

	// Only apply the Qwen3 instruction prefix when using a Qwen3 embedding model.
	queryInstruction := defs.queryInstruction
	if !strings.Contains(strings.ToLower(model), "qwen3-embedding") {
		queryInstruction = ""
	}

	requestDims := cfg.Dimensions > 0 || (known && supportsMRL && name == ProviderOpenRouter)

	prov := newOpenAICompatProvider(openAICompatOptions{
		name:             name,
		endpoint:         endpoint,
		apiKey:           strings.TrimSpace(cfg.APIKey),
		model:            model,
		dimensions:       dims,
		requestDims:      requestDims,
		maxBatchSize:     maxBatch,
		defaultMinScore:  minScore,
		supportsMRL:      supportsMRL,
		queryInstruction: queryInstruction,
		referer:          strings.TrimSpace(cfg.Referer),
		title:            strings.TrimSpace(cfg.Title),
		timeout:          cfg.IndexTimeout,
		queryTimeout:     cfg.QueryTimeout,
		sendDataDeny:     name == ProviderOpenRouter,
		zdr:              cfg.RecommendedSearch() && name == ProviderOpenRouter,
	})
	if cfg.RecommendedSearch() && cfg.BaseURL == "" && strings.TrimSpace(cfg.APIKey) == "" {
		return unavailableProvider{Provider: prov}, nil
	}
	return prov, nil
}

// unavailableProvider intentionally makes no network requests when the optional
// recommended text provider lacks credentials; lexical and visual search remain.
type unavailableProvider struct{ Provider }

func (p unavailableProvider) EmbedQuery(context.Context, string) ([]float32, error) {
	return nil, fmt.Errorf("text embedding credentials unavailable")
}
func (p unavailableProvider) EmbedDocuments(context.Context, []string) ([][]float32, error) {
	return nil, fmt.Errorf("text embedding credentials unavailable")
}

// normalizeEmbeddingsURL turns a base URL (e.g. https://example.com/v1 or an
// already-full .../embeddings URL) into the POST embeddings endpoint using
// parsed URL components.
func normalizeEmbeddingsURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid embedding base_url: %w", err)
	}
	if u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid embedding base_url %q: must be an http(s) URL with hostname", raw)
	}
	if u.User != nil {
		return "", fmt.Errorf("invalid embedding base_url: must not include embedded credentials")
	}
	u.RawQuery = ""
	u.Fragment = ""
	p := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(p, "/embeddings") {
		p += "/embeddings"
	}
	u.Path = p
	return u.String(), nil
}

// Normalize returns an L2-normalized copy of vec. A zero-norm vector is
// returned unchanged.
func Normalize(vec []float32) []float32 {
	out := make([]float32, len(vec))
	var sum float64
	for _, v := range vec {
		f := float64(v)
		sum += f * f
	}
	if sum == 0 {
		copy(out, vec)
		return out
	}
	inv := float32(1.0 / math.Sqrt(sum))
	for i, v := range vec {
		out[i] = v * inv
	}
	return out
}

// TruncateAndNormalize truncates vec to dims (when dims > 0 and dims < len(vec))
// and L2-normalizes the result.
func TruncateAndNormalize(vec []float32, dims int) []float32 {
	if dims > 0 && dims < len(vec) {
		return Normalize(vec[:dims])
	}
	return Normalize(vec)
}

// Dot computes the dot product of two equal-length vectors. For L2-normalized
// vectors this equals cosine similarity. Returns an error on length mismatch.
func Dot(a, b []float32) (float32, error) {
	if len(a) != len(b) {
		return 0, fmt.Errorf("vector length mismatch: %d != %d", len(a), len(b))
	}
	var sum float32
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum, nil
}

// EncodeVector serializes a float32 slice as little-endian IEEE 754 bytes.
func EncodeVector(vec []float32) []byte {
	buf := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	return buf
}

// DecodeVector deserializes little-endian IEEE 754 bytes back into a float32 slice.
func DecodeVector(data []byte) ([]float32, error) {
	if len(data)%4 != 0 {
		return nil, fmt.Errorf("invalid vector byte length %d: must be a multiple of 4", len(data))
	}
	vec := make([]float32, len(data)/4)
	for i := range vec {
		vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return vec, nil
}
