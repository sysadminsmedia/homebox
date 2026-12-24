package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// SafeIDRe matches a plain Homebox resource ID (UUID or asset ID like "000-001").
var SafeIDRe = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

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
type ToolContentResult struct {
	Value    any
	Binaries []BinaryContent
}

// Config holds runtime settings needed by tool handlers.
type Config struct {
	Readonly           bool
	WebURL             string
	AppBase            string
	LabelBrandingText  string
	MaxBulkActionItems int
	AllowRegistration  bool
	NotifierConfig     *config.NotifierConf
}

// Env holds the shared Homebox services and repositories passed to tool handlers.
type Env struct {
	Services *services.AllServices
	Repos    *repo.AllRepos
	Config   Config
}

// ToolDef defines a single MCP tool with its JSON Schema and direct handler.
type ToolDef struct {
	Name        string
	Description string
	Write       bool
	InputSchema map[string]any
	Handler     func(ctx context.Context, args map[string]any) (any, error)
}

func schemaObj(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{
		"type":       "object",
		"properties": props,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func propStr(desc string) map[string]any {
	p := map[string]any{"type": "string"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propSafeID(desc string) map[string]any {
	p := map[string]any{
		"type":      "string",
		"minLength": 1,
		"pattern":   `^[A-Za-z0-9-]+$`,
	}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propNum(desc string) map[string]any {
	p := map[string]any{"type": "number"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propInt(desc string, minVal, maxVal *int) map[string]any {
	p := map[string]any{"type": "integer"}
	if desc != "" {
		p["description"] = desc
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
	p := map[string]any{"type": "boolean"}
	if desc != "" {
		p["description"] = desc
	}
	return p
}

func propStrArray(desc string, maxItems int) map[string]any {
	p := map[string]any{
		"type":  "array",
		"items": map[string]any{"type": "string"},
	}
	if desc != "" {
		p["description"] = desc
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

func getStringPtr(args map[string]any, key string) *string {
	s, ok := getString(args, key)
	if !ok {
		return nil
	}
	return &s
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

func getFloatPtr(args map[string]any, key string) *float64 {
	f, ok := getFloat(args, key)
	if !ok {
		return nil
	}
	return &f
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

func optionalUUID(args map[string]any, key string) (*uuid.UUID, error) {
	v, exists := args[key]
	if !exists || v == nil {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("%s must be a string", key)
	}
	if s == "" {
		return nil, nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("%s must be a valid UUID: %w", key, err)
	}
	return &id, nil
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
