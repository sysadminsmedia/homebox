package mcp

import (
	"context"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/oauth"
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

func TestOAuthToolScopes(t *testing.T) {
	active := tools.ActiveTools(&tools.Env{})
	names := func(scopes ...string) map[string]bool {
		out := make(map[string]bool)
		for _, tool := range oauthTools(active, scopes) {
			out[tool.Name] = true
		}
		return out
	}

	read := names(oauth.ScopeInventoryRead)
	assert.True(t, read["items_list"])
	assert.False(t, read["items_create"])
	assert.False(t, read["users_self_get"])
	assert.False(t, read["users_self_delete"])

	write := names(oauth.ScopeInventoryWrite)
	assert.True(t, write["items_list"])
	assert.True(t, write["items_create"])
	assert.False(t, write["items_delete"])

	inventoryDelete := names(oauth.ScopeInventoryDelete)
	assert.True(t, inventoryDelete["items_list"])
	assert.True(t, inventoryDelete["items_create"])
	assert.True(t, inventoryDelete["items_delete"])
	assert.False(t, inventoryDelete["group_delete"])

	account := names(oauth.ScopeAccountWrite)
	assert.True(t, account["users_self_get"])
	assert.True(t, account["users_self_update"])
	assert.True(t, account["users_change_password"])
	assert.False(t, account["users_self_delete"])
	assert.False(t, account["items_list"])

	groups := names(oauth.ScopeGroupsDelete)
	assert.True(t, groups["group_get"])
	assert.True(t, groups["group_update"])
	assert.True(t, groups["group_delete"])
	assert.False(t, groups["users_self_delete"])

	notifiers := names(oauth.ScopeNotifiersDelete)
	assert.True(t, notifiers["notifiers_list"])
	assert.True(t, notifiers["notifiers_create"])
	assert.True(t, notifiers["notifiers_delete"])
	assert.False(t, notifiers["users_self_delete"])

	allDelegated := names(oauth.SupportedScopes()...)
	assert.False(t, allDelegated["users_self_delete"])

	for _, tool := range active {
		required := requiredOAuthScope(tool)
		if tool.Name == "users_self_delete" {
			assert.Empty(t, required)
			continue
		}
		assert.NotEmpty(t, required, tool.Name)
	}
}

func TestToolHandlerEnforcesOAuthScope(t *testing.T) {
	called := false
	accountDelete := toolHandler(nil, tools.ToolDef{
		Name:        "users_self_delete",
		Write:       true,
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			called = true
			return map[string]any{"deleted": true}, nil
		},
	})
	ctx := oauth.WithGrantScopes(context.Background(), []string{oauth.ScopeAccountWrite})
	res, err := accountDelete(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.False(t, called)

	inventoryRead := toolHandler(nil, tools.ToolDef{
		Name:        "items_list",
		InputSchema: map[string]any{"type": testSchemaTypeObject},
		Handler: func(context.Context, map[string]any) (any, error) {
			called = true
			return map[string]any{"items": []any{}}, nil
		},
	})
	called = false
	res, err = inventoryRead(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.True(t, res.IsError)
	assert.False(t, called)

	ctx = oauth.WithGrantScopes(context.Background(), []string{oauth.ScopeInventoryRead})
	res, err = inventoryRead(ctx, &sdkmcp.CallToolRequest{Params: &sdkmcp.CallToolParamsRaw{}})
	require.NoError(t, err)
	assert.False(t, res.IsError)
	assert.True(t, called)
}
