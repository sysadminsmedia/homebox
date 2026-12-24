package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// SafeIDRe matches a plain Homebox resource ID (UUID or asset ID like "000-001").
var SafeIDRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

type originKey struct{}

// WithOrigin records the external origin (scheme://host) of the request being
// served, used to build absolute links when no public URL is configured.
func WithOrigin(ctx context.Context, origin string) context.Context {
	return context.WithValue(ctx, originKey{}, origin)
}

func originFrom(ctx context.Context) string {
	origin, _ := ctx.Value(originKey{}).(string)
	return origin
}

// ValidateSafeID rejects malformed or path-injection IDs.
func ValidateSafeID(name, id string) error {
	if id == "" || !SafeIDRe.MatchString(id) {
		return fmt.Errorf("%s must be a plain Homebox ID (letters, digits, '-'), with no path separators", name)
	}
	return nil
}

// BinaryContent represents a binary payload exposed as native MCP content.
type BinaryContent struct {
	Data     []byte
	MimeType string
	URI      string
}

// ToolContentResult carries a JSON value alongside binary MCP content blocks.
// When TextSummary is non-empty, it is used for the MCP text content block
// instead of JSON-marshaling Value (keeping large payloads like thumbnails out
// of LLM text context while still exposing Value in structuredContent).
type ToolContentResult struct {
	Value       any
	TextSummary string
	Binaries    []BinaryContent
}

// StructuredError carries a machine-readable error code and optional retry/detail
// metadata so MCP clients can branch programmatically on failures.
type StructuredError struct {
	Code              string         `json:"code"`
	Message           string         `json:"error"`
	RetryAfterSeconds int            `json:"retryAfterSeconds,omitempty"`
	Details           map[string]any `json:"details,omitempty"`
}

func (e *StructuredError) Error() string {
	return e.Message
}

func NewStructuredError(code, msg string, details ...map[string]any) *StructuredError {
	se := &StructuredError{Code: code, Message: msg}
	if len(details) > 0 && details[0] != nil {
		se.Details = details[0]
	}
	return se
}

// ToolAnnotations mirrors MCP 2025-06-18 tool annotation hints.
type ToolAnnotations struct {
	ReadOnly    bool
	Destructive bool
	Idempotent  bool
	OpenWorld   bool
}

// Config holds runtime settings needed by tool handlers.
type Config struct {
	Readonly                 bool
	AppsEnabled              bool
	WebURL                   string
	AppBase                  string
	LabelBrandingText        string
	MaxBulkActionItems       int
	MaxUploadBytes           int64
	MaxInlineAttachmentBytes int64
	CodemodeTimeoutSeconds   int
	CodemodeMaxCalls         int
	CodemodeMaxLogBytes      int
	CodemodeMaxResultBytes   int
	AllowRegistration        bool
	AllowLocalLogin          bool
	Demo                     bool
	NotifierConfig           *config.NotifierConf
	// RegisterAttempt and NotifierTestAttempt apply the REST API's per-client
	// rate limits, returning an error once a limit is reached. Both may be nil.
	RegisterAttempt     func(ctx context.Context) error
	NotifierTestAttempt func(ctx context.Context) error
	// ToolAttempt optionally enforces a per-user/IP rate limit for MCP tool
	// calls. When throttled it returns a non-nil err and suggested retry delay.
	ToolAttempt func(ctx context.Context, toolName string, write bool) (time.Duration, error)
}

// ToolUIMeta describes MCP Apps (io.modelcontextprotocol/ui) metadata for a tool.
type ToolUIMeta struct {
	ResourceURI string
	Visibility  []string
}

// IsAppOnly reports whether this tool is intended only for MCP App UIs (hidden from the model).
func (u *ToolUIMeta) IsAppOnly() bool {
	if u == nil || len(u.Visibility) == 0 {
		return false
	}
	for _, v := range u.Visibility {
		if v == "model" {
			return false
		}
	}
	return true
}

// Env holds the shared Homebox services and repositories passed to tool handlers.
const (
	keyDescription                       = "description"
	keyParentID                          = "parentId"
	keyTagIDs                            = "tagIds"
	keyLocationID                        = "locationId"
	keyEntityTypeID                      = "entityTypeId"
	keyItemID                            = "itemId"
	keyIfUpdatedAt                       = "ifUpdatedAt"
	keyDryRun                            = "dryRun"
	keyIncludeArchived                   = "includeArchived"
	keyIsLocation                        = "isLocation"
	keyItems                             = "items"
	keyCount                             = "count"
	keyInsured                           = "insured"
	keyArchived                          = "archived"
	keyLifetimeWarranty                  = "lifetimeWarranty"
	keyEstimatedMarketValue              = "estimatedMarketValue"
	keyEstimatedMarketValueDate          = "estimatedMarketValueDate"
	keyEstimatedMarketValueJustification = "estimatedMarketValueJustification"
	keyTotal                             = "total"
	keyQuantity                          = "quantity"
	keySerialNumber                      = "serialNumber"
	keyManufacturer                      = "manufacturer"
	keyPurchasePrice                     = "purchasePrice"
	keyPurchaseFrom                      = "purchaseFrom"
	keyPurchaseDate                      = "purchaseDate"
	keyNotes                             = "notes"
	keyWarrantyDetails                   = "warrantyDetails"
	keyWarrantyExpires                   = "warrantyExpires"
	keyUpdatedAt                         = "updatedAt"
	labelNone                            = "(none)"
	schemaTypeArray                      = "array"
	schemaTypeObject                     = "object"
	schemaTypeString                     = "string"
	schemaKeyProperties                  = "properties"
	attTypeAttachment                    = "attachment"
	fieldTypeBoolean                     = "boolean"
	fieldTypeNumber                      = "number"
	errCodeConflict                      = "conflict"
	errCodeError                         = "error"
	errCodeValidation                    = "validation_error"
	errCodeNotFound                      = "not_found"
	resUpdated                           = "updated"
	resDeleted                           = "deleted"
)

type Env struct {
	Services *services.AllServices
	Repos    *repo.AllRepos
	Config   Config
}

// ToolDef defines a single MCP tool with its JSON Schema and direct handler.
type ToolDef struct {
	Name         string
	Description  string
	Write        bool
	Annotations  *ToolAnnotations
	InputSchema  map[string]any
	OutputSchema map[string]any
	UI           *ToolUIMeta
	Handler      func(ctx context.Context, args map[string]any) (any, error)
}

func schemaObj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":              schemaTypeObject,
		schemaKeyProperties: props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func propStr(desc string) map[string]any {
	p := map[string]any{"type": schemaTypeString}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propSafeID(desc string) map[string]any {
	p := map[string]any{
		"type":      schemaTypeString,
		"minLength": 1,
		"pattern":   `^[A-Za-z0-9-]+$`,
	}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

// propNullableID is an ID property where an explicit null clears the value.
func propNullableID(desc string) map[string]any {
	p := propSafeID(desc)
	p["type"] = []string{schemaTypeString, "null"}
	return p
}

// isNull reports whether key was supplied as an explicit null.
func isNull(args map[string]any, key string) bool {
	v, ok := args[key]
	return ok && v == nil
}

func propNum(desc string) map[string]any {
	p := map[string]any{"type": fieldTypeNumber}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propInt(desc string, minVal, maxVal *int) map[string]any {
	p := map[string]any{"type": "integer"}
	if desc != "" {
		p[keyDescription] = desc
	}
	if minVal != nil {
		p["minimum"] = *minVal
	}
	if maxVal != nil {
		p["maximum"] = *maxVal
	}
	return p
}

func propBool(desc string) map[string]any {
	p := map[string]any{"type": fieldTypeBoolean}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propNullableNum(desc string) map[string]any {
	p := map[string]any{"type": []string{fieldTypeNumber, "null"}}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propNullableStr(desc string) map[string]any {
	p := map[string]any{"type": []string{schemaTypeString, "null"}}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propNullableBool(desc string) map[string]any {
	p := map[string]any{"type": []string{fieldTypeBoolean, "null"}}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propEnum(desc string, values ...string) map[string]any {
	p := map[string]any{"type": schemaTypeString, "enum": values}
	if desc != "" {
		p[keyDescription] = desc
	}
	return p
}

func propStrArray(desc string, maxItems int) map[string]any {
	p := map[string]any{
		"type":   schemaTypeArray,
		keyItems: map[string]any{"type": schemaTypeString},
	}
	if desc != "" {
		p[keyDescription] = desc
	}
	if maxItems > 0 {
		p["maxItems"] = maxItems
	}
	return p
}

func intPtr(v int) *int { return &v }

func getString(args map[string]any, key string) (string, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func getBool(args map[string]any, key string) (bool, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return false, false
	}
	b, ok := v.(bool)
	return b, ok
}

func getBoolPtr(args map[string]any, key string) *bool {
	b, ok := getBool(args, key)
	if !ok {
		return nil
	}
	return &b
}

func getInt(args map[string]any, key string) (int, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case json.Number:
		i, err := n.Int64()
		if err == nil {
			return int(i), true
		}
	}
	return 0, false
}

func getFloat(args map[string]any, key string) (float64, bool) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false
	}
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err == nil {
			return f, true
		}
	}
	return 0, false
}

func getStringSlice(args map[string]any, key string) []string {
	v, ok := args[key]
	if !ok || v == nil {
		return nil
	}
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, elem := range arr {
			if s, ok := elem.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func requireUUID(args map[string]any, key string) (uuid.UUID, error) {
	s, ok := getString(args, key)
	if !ok || s == "" {
		return uuid.Nil, fmt.Errorf("%s is required", key)
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%s must be a valid UUID: %w", key, err)
	}
	return id, nil
}

func parseUUIDSlice(args map[string]any, key string) ([]uuid.UUID, error) {
	raw := getStringSlice(args, key)
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]uuid.UUID, 0, len(raw))
	for _, s := range raw {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("%s contains invalid UUID %q: %w", key, s, err)
		}
		out = append(out, id)
	}
	return out, nil
}

func decodeInto(args map[string]any, dst any) error {
	b, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

// decodeValid decodes args over dst and applies its `validate` struct tags, as
// the REST adapters do for request bodies.
func decodeValid(args map[string]any, dst any) error {
	if err := decodeInto(args, dst); err != nil {
		return err
	}
	return validate.Check(dst)
}
