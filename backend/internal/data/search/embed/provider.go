// Package embed provides pluggable text embedding providers backed by a
// shared OpenAI-compatible HTTP client (OpenRouter, Cloudflare Workers AI, and
// OpenAI / self-hosted servers).
package embed

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"strings"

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

// NewProvider constructs the configured embeddings Provider.
func NewProvider(cfg config.EmbeddingConf) (Provider, error) {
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
		endpoint = normalizeEmbeddingsURL(raw)
	}

	model := defs.model
	if m := strings.TrimSpace(cfg.Model); m != "" {
		model = m
	}

	dims := defs.dimensions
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

	return newOpenAICompatProvider(openAICompatOptions{
		name:             name,
		endpoint:         endpoint,
		apiKey:           strings.TrimSpace(cfg.APIKey),
		model:            model,
		dimensions:       dims,
		requestDims:      cfg.Dimensions > 0 || (name == ProviderOpenRouter && defs.supportsMRL),
		maxBatchSize:     maxBatch,
		defaultMinScore:  defs.minScore,
		supportsMRL:      defs.supportsMRL,
		queryInstruction: queryInstruction,
		referer:          strings.TrimSpace(cfg.Referer),
		title:            strings.TrimSpace(cfg.Title),
		timeout:          cfg.IndexTimeout,
		queryTimeout:     cfg.QueryTimeout,
		sendDataDeny:     name == ProviderOpenRouter,
	}), nil
}

// normalizeEmbeddingsURL turns a base URL (e.g. https://example.com/v1 or an
// already-full .../embeddings URL) into the POST embeddings endpoint.
func normalizeEmbeddingsURL(raw string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if strings.HasSuffix(trimmed, "/embeddings") {
		return trimmed
	}
	return trimmed + "/embeddings"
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
