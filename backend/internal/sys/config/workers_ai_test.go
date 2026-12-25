package config

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/ardanlabs/conf/v3"
	"github.com/stretchr/testify/require"
)

const (
	testWorkersKey       = "workers-only-key"
	testOpenRouterKey    = "openrouter-only-key"
	testLegacyWorkersKey = "legacy-only-key"
)

func TestWorkersAIIndependentProviderConfiguration(t *testing.T) {
	var cfg Config
	_, err := conf.Parse("HBOXTEST", &cfg)
	require.NoError(t, err)
	c := cfg.Search.Embedding
	c.APIKey = testOpenRouterKey
	c.Experimental = true
	c.ImageSearch = true
	c.ImageAllowRemote = true
	c.ImageRegionProvider = WorkersAIProvider
	c.WorkersAIAccountID = "0123456789abcdef0123456789abcdef"
	c.WorkersAIAPIKey = testWorkersKey
	require.NoError(t, c.Validate())
	require.True(t, c.GeminiEnabled(), "Cloudflare grounding preserves OpenRouter image inference")
	eff := c.EffectiveRerank()
	require.Equal(t, OpenRouterRerankEndpoint, eff.RobustRerankEndpoint)
	require.Equal(t, c.APIKey, eff.RobustRerankAPIKey)
	endpoint, token, err := c.WorkersAIEndpoint(WorkersAIGroundingModel)
	require.NoError(t, err)
	require.Equal(t, "https://api.cloudflare.com/client/v4/accounts/"+c.WorkersAIAccountID+"/ai/run/"+WorkersAIGroundingModel, endpoint)
	require.Equal(t, c.WorkersAIAPIKey, token)
	c.ImageProvider = WorkersAIProvider
	c.RobustRerankProvider = WorkersAIProvider
	c.RobustRerankAllowRemote = true
	require.NoError(t, c.Validate())
	require.False(t, c.GeminiEnabled(), "explicit Workers AI image provider overrides Gemini")
	require.Empty(t, c.EffectiveRerank().RobustRerankEndpoint)
	encoded, err := json.Marshal(c)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), c.WorkersAIAPIKey)
	require.NotContains(t, string(encoded), c.APIKey)
	for _, mutate := range []func(*EmbeddingConf){
		func(c *EmbeddingConf) { c.WorkersAIAccountID = "../evil/path" },
		func(c *EmbeddingConf) { c.WorkersAIAPIKey = "" },
		func(c *EmbeddingConf) { c.ImageAllowRemote = false },
		func(c *EmbeddingConf) { c.RobustRerankAllowRemote = false },
		func(c *EmbeddingConf) { c.ImageEndpoint = "https://example.test" },
		func(c *EmbeddingConf) { c.ImageRegionEndpoint = "https://example.test" },
		func(c *EmbeddingConf) { c.RobustRerankEndpoint = "https://example.test" },
		func(c *EmbeddingConf) { c.ImageDimensions = 300 },
		func(c *EmbeddingConf) { c.Experimental = false },
	} {
		copy := c
		mutate(&copy)
		require.Error(t, copy.Validate())
	}
	c.Provider = WorkersAIProvider
	require.NoError(t, c.Validate(), "dedicated credentials can also configure primary text")
	eff = c.WithWorkersAITextCredentials()
	require.Equal(t, c.WorkersAIAPIKey, eff.APIKey)
	require.Equal(t, c.WorkersAIAccountID, eff.AccountID)
}

func TestWorkersAIEnvironmentConfiguration(t *testing.T) {
	t.Setenv("HBOX_SEARCH_DRIVER", "embedding")
	t.Setenv("HBOX_SEARCH_EMBEDDING_PROVIDER", "openrouter")
	t.Setenv("HBOX_SEARCH_EMBEDDING_API_KEY", testOpenRouterKey)
	t.Setenv("HBOX_SEARCH_EMBEDDING_EXPERIMENTAL", "true")
	t.Setenv("HBOX_SEARCH_EMBEDDING_IMAGE_SEARCH", "true")
	t.Setenv("HBOX_SEARCH_EMBEDDING_IMAGE_ALLOW_REMOTE", "true")
	t.Setenv("HBOX_SEARCH_EMBEDDING_IMAGE_REGION_PROVIDER", "cloudflare")
	t.Setenv("HBOX_SEARCH_EMBEDDING_WORKERS_AI_ACCOUNT_ID", "0123456789abcdef0123456789abcdef")
	const canonical = "HBOX_SEARCH_EMBEDDING_WORKERS_AI_API_KEY"
	const legacy = "HBOX_SEARCH_EMBEDDING_WORKERS_AIAPI_KEY"
	// Capture and restore inherited values before explicitly unsetting either
	// spelling. Each subtest sets only the intended configuration.
	t.Setenv(canonical, "")
	t.Setenv(legacy, "")
	for _, tc := range []struct {
		name           string
		canonicalSet   bool
		canonicalValue string
		legacyValue    string
		want           string
	}{
		{"documented spelling", true, testWorkersKey, "", testWorkersKey},
		{"legacy spelling", false, "", testLegacyWorkersKey, testLegacyWorkersKey},
		{"canonical precedence", true, testWorkersKey, testLegacyWorkersKey, testWorkersKey},
		{"explicit empty canonical rejects legacy fallback", true, "", testLegacyWorkersKey, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(canonical, tc.canonicalValue)
			t.Setenv(legacy, tc.legacyValue)
			if !tc.canonicalSet {
				require.NoError(t, os.Unsetenv(canonical))
			}
			cfg, err := New("test", "test")
			if tc.want == "" {
				require.ErrorContains(t, err, "workers AI account ID and API token")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, cfg.Search.Embedding.WorkersAIAPIKey)
			require.Equal(t, testOpenRouterKey, cfg.Search.Embedding.APIKey)
		})
	}
}
