package mcp

import (
	"context"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
)

const testSchemaTypeObject = "object"

// The SDK runs handlers in its own goroutines, so an unrecovered panic would
// take down the whole server.
func TestToolHandlerRecoversPanics(t *testing.T) {
	handler := toolHandler(nil, tools.ToolDef{
		Name:        "test_panics",
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			panic("secret internal detail")
		},
	})
	res, err := handler(context.Background(), &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	require.True(t, res.IsError)
	text := res.Content[0].(*sdkmcp.TextContent).Text
	assert.Contains(t, text, "internal error")
	assert.NotContains(t, text, "secret")
}

// Every tool's schema must resolve, or the tool would reject all calls.
func TestAllToolSchemasResolve(t *testing.T) {
	for _, tool := range tools.AllTools(&tools.Env{}) {
		_, err := schemaFor(tool)
		assert.NoError(t, err, tool.Name)
	}
}
