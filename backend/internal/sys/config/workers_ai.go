package config

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	WorkersAIProvider       = "cloudflare"
	WorkersAIGroundingModel = "@cf/moondream/moondream3.1-9B-A2B"
	WorkersAIImageModel     = "@cf/google/embeddinggemma-2"
	WorkersAIRerankModel    = "@cf/baai/bge-reranker-base-v2"
	workersAIRerankLegacy   = "@cf/baai/bge-reranker-base"
)

var workersAIAccountPattern = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)

// WorkersAICredentials are independent of the OpenRouter key. Existing
// standard Cloudflare text configurations can reuse their own account/key.
func (c EmbeddingConf) WorkersAICredentials() (account, key string) {
	account = strings.TrimSpace(c.WorkersAIAccountID)
	key = strings.TrimSpace(c.WorkersAIAPIKey)
	if account == "" && key == "" && strings.EqualFold(strings.TrimSpace(c.Provider), WorkersAIProvider) && strings.TrimSpace(c.BaseURL) == "" {
		return strings.TrimSpace(c.AccountID), strings.TrimSpace(c.APIKey)
	}
	return account, key
}

// WithWorkersAITextCredentials permits a single dedicated credential pair for
// all native Cloudflare inference, without replacing custom endpoint keys.
func (c EmbeddingConf) WithWorkersAITextCredentials() EmbeddingConf {
	if strings.EqualFold(strings.TrimSpace(c.Provider), WorkersAIProvider) && strings.TrimSpace(c.BaseURL) == "" &&
		c.WorkersAIAccountID != "" && c.WorkersAIAPIKey != "" {
		c.AccountID, c.APIKey = c.WorkersAICredentials()
	}
	return c
}

// WorkersAIEndpoint permits only the fixed native model routes. No provided
// credential can be forwarded to a caller-controlled host or path.
func (c EmbeddingConf) WorkersAIEndpoint(model string) (endpoint, key string, err error) {
	account, key := c.WorkersAICredentials()
	if !workersAIAccountPattern.MatchString(account) || key == "" {
		return "", "", errors.New("workers AI requires a valid 32-character account ID and API token")
	}
	switch model {
	case WorkersAIGroundingModel, WorkersAIImageModel, WorkersAIRerankModel, workersAIRerankLegacy:
		return fmt.Sprintf("https://api.cloudflare.com/client/v4/accounts/%s/ai/run/%s", account, model), key, nil
	default:
		return "", "", errors.New("unsupported native Workers AI model")
	}
}

func (c EmbeddingConf) WorkersAIRerankerModel() string {
	if c.RobustRerankModel != "" {
		return c.RobustRerankModel
	}
	return WorkersAIRerankModel
}

func (c EmbeddingConf) validateWorkersAI() error {
	if c.WorkersAIAccountID != "" || c.WorkersAIAPIKey != "" {
		if !workersAIAccountPattern.MatchString(strings.TrimSpace(c.WorkersAIAccountID)) || strings.TrimSpace(c.WorkersAIAPIKey) == "" {
			return errors.New("workers AI account ID and API token must both be configured")
		}
	}
	if err := c.validateWorkersAIImage(); err != nil {
		return err
	}
	if err := c.validateWorkersAIRegion(); err != nil {
		return err
	}
	return c.validateWorkersAIRerank()
}

func (c EmbeddingConf) validateWorkersAIImage() error {
	if c.ImageProvider == "" {
		return nil
	}
	if c.ImageProvider != WorkersAIProvider || !c.RobustSearch() || !c.ImageSearch || !c.ImageAllowRemote || c.ImageEndpoint != "" ||
		(c.ImageModel != "" && c.ImageModel != WorkersAIImageModel) ||
		(c.ImageDimensions != 128 && c.ImageDimensions != 256 && c.ImageDimensions != 512 && c.ImageDimensions != 768) {
		return errors.New("workers AI image provider requires current experimental image search, remote consent, no custom endpoint, EmbeddingGemma 2, and 128/256/512/768 dimensions")
	}
	_, _, err := c.WorkersAIEndpoint(WorkersAIImageModel)
	return err
}

func (c EmbeddingConf) validateWorkersAIRegion() error {
	if c.ImageRegionProvider == "" {
		return nil
	}
	if c.ImageRegionProvider != WorkersAIProvider || !c.RobustSearch() || !c.ImageSearch || !c.ImageRegions || !c.ImageAllowRemote || c.ImageRegionEndpoint != "" ||
		(c.ImageRegionModel != "" && c.ImageRegionModel != WorkersAIGroundingModel) {
		return errors.New("workers AI region provider requires current experimental image search, enabled regions, remote consent, Moondream, and no custom endpoint")
	}
	_, _, err := c.WorkersAIEndpoint(WorkersAIGroundingModel)
	return err
}

func (c EmbeddingConf) validateWorkersAIRerank() error {
	if c.RobustRerankProvider == "" {
		return nil
	}
	model := c.WorkersAIRerankerModel()
	if c.RobustRerankProvider != WorkersAIProvider || !c.RobustSearch() || !c.RobustRerankAllowRemote || c.RobustRerankEndpoint != "" ||
		(model != WorkersAIRerankModel && model != workersAIRerankLegacy) {
		return errors.New("workers AI reranker requires current experimental mode, remote consent, BGE reranker, and no custom endpoint")
	}
	_, _, err := c.WorkersAIEndpoint(model)
	return err
}
