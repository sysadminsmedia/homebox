package mcp

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

// argSchema is a tool's input schema, resolved once and reused across requests.
type argSchema struct {
	resolved *jsonschema.Resolved
	// nullable lists the properties where an explicit null means something
	// ("clear this"). For every other property null is the same as absent.
	nullable map[string]bool
}

var argSchemas sync.Map // tool name -> *argSchema

func schemaFor(tool tools.ToolDef) (*argSchema, error) {
	if cached, ok := argSchemas.Load(tool.Name); ok {
		return cached.(*argSchema), nil
	}
	raw, err := json.Marshal(tool.InputSchema)
	if err != nil {
		return nil, err
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return nil, err
	}
	out := &argSchema{resolved: resolved, nullable: map[string]bool{}}
	for name, prop := range schema.Properties {
		if slices.Contains(prop.Types, "null") {
			out.nullable[name] = true
		}
	}
	argSchemas.Store(tool.Name, out)
	return out, nil
}

// parseArguments decodes raw tool arguments and validates them against the
// tool's input schema.
func parseArguments(tool tools.ToolDef, raw json.RawMessage) (map[string]any, error) {
	args := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
	}
	if args == nil {
		args = map[string]any{}
	}

	schema, err := schemaFor(tool)
	if err != nil {
		return nil, fmt.Errorf("unusable input schema: %w", err)
	}
	for name, value := range args {
		if value == nil && !schema.nullable[name] {
			delete(args, name)
		}
	}
	if err := schema.resolved.Validate(args); err != nil {
		return nil, err
	}
	return args, nil
}
