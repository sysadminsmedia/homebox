// Package config provides the configuration for the application.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ardanlabs/conf/v3"
)

// redactedValue is the sentinel substituted for any sensitive field when the
// configuration is serialized (e.g. via Print). It must not match any plausible
// real value.
const redactedValue = "[REDACTED]"

// redactURLUserinfo returns raw with any password component of an embedded
// userinfo section replaced by the redaction sentinel. The username is left
// visible so operators can still recognize which account is configured. Inputs
// that are not parseable URLs, or that contain no password, are returned
// unchanged.
func redactURLUserinfo(raw string) string {
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, hasPassword := u.User.Password(); !hasPassword {
		return raw
	}
	// Plain "REDACTED" is used here (rather than redactedValue) so it survives
	// URL percent-encoding without becoming "%5BREDACTED%5D".
	u.User = url.UserPassword(u.User.Username(), "REDACTED")
	return u.String()
}

const (
	ModeDevelopment = "development"
	ModeProduction  = "production"
)

type Config struct {
	conf.Version
	Mode       string         `yaml:"mode"       conf:"default:development"` // development or production
	Web        WebConfig      `yaml:"web"`
	Storage    Storage        `yaml:"storage"`
	Database   Database       `yaml:"database"`
	Log        LoggerConf     `yaml:"logger"`
	Mailer     MailerConf     `yaml:"mailer"`
	Demo       bool           `yaml:"demo"`
	Debug      DebugConf      `yaml:"debug"`
	Options    Options        `yaml:"options"`
	OIDC       OIDCConf       `yaml:"oidc"`
	LabelMaker LabelMakerConf `yaml:"labelmaker"`
	Thumbnail  Thumbnail      `yaml:"thumbnail"`
	Barcode    BarcodeAPIConf `yaml:"barcode"`
	Otel       OTelConfig     `yaml:"otel"`
	Auth       AuthConfig     `yaml:"auth"`
	Notifier   NotifierConf   `yaml:"notifier"`
	Search     SearchConf     `yaml:"search"`
	MCP        MCPConf        `yaml:"mcp"`
}

// MCPConf configures the embedded Model Context Protocol (MCP) server mounted
// at /mcp (respecting Web.AppBase).
type MCPConf struct {
	Enabled                  bool   `yaml:"enabled"                     conf:"default:true"`
	AppsEnabled              bool   `yaml:"apps_enabled"                conf:"default:true"`
	Readonly                 bool   `yaml:"readonly"                    conf:"default:false"`
	PublicURL                string `yaml:"public_url"`
	LabelBrandingText        string `yaml:"label_branding_text"         conf:"default:Homebox"`
	MaxBulkActionItems       int    `yaml:"max_bulk_action_items"       conf:"default:500"`
	BodyLimitBytes           int64  `yaml:"body_limit_bytes"            conf:"default:146800640"`
	MaxInlineAttachmentBytes int64  `yaml:"max_inline_attachment_bytes" conf:"default:20971520"`
	RateLimitEnabled         bool   `yaml:"rate_limit_enabled"          conf:"default:false"`
	RateLimitRPM             int    `yaml:"rate_limit_rpm"              conf:"default:120"`
	RateLimitBurst           int    `yaml:"rate_limit_burst"            conf:"default:30"`
	CodemodeTimeoutSeconds   int    `yaml:"codemode_timeout_seconds"    conf:"default:30"`
	CodemodeMaxCalls         int    `yaml:"codemode_max_calls"          conf:"default:100"`
	CodemodeMaxLogBytes      int    `yaml:"codemode_max_log_bytes"      conf:"default:65536"`
	CodemodeMaxResultBytes   int    `yaml:"codemode_max_result_bytes"   conf:"default:1048576"`
}

// Validate checks MCPConf values. PublicURL, when provided, must be an HTTPS
// origin (or HTTP localhost / 127.0.0.1 for local development) with no path,
// query, or fragment.
func (c MCPConf) Validate() error {
	if c.MaxBulkActionItems <= 0 {
		return errors.New("mcp.max_bulk_action_items must be a positive integer")
	}
	if c.BodyLimitBytes <= 0 {
		return errors.New("mcp.body_limit_bytes must be a positive integer")
	}
	if c.MaxInlineAttachmentBytes <= 0 {
		return errors.New("mcp.max_inline_attachment_bytes must be a positive integer")
	}
	if c.RateLimitRPM < 0 {
		return errors.New("mcp.rate_limit_rpm must be non-negative")
	}
	if c.RateLimitBurst < 0 {
		return errors.New("mcp.rate_limit_burst must be non-negative")
	}
	if c.RateLimitEnabled && (c.RateLimitRPM <= 0 || c.RateLimitBurst <= 0) {
		return errors.New("mcp.rate_limit_rpm and mcp.rate_limit_burst must be positive when rate_limit_enabled is true")
	}
	if c.CodemodeTimeoutSeconds <= 0 {
		return errors.New("mcp.codemode_timeout_seconds must be a positive integer")
	}
	if c.CodemodeMaxCalls <= 0 {
		return errors.New("mcp.codemode_max_calls must be a positive integer")
	}
	if c.CodemodeMaxLogBytes <= 0 {
		return errors.New("mcp.codemode_max_log_bytes must be a positive integer")
	}
	if c.CodemodeMaxResultBytes <= 0 {
		return errors.New("mcp.codemode_max_result_bytes must be a positive integer")
	}
	if raw := strings.TrimSpace(c.PublicURL); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return fmt.Errorf("mcp.public_url must be an HTTPS origin with no path, got: %q", raw)
		}
		hostname := u.Hostname()
		local := u.Scheme == "http" && (hostname == "localhost" || hostname == "127.0.0.1")
		if u.Scheme != httpsScheme && !local {
			return fmt.Errorf("mcp.public_url must use https (or http for localhost/127.0.0.1), got: %q", raw)
		}
		origin := u.Scheme + "://" + u.Host
		if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || (raw != origin && raw != origin+"/") {
			return fmt.Errorf("mcp.public_url must be an origin with no path, query, or fragment, got: %q", raw)
		}
	}
	return nil
}

// SearchConf selects and configures the free-text search engine. The default
// "database" driver searches directly in SQLite/PostgreSQL and needs no extra
// services. The "meilisearch" driver delegates matching to an external
// Meilisearch instance for typo-tolerant, relevance-ranked search. The
// "embedding" driver uses pluggable embeddings providers for hybrid semantic
// and keyword search backed by vectors stored in the primary database.
type SearchConf struct {
	Driver      string          `yaml:"driver"      conf:"default:database"`
	Meilisearch MeilisearchConf `yaml:"meilisearch"`
	Embedding   EmbeddingConf   `yaml:"embedding"`
}

const httpsScheme = "https"

const OpenRouterRerankEndpoint = "https://openrouter.ai/api/v1/rerank"
const OpenRouterRerankModel = "cohere/rerank-5-fast"

// EmbeddingConf configures vector search when SearchConf.Driver is "embedding".
// Defaults for BaseURL, Model, Dimensions, BatchSize, and MinScore are filled
// per provider when omitted or left at their sentinel values.
type EmbeddingConf struct {
	// Provider selects the embeddings backend: "openrouter", "cloudflare", or "openai".
	Provider         string        `yaml:"provider"          conf:"default:openrouter"`
	APIKey           string        `yaml:"api_key"`
	AccountID        string        `yaml:"account_id"`                         // Cloudflare Workers AI only
	BaseURL          string        `yaml:"base_url"`                           // optional override per provider
	Model            string        `yaml:"model"`                              // optional override per provider
	Dimensions       int           `yaml:"dimensions"        conf:"default:0"` // 0 = provider default (or native for custom models)
	BatchSize        int           `yaml:"batch_size"        conf:"default:32"`
	QueryTimeout     time.Duration `yaml:"query_timeout"     conf:"default:2s"`
	IndexConcurrency int           `yaml:"index_concurrency" conf:"default:4"`
	IndexTimeout     time.Duration `yaml:"index_timeout"     conf:"default:30s"`
	CircuitCooldown  time.Duration `yaml:"circuit_cooldown"  conf:"default:30s"`
	MaxHits          int           `yaml:"max_hits"          conf:"default:1000"`
	// MinScore filters vector hits by cosine similarity. A negative value
	// selects the active provider/model's calibrated default.
	MinScore float64 `yaml:"min_score" conf:"default:-1"`
	// Hybrid unions semantic vector hits with DatabaseEngine keyword matches.
	Hybrid                  bool    `yaml:"hybrid"                     conf:"default:true"`
	Experimental            bool    `yaml:"experimental"               conf:"default:false"`
	ExperimentalStrategy    string  `yaml:"experimental_strategy"      conf:"default:recommended"`
	WorkersAIAccountID      string  `yaml:"workers_ai_account_id"`
	WorkersAIAPIKey         string  `yaml:"workers_ai_api_key"         conf:"env:SEARCH_EMBEDDING_WORKERS_AI_API_KEY"`
	RobustRerankProvider    string  `yaml:"robust_rerank_provider"`
	RobustRerankDisableAuto bool    `yaml:"robust_rerank_disable_auto" conf:"default:false"`
	RobustRerankEndpoint    string  `yaml:"robust_rerank_endpoint"`
	RobustRerankModel       string  `yaml:"robust_rerank_model"`
	RobustRerankAPIKey      string  `yaml:"robust_rerank_api_key"`
	RobustRerankAllowRemote bool    `yaml:"robust_rerank_allow_remote" conf:"default:false"`
	RobustRerankMinScore    float64 `yaml:"robust_rerank_min_score"    conf:"default:0"`
	LexicalWeight           float64 `yaml:"lexical_weight"             conf:"default:1.2"`
	SemanticWeight          float64 `yaml:"semantic_weight"            conf:"default:2"`
	IdentityWeight          float64 `yaml:"identity_weight"            conf:"default:0.65"`
	RerankWeight            float64 `yaml:"rerank_weight"              conf:"default:0"`
	ImageSearch             bool    `yaml:"image_search"               conf:"default:false"`
	ImageJoint              bool    `yaml:"image_joint"                conf:"default:false"`
	ImageJointWeight        float64 `yaml:"image_joint_weight"         conf:"default:1"`
	ImageCrossModal         bool    `yaml:"image_cross_modal"          conf:"default:true"`
	ImageSemanticWeight     float64 `yaml:"image_semantic_weight"      conf:"default:0.8"`
	ImageTextMinScore       float64 `yaml:"image_text_min_score"       conf:"default:0.25"`
	ImageRegions            bool    `yaml:"image_regions"              conf:"default:true"`
	ImageMaxRegions         int     `yaml:"image_max_regions"          conf:"default:3"`
	ImageRegionProvider     string  `yaml:"image_region_provider"`
	ImageRegionEndpoint     string  `yaml:"image_region_endpoint"`
	ImageRegionModel        string  `yaml:"image_region_model"`
	ImageRegionAPIKey       string  `yaml:"image_region_api_key"`
	ImageProvider           string  `yaml:"image_provider"`
	ImageEndpoint           string  `yaml:"image_endpoint"`
	ImageModel              string  `yaml:"image_model"`
	ImageDimensions         int     `yaml:"image_dimensions"           conf:"default:512"`
	ImageAllowRemote        bool    `yaml:"image_allow_remote"         conf:"default:false"`
	ImageAPIKey             string  `yaml:"image_api_key"`
	GeminiDimensions        int     `yaml:"gemini_dimensions"          conf:"default:3072"`
	Referer                 string  `yaml:"referer"` // optional OpenRouter HTTP-Referer header
	Title                   string  `yaml:"title"                      conf:"default:Homebox"`
}

// RecommendedSearch selects the benchmark-backed profile without changing the
// existing driver or opting users into remote image processing.
func (c EmbeddingConf) RecommendedSearch() bool {
	return c.Experimental && c.ExperimentalStrategy != "legacy"
}
func (c EmbeddingConf) RobustSearch() bool {
	return c.RecommendedSearch()
}

func (c EmbeddingConf) GeminiEnabled() bool {
	return c.RecommendedSearch() && c.ImageSearch && c.ImageProvider == "" && c.ImageEndpoint == "" && c.ImageAllowRemote && c.GeminiKey() != ""
}

func (c EmbeddingConf) GeminiKey() string {
	if key := strings.TrimSpace(c.ImageAPIKey); key != "" {
		return key
	}
	if strings.EqualFold(c.Provider, "openrouter") && c.BaseURL == "" {
		return strings.TrimSpace(c.APIKey)
	}
	return ""
}

// EffectiveRerank resolves the experimental OpenRouter default only for the
// standard embedding endpoint and a configured key. Custom endpoints keep
// their independent credentials and remote-data permission.
func (c EmbeddingConf) EffectiveRerank() EmbeddingConf {
	if !c.RobustSearch() || c.RobustRerankDisableAuto || c.RobustRerankProvider != "" || c.RobustRerankEndpoint != "" ||
		!strings.EqualFold(strings.TrimSpace(c.Provider), "openrouter") || strings.TrimSpace(c.BaseURL) != "" {
		return c
	}
	key := strings.TrimSpace(c.RobustRerankAPIKey)
	if key == "" {
		key = strings.TrimSpace(c.APIKey)
	}
	if key == "" {
		return c
	}
	c.RobustRerankEndpoint = OpenRouterRerankEndpoint
	if strings.TrimSpace(c.RobustRerankModel) == "" {
		c.RobustRerankModel = OpenRouterRerankModel
	}
	c.RobustRerankAPIKey = key
	// This is the same explicitly configured inference service, never an
	// arbitrary endpoint. All custom endpoints still require remote opt-in.
	c.RobustRerankAllowRemote = true
	return c
}

func (c EmbeddingConf) MarshalJSON() ([]byte, error) {
	type alias EmbeddingConf
	a := alias(c)
	if a.APIKey != "" {
		a.APIKey = redactedValue
	}
	if a.ImageAPIKey != "" {
		a.ImageAPIKey = redactedValue
	}
	if a.ImageRegionAPIKey != "" {
		a.ImageRegionAPIKey = redactedValue
	}
	if a.WorkersAIAPIKey != "" {
		a.WorkersAIAPIKey = redactedValue
	}
	if a.RobustRerankAPIKey != "" {
		a.RobustRerankAPIKey = redactedValue
	}
	return json.Marshal(a)
}

// Validate checks EmbeddingConf values and enforces https for non-local
// embedding endpoints so API keys cannot leak over plaintext HTTP.
//
//nolint:gocyclo // Existing filtering and validation branches remain explicit.
func (c EmbeddingConf) Validate() error {
	if err := c.validateWorkersAI(); err != nil {
		return err
	}
	c = c.WithWorkersAITextCredentials()
	provider := strings.ToLower(strings.TrimSpace(c.Provider))
	switch provider {
	case "openrouter", "cloudflare", "openai":
	default:
		return fmt.Errorf("search.embedding.provider must be one of openrouter, cloudflare, openai, got %q", c.Provider)
	}
	if c.BatchSize <= 0 {
		return errors.New("search.embedding.batch_size must be a positive integer")
	}
	if c.MaxHits <= 0 {
		return errors.New("search.embedding.max_hits must be a positive integer")
	}
	if c.QueryTimeout <= 0 {
		return errors.New("search.embedding.query_timeout must be positive")
	}
	if c.IndexConcurrency < 0 || c.IndexConcurrency > 8 {
		return errors.New("search.embedding.index_concurrency must be between 1 and 8 (0 uses the default)")
	}
	if c.IndexTimeout <= 0 {
		return errors.New("search.embedding.index_timeout must be positive")
	}
	if c.CircuitCooldown < 0 {
		return errors.New("search.embedding.circuit_cooldown must not be negative")
	}
	if c.Dimensions < 0 {
		return errors.New("search.embedding.dimensions must not be negative")
	}
	if c.MinScore != -1 && (c.MinScore < 0 || c.MinScore > 1) {
		return fmt.Errorf("search.embedding.min_score must be -1 (auto) or in [0, 1], got %v", c.MinScore)
	}

	if c.ExperimentalStrategy != "" && c.ExperimentalStrategy != "recommended" && c.ExperimentalStrategy != "legacy" {
		return errors.New("experimental_strategy must be recommended or legacy")
	}
	if math.IsNaN(c.RobustRerankMinScore) || c.RobustRerankMinScore < 0 || c.RobustRerankMinScore > 1 {
		return errors.New("robust_rerank_min_score must be in [0,1]")
	}
	if c.RobustRerankEndpoint != "" {
		u, err := url.Parse(c.RobustRerankEndpoint)
		if !c.RobustSearch() || err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != httpsScheme) || strings.TrimSpace(c.RobustRerankModel) == "" {
			return errors.New("robust reranker requires experimental search, model, and HTTP(S) endpoint without credentials/query/fragment")
		}
		if c.RobustRerankAllowRemote && u.Scheme != httpsScheme {
			return errors.New("remote reranking requires https")
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !IsLocalNetworkIP(ip) && !c.RobustRerankAllowRemote {
			return errors.New("public reranker requires explicit robust_rerank_allow_remote")
		}
	}
	if c.GeminiDimensions < 0 || c.GeminiDimensions > 3072 {
		return errors.New("gemini_dimensions must be between 0 and 3072")
	}
	if c.Experimental && (c.LexicalWeight < 0 || c.SemanticWeight < 0 || c.IdentityWeight < 0 || c.IdentityWeight > 1 || c.RerankWeight < 0 || c.RerankWeight > 1) {
		return errors.New("search.embedding.experimental weights must be nonnegative and identity_weight in [0,1]")
	}
	if c.ImageSearch && !c.Experimental {
		return errors.New("search.embedding.image_search requires experimental mode")
	}
	if c.ImageJointWeight < 0 || c.ImageSemanticWeight < 0 || c.ImageTextMinScore < 0 || c.ImageTextMinScore > 1 {
		return errors.New("image semantic weight must be nonnegative and image text min score in [0,1]")
	}
	if c.ImageJoint && (!c.ImageCrossModal || (c.ImageEndpoint == "" && !c.RecommendedSearch())) {
		return errors.New("image_joint requires cross-modal image endpoint")
	}
	if c.ImageMaxRegions < 0 || c.ImageMaxRegions > 8 {
		return errors.New("image_max_regions must be in [0,8]")
	}
	if c.ImageRegionEndpoint != "" {
		u, err := url.Parse(c.ImageRegionEndpoint)
		if !c.ImageSearch || !c.ImageRegions || err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != httpsScheme) || c.ImageRegionModel == "" {
			return errors.New("image region endpoint requires enabled regions, model and HTTP(S) URL")
		}
		if c.ImageAllowRemote && u.Scheme != httpsScheme {
			return errors.New("remote region endpoint requires https")
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !IsLocalNetworkIP(ip) && !c.ImageAllowRemote {
			return errors.New("public region endpoint requires explicit image_allow_remote")
		}
	}
	if c.ImageEndpoint != "" {
		u, err := url.Parse(c.ImageEndpoint)
		if !c.ImageSearch || err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != httpsScheme) || c.ImageModel == "" || c.ImageDimensions <= 0 || c.ImageDimensions > 8192 {
			return errors.New("search.embedding.image_endpoint requires enabled image search, an HTTP(S) URL without credentials/query/fragment, model, and 1–8192 dimensions")
		}
		if c.ImageAllowRemote && u.Scheme != httpsScheme {
			return errors.New("remote image embeddings require https")
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !IsLocalNetworkIP(ip) && !c.ImageAllowRemote {
			return errors.New("public image provider requires explicit image_allow_remote")
		}
	}

	allowKeyless := false
	if raw := strings.TrimSpace(c.BaseURL); raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("search.embedding.base_url is not a valid URL: %w", err)
		}
		if u.Hostname() == "" {
			return errors.New("search.embedding.base_url must include a hostname")
		}
		if u.User != nil {
			return errors.New("search.embedding.base_url must not include embedded credentials")
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return errors.New("search.embedding.base_url must not include a query or fragment")
		}
		switch u.Scheme {
		case httpsScheme:
		case "http":
			if ip := net.ParseIP(u.Hostname()); ip != nil {
				if !IsLocalNetworkIP(ip) {
					return fmt.Errorf("search.embedding.base_url uses insecure http for non-local host %q: use https", u.Host)
				}
			}
			// Keyless plaintext HTTP is permitted for local/private hosts and
			// hostnames (e.g. Docker Compose service names like http://ollama:11434/v1);
			// the dialer rejects any hostname that resolves to a public IP.
			allowKeyless = true
		default:
			return fmt.Errorf("search.embedding.base_url has unsupported scheme %q: must be http or https", u.Scheme)
		}
	}

	if provider == "cloudflare" && strings.TrimSpace(c.AccountID) == "" {
		return errors.New("search.embedding.account_id is required for cloudflare provider")
	}
	if !allowKeyless && strings.TrimSpace(c.APIKey) == "" && (!c.RecommendedSearch() || c.BaseURL != "" || provider == "cloudflare") {
		return fmt.Errorf("search.embedding.api_key is required for %s provider", provider)
	}
	return nil
}

// MeilisearchConf configures the connection to a Meilisearch instance when
// SearchConf.Driver is "meilisearch".
type MeilisearchConf struct {
	Host   string `yaml:"host"    conf:"default:http://localhost:7700"`
	APIKey string `yaml:"api_key"`
	// Index is the Meilisearch index uid entities are stored in.
	Index string `yaml:"index" conf:"default:homebox_entities"`
	// MaxHits caps how many matching entity IDs a single search retrieves
	// from Meilisearch before the database applies its own filters and
	// pagination.
	MaxHits int64 `yaml:"max_hits" conf:"default:1000"`
}

func (c MeilisearchConf) MarshalJSON() ([]byte, error) {
	type alias MeilisearchConf
	a := alias(c)
	if a.APIKey != "" {
		a.APIKey = redactedValue
	}
	return json.Marshal(a)
}

// Validate enforces secure transport for the Meilisearch connection. The API
// key is sent on every request, so a non-local endpoint reached over plaintext
// http would leak it on the wire. https is always allowed; http is permitted
// only for loopback and private addresses (see IsLocalNetworkIP). A literal IP host is checked here; a hostname (e.g. a
// Docker Compose service name) can only be checked once resolved, so the
// Meilisearch client enforces the same rule on every connection it dials.
func (c MeilisearchConf) Validate() error {
	if c.Host == "" {
		return errors.New("search.meilisearch.host must not be empty")
	}
	u, err := url.Parse(c.Host)
	if err != nil {
		return fmt.Errorf("search.meilisearch.host is not a valid URL: %w", err)
	}
	switch u.Scheme {
	case httpsScheme:
		return nil
	case "http":
		if u.Hostname() == "" {
			return errors.New("search.meilisearch.host must include a hostname")
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && !IsLocalNetworkIP(ip) {
			return fmt.Errorf("search.meilisearch.host uses insecure http for non-local host %q: use https", u.Host)
		}
		return nil
	default:
		return fmt.Errorf("search.meilisearch.host has unsupported scheme %q: must be http or https", u.Scheme)
	}
}

// IsLocalNetworkIP reports whether ip is a loopback address or a private
// address (RFC 1918 IPv4 or RFC 4193 IPv6 unique local), i.e. a destination
// plaintext http may be used for.
func IsLocalNetworkIP(ip net.IP) bool {
	return ip.IsLoopback() || ip.IsPrivate()
}

type Options struct {
	CurrencyConfig       string `yaml:"currencies"`
	Hostname             string `yaml:"hostname"`
	AllowRegistration    bool   `yaml:"disable_registration"    conf:"default:true"`
	AutoIncrementAssetID bool   `yaml:"auto_increment_asset_id" conf:"default:true"`
	GithubReleaseCheck   bool   `yaml:"check_github_release"    conf:"default:true"`
	AllowAnalytics       bool   `yaml:"allow_analytics"         conf:"default:false"`
	AllowLocalLogin      bool   `yaml:"allow_local_login"       conf:"default:true"`
	TrustProxy           bool   `yaml:"trust_proxy"             conf:"default:false"`
}

type Thumbnail struct {
	Enabled bool `yaml:"enabled" conf:"default:true"`
	Width   int  `yaml:"width"   conf:"default:500"`
	Height  int  `yaml:"height"  conf:"default:500"`
	// MaxPixels caps the decoded size (width * height) of a source image the
	// thumbnail worker will decode. Decoded memory scales with pixel count, not
	// file size, so a tiny compressed image can otherwise demand gigabytes.
	MaxPixels int `yaml:"max_pixels" conf:"default:120000000"`
}

type DebugConf struct {
	Enabled bool   `yaml:"enabled" conf:"default:false"`
	Port    string `yaml:"port"    conf:"default:4000"`
}

type WebConfig struct {
	Port    string `yaml:"port"     conf:"default:7745"`
	Host    string `yaml:"host"`
	AppBase string `yaml:"app_base" conf:"default:/"`
	// MaxUploadSize is the body cap (in MB) applied to ordinary upload
	// endpoints (attachments, item imports, etc.). Defaults to 10 MB.
	MaxUploadSize int64 `yaml:"max_file_upload" conf:"default:10"`
	// MaxImportSize is the body cap (in MB) for collection-restore uploads
	// (POST /v1/group/import). Set independently because a full collection
	// backup including attachments can be much larger than a single asset
	// upload. Defaults to 1 GB.
	MaxImportSize int64 `yaml:"max_import_size" conf:"default:1024"`
	// MaxParseMemory is the amount of memory used when parsing multipart form
	// the data that does not fit into this memory will spil to temp files.
	// Defaults to 64 MB.
	MaxParseMemory int64         `yaml:"max_parse_memory" conf:"default:64"`
	ReadTimeout    time.Duration `yaml:"read_timeout"     conf:"default:10s"`
	WriteTimeout   time.Duration `yaml:"write_timeout"    conf:"default:10s"`
	IdleTimeout    time.Duration `yaml:"idle_timeout"     conf:"default:30s"`
}

type LabelMakerConf struct {
	Width                 int64          `yaml:"width"                 conf:"default:526"`
	Height                int64          `yaml:"height"                conf:"default:200"`
	Padding               int64          `yaml:"padding"               conf:"default:32"`
	Margin                int64          `yaml:"margin"                conf:"default:32"`
	FontSize              float64        `yaml:"font_size"             conf:"default:32.0"`
	PrintCommand          *string        `yaml:"string"`
	AdditionalInformation *string        `yaml:"string"`
	DynamicLength         bool           `yaml:"bool"                  conf:"default:true"`
	LabelServiceUrl       *string        `yaml:"label_service_url"`
	LabelServiceTimeout   *time.Duration `yaml:"label_service_timeout"`
	RegularFontPath       *string        `yaml:"regular_font_path"`
	BoldFontPath          *string        `yaml:"bold_font_path"`
}

type OIDCConf struct {
	IssuerURL          string        `yaml:"issuer_url"`
	DiscoveryURL       string        `yaml:"discovery_url"`
	ClientID           string        `yaml:"client_id"`
	ClientSecret       string        `yaml:"client_secret"`
	Scope              string        `yaml:"scope"                conf:"default:openid profile email"`
	AllowedGroups      string        `yaml:"allowed_groups"`
	GroupClaim         string        `yaml:"group_claim"          conf:"default:groups"`
	EmailClaim         string        `yaml:"email_claim"          conf:"default:email"`
	NameClaim          string        `yaml:"name_claim"           conf:"default:name"`
	EmailVerifiedClaim string        `yaml:"email_verified_claim" conf:"default:email_verified"`
	ButtonText         string        `yaml:"button_text"          conf:"default:Sign in with OIDC"`
	StateExpiry        time.Duration `yaml:"state_expiry"         conf:"default:10m"`
	RequestTimeout     time.Duration `yaml:"request_timeout"      conf:"default:30s"`
	Enabled            bool          `yaml:"enabled"              conf:"default:false"`
	AutoRedirect       bool          `yaml:"auto_redirect"        conf:"default:false"`
	VerifyEmail        bool          `yaml:"verify_email"         conf:"default:false"`
	// AutoLinkVerifiedEmail lets a first-time OIDC login attach to an existing
	// account with the same email, instead of refusing the login. It only applies
	// when the provider marks the email as verified and the account has no OIDC
	// identity linked yet. Off by default: whoever controls an email claim at the
	// provider would otherwise get that Homebox account. Users can always link
	// explicitly from their profile instead.
	AutoLinkVerifiedEmail bool `yaml:"auto_link_verified_email" conf:"default:false"`
}

func (c OIDCConf) MarshalJSON() ([]byte, error) {
	type alias OIDCConf
	a := alias(c)
	if a.ClientSecret != "" {
		a.ClientSecret = redactedValue
	}
	return json.Marshal(a)
}

type BarcodeAPIConf struct {
	TokenBarcodespider   string `yaml:"token_barcodespider"`
	TokenDiscogs         string `yaml:"token_discogs"`
	OpenFoodFactsContact string `yaml:"openfoodfacts_contact"`
}

func (c BarcodeAPIConf) MarshalJSON() ([]byte, error) {
	type alias BarcodeAPIConf
	a := alias(c)
	if a.TokenBarcodespider != "" {
		a.TokenBarcodespider = redactedValue
	}
	if a.TokenDiscogs != "" {
		a.TokenDiscogs = redactedValue
	}
	return json.Marshal(a)
}

type AuthConfig struct {
	RateLimit AuthRateLimit `yaml:"rate_limit"`
	// APIKeyPepper is a server-side secret HMAC-keyed into stored API key hashes.
	// Holding it outside the database means a DB-only leak yields no usable hashes.
	// Must stay stable across restarts — rotating it invalidates every issued key.
	// Generate with `openssl rand -base64 48`.
	APIKeyPepper string `yaml:"api_key_pepper" conf:"mask"`
	// WorkloadIdentity configures workload identity federation: exchanging a
	// token from an external OIDC issuer (CI jobs, Kubernetes service
	// accounts, other identity providers) for a short-lived Homebox token.
	WorkloadIdentity WorkloadIdentityConf `yaml:"workload_identity"`
	// Passkeys configures WebAuthn / passkey authentication.
	Passkeys PasskeysConf `yaml:"passkeys"`
}

// PasskeysConf configures WebAuthn / passkey authentication. RP ID and allowed
// origins are never derived from untrusted request headers; they come from
// explicit fields here or fall back to Options.Hostname.
type PasskeysConf struct {
	Enabled       bool          `yaml:"enabled"         conf:"default:true"`
	RPDisplayName string        `yaml:"rp_display_name" conf:"default:Homebox"`
	RPID          string        `yaml:"rp_id"           conf:"env:AUTH_PASSKEYS_RP_ID"`
	RPOrigins     []string      `yaml:"rp_origins"`
	ChallengeTTL  time.Duration `yaml:"challenge_ttl"   conf:"default:5m"`
}

// Validate checks explicit PasskeysConf values. Resolved values (including
// Options.Hostname fallbacks) are checked separately by ResolveRP.
func (c *PasskeysConf) Validate() error {
	if c.ChallengeTTL <= 0 {
		return errors.New("auth.passkeys.challenge_ttl must be positive")
	}
	if strings.TrimSpace(c.RPDisplayName) == "" {
		c.RPDisplayName = "Homebox"
	}
	if rawID := strings.TrimSpace(c.RPID); rawID != "" {
		if err := validateRPID(rawID); err != nil {
			return fmt.Errorf("auth.passkeys.rp_id: %w", err)
		}
		c.RPID = strings.ToLower(rawID)
	}
	cleaned := make([]string, 0, len(c.RPOrigins))
	for _, raw := range c.RPOrigins {
		origin := strings.TrimSpace(raw)
		if origin == "" {
			continue
		}
		norm, err := validatePasskeyOrigin(origin)
		if err != nil {
			return fmt.Errorf("auth.passkeys.rp_origins: %w", err)
		}
		cleaned = append(cleaned, norm)
	}
	c.RPOrigins = cleaned
	return nil
}

// ResolveRP returns the validated relying party ID, display name, and allowed
// origins derived solely from server configuration. ok is false when neither
// RPID nor Options.Hostname is configured (or when the derived values fail
// validation), allowing the server to boot cleanly with passkeys uninitialized.
func (c PasskeysConf) ResolveRP(options Options) (id, displayName string, origins []string, ok bool) {
	displayName = strings.TrimSpace(c.RPDisplayName)
	if displayName == "" {
		displayName = "Homebox"
	}

	rawHostname := strings.TrimSpace(options.Hostname)
	var hostnameOrigin string
	var hostnameHost string
	if rawHostname != "" {
		candidate := strings.TrimRight(rawHostname, "/")
		if !strings.Contains(candidate, "://") {
			candidate = httpsScheme + "://" + candidate
		}
		if u, err := url.Parse(candidate); err == nil && u.Hostname() != "" {
			hostnameHost = strings.ToLower(u.Hostname())
			hostnameOrigin = candidate
		}
	}

	id = strings.ToLower(strings.TrimSpace(c.RPID))
	if id == "" {
		id = hostnameHost
	}
	if id == "" || validateRPID(id) != nil {
		return "", displayName, nil, false
	}

	switch {
	case len(c.RPOrigins) > 0:
		for _, o := range c.RPOrigins {
			norm, err := validatePasskeyOrigin(o)
			if err != nil {
				return "", displayName, nil, false
			}
			origins = append(origins, norm)
		}
	case hostnameOrigin != "":
		norm, err := validatePasskeyOrigin(hostnameOrigin)
		if err != nil {
			return "", displayName, nil, false
		}
		origins = []string{norm}
	default:
		norm, err := validatePasskeyOrigin(httpsScheme + "://" + formatOriginHost(id))
		if err != nil {
			return "", displayName, nil, false
		}
		origins = []string{norm}
	}

	if len(origins) == 0 {
		return "", displayName, nil, false
	}
	return id, displayName, origins, true
}

func formatOriginHost(host string) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		return "[" + host + "]"
	}
	return host
}

func validateRPID(raw string) error {
	if strings.ContainsAny(raw, "/?#@\\") || strings.Contains(raw, "://") {
		return fmt.Errorf("must be a bare hostname without scheme, path, query, or fragment, got %q", raw)
	}
	// Reject host:port (unless bare IPv6 literal without port).
	if strings.Count(raw, ":") == 1 {
		return fmt.Errorf("must not include a port, got %q", raw)
	}
	u, err := url.Parse(httpsScheme + "://" + formatOriginHost(raw))
	if err != nil || u.Hostname() == "" || u.Port() != "" || u.Path != "" || u.User != nil {
		return fmt.Errorf("invalid hostname %q", raw)
	}
	return nil
}

func validatePasskeyOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return "", fmt.Errorf("invalid origin URL %q", raw)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("origin %q must not include userinfo, path, query, or fragment", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	hostname := strings.ToLower(u.Hostname())
	isLocalhost := hostname == "localhost" || hostname == "127.0.0.1" || hostname == "::1"
	if scheme != httpsScheme && (scheme != "http" || !isLocalhost) {
		return "", fmt.Errorf("origin %q must use https (or http only for localhost/127.0.0.1/::1)", raw)
	}
	port := u.Port()
	if (scheme == httpsScheme && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	var host string
	if port != "" {
		host = net.JoinHostPort(hostname, port)
	} else {
		host = formatOriginHost(hostname)
	}
	return scheme + "://" + host, nil
}

// WorkloadIdentityConf controls workload identity federation. The feature is
// off until at least one issuer is allowed. Only issuers listed here can be
// used in a federated credential, so users cannot make the server fetch
// discovery documents or keys from arbitrary URLs.
type WorkloadIdentityConf struct {
	// AllowedIssuers are the OIDC issuer URLs (exactly as they appear in the
	// tokens' "iss" claim) that federated credentials may trust, separated by
	// semicolons, e.g. https://token.actions.githubusercontent.com.
	AllowedIssuers []string `yaml:"allowed_issuers"`
	// TokenTTL is the longest lifetime of an exchanged token. The token never
	// outlives the external token it was exchanged for.
	TokenTTL time.Duration `yaml:"token_ttl" conf:"default:1h"`
}

// Enabled reports whether any issuer is allowed.
func (c WorkloadIdentityConf) Enabled() bool {
	return len(c.AllowedIssuers) > 0
}

// IsAllowedIssuer reports whether issuer is in the allow list. Issuers are
// compared exactly, as the "iss" claim must be.
func (c WorkloadIdentityConf) IsAllowedIssuer(issuer string) bool {
	return slices.Contains(c.AllowedIssuers, issuer)
}

// Validate checks each allowed issuer is an absolute URL. https is required,
// except for loopback and private addresses (see IsLocalNetworkIP), since the
// signing keys are fetched from the issuer and must not be open to tampering.
func (c *WorkloadIdentityConf) Validate() error {
	cleaned := make([]string, 0, len(c.AllowedIssuers))
	for _, raw := range c.AllowedIssuers {
		issuer := strings.TrimSpace(raw)
		if issuer == "" {
			continue
		}
		u, err := url.Parse(issuer)
		if err != nil || u.Hostname() == "" {
			return fmt.Errorf("auth.workload_identity.allowed_issuers: %q is not an absolute URL", issuer)
		}
		switch u.Scheme {
		case httpsScheme:
		case "http":
			if ip := net.ParseIP(u.Hostname()); ip == nil || !IsLocalNetworkIP(ip) {
				return fmt.Errorf("auth.workload_identity.allowed_issuers: %q uses insecure http for a non-local host: use https", issuer)
			}
		default:
			return fmt.Errorf("auth.workload_identity.allowed_issuers: %q has unsupported scheme %q", issuer, u.Scheme)
		}
		if u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("auth.workload_identity.allowed_issuers: %q must not have a query or fragment", issuer)
		}
		cleaned = append(cleaned, issuer)
	}
	if c.TokenTTL <= 0 {
		return errors.New("auth.workload_identity.token_ttl must be positive")
	}
	c.AllowedIssuers = cleaned
	return nil
}

func (c AuthConfig) MarshalJSON() ([]byte, error) {
	type alias AuthConfig
	a := alias(c)
	if a.APIKeyPepper != "" {
		a.APIKeyPepper = redactedValue
	}
	return json.Marshal(a)
}

type AuthRateLimit struct {
	Enabled     bool          `yaml:"enabled"      conf:"default:true"`
	Window      time.Duration `yaml:"window"       conf:"default:1m"`
	MaxAttempts int           `yaml:"max_attempts" conf:"default:5"`
	BaseBackoff time.Duration `yaml:"base_backoff" conf:"default:10s"`
	MaxBackoff  time.Duration `yaml:"max_backoff"  conf:"default:5m"`
}

// loadEnvFiles sets <prefix>_<NAME> from the contents of the file named by <prefix>_<NAME>_FILE,
// so secrets can be supplied as files (Docker/Kubernetes secrets, systemd credentials) instead of
// plain environment variables. The _FILE variant takes precedence, and trailing newlines are trimmed.
func loadEnvFiles(prefix string) error {
	for _, kv := range os.Environ() {
		key, path, _ := strings.Cut(kv, "=")
		name, ok := strings.CutSuffix(key, "_FILE")
		if !ok || !strings.HasPrefix(name, prefix+"_") {
			continue
		}

		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("reading %s: %w", key, err)
		}

		if err := os.Setenv(name, strings.TrimRight(string(data), "\r\n")); err != nil {
			return fmt.Errorf("setting %s from %s: %w", name, key, err)
		}
	}

	return nil
}

// New parses the CLI/Config file and returns a Config struct. If the file argument is an empty string, the
// file is not read. If the file is not empty, the file is read and the Config struct is returned.
func New(buildstr string, description string) (*Config, error) {
	var cfg Config
	const prefix = "HBOX"

	cfg.Version = conf.Version{
		Build: buildstr,
		Desc:  description,
	}

	if err := loadEnvFiles(prefix); err != nil {
		return &cfg, fmt.Errorf("loading config from files: %w", err)
	}

	help, err := conf.Parse(prefix, &cfg)
	if err != nil {
		if errors.Is(err, conf.ErrHelpWanted) {
			fmt.Println(help)
			os.Exit(0)
		}
		return &cfg, fmt.Errorf("parsing config: %w", err)
	}

	// conf's automatic casing combines adjacent acronyms (AIAPI). Keep the
	// previously accepted spelling as a fallback for existing deployments.
	// An explicit canonical value, including an empty one, always wins.
	if _, configured := os.LookupEnv(prefix + "_SEARCH_EMBEDDING_WORKERS_AI_API_KEY"); !configured && cfg.Search.Embedding.WorkersAIAPIKey == "" {
		cfg.Search.Embedding.WorkersAIAPIKey = os.Getenv(prefix + "_SEARCH_EMBEDDING_WORKERS_AIAPI_KEY")
	}

	// Only enforce search driver transport rules when that driver is selected;
	// unused defaults are otherwise irrelevant.
	switch strings.ToLower(strings.TrimSpace(cfg.Search.Driver)) {
	case "meilisearch":
		if err := cfg.Search.Meilisearch.Validate(); err != nil {
			return &cfg, fmt.Errorf("invalid meilisearch config: %w", err)
		}
	case "embedding":
		if err := cfg.Search.Embedding.Validate(); err != nil {
			return &cfg, fmt.Errorf("invalid embedding config: %w", err)
		}
	}

	if err := cfg.Auth.WorkloadIdentity.Validate(); err != nil {
		return &cfg, fmt.Errorf("invalid workload identity config: %w", err)
	}

	if err := cfg.Auth.Passkeys.Validate(); err != nil {
		return &cfg, fmt.Errorf("invalid passkeys config: %w", err)
	}

	if err := cfg.MCP.Validate(); err != nil {
		return &cfg, fmt.Errorf("invalid mcp config: %w", err)
	}

	cfg.Web.AppBase, err = normalizePath(cfg.Web.AppBase)
	if err != nil {
		return &cfg, err
	}

	return &cfg, nil
}

var validPathRe = regexp.MustCompile(`^[a-zA-Z0-9/\-_.]+$`)

// normalizePath ensures the path always has a leading and trailing slash,
// so it can safely be used as a URL path prefix.
// Only allows alphanumeric characters, hyphens, underscores, dots, and slashes.
func normalizePath(p string) (string, error) {
	if p == "" {
		return "/", nil
	}
	if !validPathRe.MatchString(p) {
		return "", fmt.Errorf("HBOX_WEB_APP_BASE contains invalid characters (%q); only a-z, 0-9, /, -, _, . are allowed", p)
	}
	if strings.Contains(p, "//") {
		return "", fmt.Errorf("HBOX_WEB_APP_BASE must not contain %q (%q)", "//", p)
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p, nil
}

// JoinAppBase appends the app base path to an origin (scheme://host) so links
// point into the app when it runs under a sub-path. An empty origin stays empty.
func JoinAppBase(origin, base string) string {
	if origin == "" {
		return ""
	}
	return strings.TrimSuffix(origin, "/") + strings.TrimSuffix(base, "/")
}

// Print prints the configuration to stdout as an indented JSON document.
// Sensitive fields (secrets, tokens, passwords, embedded URL credentials) are
// redacted via each sub-struct's MarshalJSON. Useful for debugging operator
// configuration without leaking credentials to logs.
func (c *Config) Print() {
	res, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		panic(err)
	}

	fmt.Println(string(res))
}
