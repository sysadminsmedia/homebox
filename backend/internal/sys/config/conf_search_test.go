package config

import (
	"encoding/json"
	"testing"

	"github.com/ardanlabs/conf/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testProviderOpenAI = "openai"

func Test_SearchConf_Defaults(t *testing.T) {
	var cfg Config
	_, err := conf.Parse("HBOXTEST", &cfg)
	require.NoError(t, err)

	assert.Equal(t, "database", cfg.Search.Driver)
	assert.Equal(t, "http://localhost:7700", cfg.Search.Meilisearch.Host)
	assert.Equal(t, "homebox_entities", cfg.Search.Meilisearch.Index)
	assert.Equal(t, int64(1000), cfg.Search.Meilisearch.MaxHits)
}

func Test_MeilisearchConf_Validate(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		wantErr bool
	}{
		{"https remote", "https://search.example.com", false},
		{"https remote with port", "https://search.example.com:7700", false},
		{"http localhost", "http://localhost:7700", false},
		{"http 127.0.0.1", "http://127.0.0.1:7700", false},
		{"http 127/8 loopback", "http://127.0.0.2:7700", false},
		{"http ipv6 loopback", "http://[::1]:7700", false},
		{"http hostname deferred to dial", "http://meilisearch:7700", false},
		{"http fqdn deferred to dial", "http://search.example.com:7700", false},
		{"http missing hostname", "http://:7700", true},
		{"http rfc1918 10/8", "http://10.0.0.5:7700", false},
		{"http rfc1918 172.16/12", "http://172.16.0.1:7700", false},
		{"http rfc1918 172.31 upper bound", "http://172.31.255.254:7700", false},
		{"http rfc1918 192.168/16", "http://192.168.1.20:7700", false},
		{"http just outside 172.16/12 rejected", "http://172.32.0.1:7700", true},
		{"http public ip rejected", "http://8.8.8.8:7700", true},
		{"http ipv6 ula fd00::/8", "http://[fd00::1]:7700", false},
		{"http ipv6 ula fc00::/8", "http://[fc00::1]:7700", false},
		{"http ipv6 public rejected", "http://[2001:4860:4860::8888]:7700", true},
		{"empty host", "", true},
		{"unsupported scheme", "ftp://localhost", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := MeilisearchConf{Host: tt.host}.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func Test_MeilisearchConf_RedactsAPIKey(t *testing.T) {
	c := MeilisearchConf{APIKey: "super-secret-meili-key"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "super-secret-meili-key")
	assert.Contains(t, string(out), sentinel)
}

func Test_EmbeddingConf_Defaults(t *testing.T) {
	var cfg Config
	_, err := conf.Parse("HBOXTEST", &cfg)
	require.NoError(t, err)

	assert.Equal(t, "openrouter", cfg.Search.Embedding.Provider)
	assert.Equal(t, 0, cfg.Search.Embedding.Dimensions)
	assert.Equal(t, 32, cfg.Search.Embedding.BatchSize)
	assert.Equal(t, 1000, cfg.Search.Embedding.MaxHits)
	assert.InDelta(t, float64(-1), cfg.Search.Embedding.MinScore, 1e-9)
	assert.True(t, cfg.Search.Embedding.Hybrid)
	assert.Equal(t, "Homebox", cfg.Search.Embedding.Title)
	assert.Equal(t, "2s", cfg.Search.Embedding.QueryTimeout.String())
	assert.Equal(t, "30s", cfg.Search.Embedding.IndexTimeout.String())
	assert.Equal(t, "30s", cfg.Search.Embedding.CircuitCooldown.String())
}

func Test_EmbeddingConf_Validate(t *testing.T) {
	base := EmbeddingConf{
		Provider:        "openrouter",
		APIKey:          "sk-test",
		BatchSize:       32,
		QueryTimeout:    2000000000,
		IndexTimeout:    30000000000,
		CircuitCooldown: 30000000000,
		MaxHits:         1000,
		MinScore:        -1,
	}
	tests := []struct {
		name    string
		mutate  func(*EmbeddingConf)
		wantErr bool
	}{
		{"valid openrouter", func(_ *EmbeddingConf) {}, false},
		{"valid cloudflare", func(c *EmbeddingConf) { c.Provider = "cloudflare"; c.AccountID = "acct-1" }, false},
		{"cloudflare missing account_id", func(c *EmbeddingConf) { c.Provider = "cloudflare" }, true},
		{"valid openai local http no key", func(c *EmbeddingConf) {
			c.Provider = testProviderOpenAI
			c.BaseURL = "http://127.0.0.1:11434/v1"
			c.APIKey = ""
		}, false},
		{"valid openai localhost no key", func(c *EmbeddingConf) {
			c.Provider = testProviderOpenAI
			c.BaseURL = "http://localhost:11434/v1"
			c.APIKey = ""
		}, false},
		{"valid openai docker service no key", func(c *EmbeddingConf) {
			c.Provider = testProviderOpenAI
			c.BaseURL = "http://ollama:11434/v1"
			c.APIKey = ""
		}, false},
		{"https missing hostname rejected", func(c *EmbeddingConf) { c.BaseURL = "https:///v1" }, true},
		{"base_url embedded credentials rejected", func(c *EmbeddingConf) { c.BaseURL = "https://user:pass@example.com/v1" }, true},
		{"base_url query rejected", func(c *EmbeddingConf) { c.BaseURL = "https://example.com/v1?foo=bar" }, true},
		{"remote missing api key", func(c *EmbeddingConf) { c.APIKey = "" }, true},
		{"insecure public http rejected", func(c *EmbeddingConf) { c.BaseURL = "http://8.8.8.8/v1" }, true},
		{"unsupported scheme rejected", func(c *EmbeddingConf) { c.BaseURL = "ftp://example.com/v1" }, true},
		{"unknown provider rejected", func(c *EmbeddingConf) { c.Provider = "unknown" }, true},
		{"zero batch size rejected", func(c *EmbeddingConf) { c.BatchSize = 0 }, true},
		{"zero max hits rejected", func(c *EmbeddingConf) { c.MaxHits = 0 }, true},
		{"negative dimensions rejected", func(c *EmbeddingConf) { c.Dimensions = -1 }, true},
		{"invalid min score rejected", func(c *EmbeddingConf) { c.MinScore = 1.5 }, true},
		{"valid explicit min score", func(c *EmbeddingConf) { c.MinScore = 0.42 }, false},
		{"zero circuit cooldown allowed", func(c *EmbeddingConf) { c.CircuitCooldown = 0 }, false},
		{"negative circuit cooldown rejected", func(c *EmbeddingConf) { c.CircuitCooldown = -1 }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)
			err := cfg.Validate()
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func Test_EmbeddingConf_RedactsAPIKey(t *testing.T) {
	c := EmbeddingConf{APIKey: "super-secret-embed-key"}

	out, err := json.Marshal(c)
	require.NoError(t, err)

	assert.NotContains(t, string(out), "super-secret-embed-key")
	assert.Contains(t, string(out), sentinel)
}

func TestRobustRerankerConfigAndPrivacy(t *testing.T) {
	var cfg Config
	_, err := conf.Parse("HBOXTEST", &cfg)
	require.NoError(t, err)
	c := cfg.Search.Embedding
	c.Provider = testProviderOpenAI
	c.BaseURL = "http://localhost:11434/v1"
	c.Experimental = true
	c.ExperimentalStrategy = "recommended"
	c.RobustRerankModel = "local-cross-encoder"
	c.RobustRerankEndpoint = "http://localhost:7997/rerank"
	c.RobustRerankAPIKey = "secret-reranker-token"
	require.True(t, c.RecommendedSearch(), "reuse recommended document embeddings")
	require.True(t, c.RobustSearch())
	require.NoError(t, c.Validate())
	encoded, err := json.Marshal(c)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), c.RobustRerankAPIKey)
	c.RobustRerankEndpoint = "https://8.8.8.8/rerank"
	require.Error(t, c.Validate(), "remote reranking requires explicit opt-in")
	c.RobustRerankAllowRemote = true
	require.NoError(t, c.Validate())
	c.RobustRerankEndpoint = "http://8.8.8.8/rerank"
	require.Error(t, c.Validate())
	c.RobustRerankEndpoint = "https://example.com/rerank"
	c.ExperimentalStrategy = "legacy"
	require.Error(t, c.Validate(), "endpoint only active in the current experimental mode")
	c.RobustRerankEndpoint = ""
	require.NoError(t, c.Validate())
	require.False(t, c.RobustSearch())
}

func TestExperimentalSearchUsesImprovedRankingByDefault(t *testing.T) {
	require.False(t, (EmbeddingConf{}).RobustSearch())
	for _, strategy := range []string{"", "recommended"} {
		c := EmbeddingConf{Experimental: true, ExperimentalStrategy: strategy}
		require.True(t, c.RobustSearch())
		require.True(t, c.RecommendedSearch())
	}
	require.False(t, (EmbeddingConf{Experimental: true, ExperimentalStrategy: "legacy"}).RobustSearch())
}

func TestRobustOpenRouterRerankDefaults(t *testing.T) {
	var cfg Config
	_, err := conf.Parse("HBOXTEST", &cfg)
	require.NoError(t, err)
	c := cfg.Search.Embedding
	c.Experimental = true
	c.APIKey = "embedding-key"
	eff := c.EffectiveRerank()
	require.Equal(t, OpenRouterRerankEndpoint, eff.RobustRerankEndpoint)
	require.Equal(t, OpenRouterRerankModel, eff.RobustRerankModel)
	require.Equal(t, c.APIKey, eff.RobustRerankAPIKey)
	require.True(t, eff.RobustRerankAllowRemote)
	require.NoError(t, eff.Validate())
	require.Empty(t, c.RobustRerankEndpoint, "do not modify original config")
	c.RobustRerankModel = "custom/reranker"
	c.RobustRerankAPIKey = "dedicated-key"
	eff = c.EffectiveRerank()
	require.Equal(t, "custom/reranker", eff.RobustRerankModel)
	require.Equal(t, "dedicated-key", eff.RobustRerankAPIKey)
	for _, mutate := range []func(*EmbeddingConf){
		func(c *EmbeddingConf) { c.Experimental = false },
		func(c *EmbeddingConf) { c.ExperimentalStrategy = "legacy" },
		func(c *EmbeddingConf) { c.RobustRerankDisableAuto = true },
		func(c *EmbeddingConf) { c.Provider = testProviderOpenAI },
		func(c *EmbeddingConf) { c.BaseURL = "https://example.test/v1" },
		func(c *EmbeddingConf) { c.APIKey = ""; c.RobustRerankAPIKey = "" },
	} {
		copy := c
		mutate(&copy)
		require.Empty(t, copy.EffectiveRerank().RobustRerankEndpoint)
	}
	c.RobustRerankEndpoint = "http://localhost:8990/rerank"
	c.RobustRerankAPIKey = ""
	eff = c.EffectiveRerank()
	require.Equal(t, c.RobustRerankEndpoint, eff.RobustRerankEndpoint)
	require.Empty(t, eff.RobustRerankAPIKey, "never reuse embedding key for a custom endpoint")
	require.False(t, eff.RobustRerankAllowRemote)
}
