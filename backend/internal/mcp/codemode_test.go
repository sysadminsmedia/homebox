package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/tools"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

type testCtxKey struct{}

func testEmptyObjectSchema() map[string]any {
	return map[string]any{"type": testSchemaTypeObject}
}

func syntheticTools(writeCalled *int) []tools.ToolDef {
	type sampleItem struct {
		ID           string `json:"id"`
		AssetID      string `json:"assetId"`
		PurchaseCost int    `json:"purchaseCost"`
	}
	return []tools.ToolDef{
		{
			Name:        "fake_list_items",
			Description: "List synthetic items.",
			Write:       false,
			InputSchema: map[string]any{
				"type": testSchemaTypeObject,
				"properties": map[string]any{
					"prefix": map[string]any{"type": "string"},
				},
			},
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				tenant, _ := ctx.Value(testCtxKey{}).(string)
				prefix, _ := args["prefix"].(string)
				return []sampleItem{
					{ID: "1", AssetID: prefix + "001", PurchaseCost: 10},
					{ID: "2", AssetID: prefix + tenant, PurchaseCost: 25},
				}, nil
			},
		},
		{
			Name:        "fake_create_item",
			Description: "Create a synthetic item.",
			Write:       true,
			InputSchema: map[string]any{
				"type": testSchemaTypeObject,
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
				},
				"required": []string{"name"},
			},
			Handler: func(_ context.Context, args map[string]any) (any, error) {
				if writeCalled != nil {
					*writeCalled++
				}
				return map[string]any{"created": true, "name": args["name"]}, nil
			},
		},
		{
			Name:        "fake_app_only",
			Description: "Hidden from models.",
			Write:       false,
			UI:          &tools.ToolUIMeta{Visibility: []string{"app"}},
			InputSchema: testEmptyObjectSchema(),
			Handler: func(_ context.Context, _ map[string]any) (any, error) {
				return map[string]any{"secret": true}, nil
			},
		},
		{
			Name:        "fake_binary",
			Description: "Returns binary content.",
			Write:       false,
			InputSchema: testEmptyObjectSchema(),
			Handler: func(_ context.Context, _ map[string]any) (any, error) {
				return tools.BinaryContent{
					Data:     []byte{1, 2, 3, 4},
					MimeType: "image/png",
					URI:      "homebox://qr/1",
				}, nil
			},
		},
		{
			Name:        "fake_content_result",
			Description: "Returns ToolContentResult.",
			Write:       false,
			InputSchema: testEmptyObjectSchema(),
			Handler: func(_ context.Context, _ map[string]any) (any, error) {
				return tools.ToolContentResult{
					TextSummary: "summary",
					Value:       map[string]any{"count": 42},
				}, nil
			},
		},
		{
			Name:        "fake_panics",
			Description: "Panics intentionally.",
			Write:       false,
			InputSchema: testEmptyObjectSchema(),
			Handler: func(_ context.Context, _ map[string]any) (any, error) {
				panic("boom secret detail")
			},
		},
		{
			Name:        codemodeReadToolName,
			Description: "Should be excluded to prevent recursion.",
			Write:       false,
			InputSchema: testEmptyObjectSchema(),
			Handler:     func(_ context.Context, _ map[string]any) (any, error) { return nil, nil },
		},
	}
}

func TestCodemodeReadExposesOnlyReadNonAppNonRecursiveTools(t *testing.T) {
	writeCalls := 0
	reg := buildCodemodeRegistry(syntheticTools(&writeCalls), false)
	names := reg.names()

	assert.Contains(t, names, "fake_list_items")
	assert.Contains(t, names, "fake_binary")
	assert.NotContains(t, names, "fake_create_item")
	assert.NotContains(t, names, "fake_app_only")
	assert.NotContains(t, names, codemodeReadToolName)
	assert.NotContains(t, names, codemodeWriteToolName)
}

func TestCodemodeWriteIncludesReadAndWriteTools(t *testing.T) {
	writeCalls := 0
	reg := buildCodemodeRegistry(syntheticTools(&writeCalls), true)
	names := reg.names()

	assert.Contains(t, names, "fake_list_items")
	assert.Contains(t, names, "fake_create_item")
	assert.NotContains(t, names, "fake_app_only")
	assert.NotContains(t, names, codemodeReadToolName)
	assert.NotContains(t, names, codemodeWriteToolName)
}

func TestCodemodeReadComposesToolsAndPropagatesContext(t *testing.T) {
	writeCalls := 0
	env := &tools.Env{}
	cm := codemodeTools(env, syntheticTools(&writeCalls))
	require.Len(t, cm, 2)

	ctx := context.WithValue(context.Background(), testCtxKey{}, "TENANT-X")
	res, err := cm[0].Handler(ctx, map[string]any{
		"code": `
			const items = tools.fake_list_items({ prefix: "A-" });
			const total = items.reduce((s, it) => s + it.purchaseCost, 0);
			const bin = call("fake_binary");
			const cr = tools.fake_content_result();
			console.log("computed total", total);
			return { total, assetIds: items.map(i => i.assetId), bin, cr };
		`,
	})
	require.NoError(t, err)
	out := res.(map[string]any)
	assert.Equal(t, 3, out["calls"])
	assert.Equal(t, []string{"computed total 35"}, out["logs"])

	payload := out["result"].(map[string]any)
	assert.InDelta(t, float64(35), payload["total"], 0)
	assert.Equal(t, []any{"A-001", "A-TENANT-X"}, payload["assetIds"])
	assert.Equal(t, map[string]any{
		"mimeType":  "image/png",
		"uri":       "homebox://qr/1",
		"sizeBytes": float64(4),
	}, payload["bin"])
	assert.Equal(t, map[string]any{"count": float64(42)}, payload["cr"])
}

func TestCodemodeReadBlocksWriteAndRecursiveCalls(t *testing.T) {
	writeCalls := 0
	cm := codemodeTools(&tools.Env{}, syntheticTools(&writeCalls))

	_, err := cm[0].Handler(context.Background(), map[string]any{
		"code": `return call("fake_create_item", { name: "nope" });`,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires write access")
	assert.Equal(t, 0, writeCalls)

	_, err = cm[0].Handler(context.Background(), map[string]any{
		"code": `return call("codemode_read", { code: "return 1;" });`,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "recursively")
}

func TestCodemodeWriteAllowsWriteCompositionAndValidatesArgs(t *testing.T) {
	writeCalls := 0
	cm := codemodeTools(&tools.Env{}, syntheticTools(&writeCalls))

	res, err := cm[1].Handler(context.Background(), map[string]any{
		"code": `
			const created = tools.fake_create_item({ name: "Hammer" });
			let invalidErr = "";
			try {
				tools.fake_create_item({});
			} catch (e) {
				invalidErr = String(e);
			}
			return { created, invalidErr };
		`,
	})
	require.NoError(t, err)
	assert.Equal(t, 1, writeCalls)

	payload := res.(map[string]any)["result"].(map[string]any)
	assert.Equal(t, map[string]any{"created": true, "name": "Hammer"}, payload["created"])
	assert.Contains(t, payload["invalidErr"], "invalid arguments")
}

func TestCodemodeIntrospectionHelpers(t *testing.T) {
	cm := codemodeTools(&tools.Env{}, syntheticTools(nil))

	res, err := cm[0].Handler(context.Background(), map[string]any{
		"code": `
			const filtered = listTools("list_items");
			const desc = describeTool("fake_list_items");
			return { count: filtered.length, name: desc.name, write: desc.write };
		`,
	})
	require.NoError(t, err)
	payload := res.(map[string]any)["result"].(map[string]any)
	assert.InDelta(t, float64(1), payload["count"], 0)
	assert.Equal(t, "fake_list_items", payload["name"])
	assert.Equal(t, false, payload["write"])
}

func TestCodemodeSchemaIntrospectionIsDetached(t *testing.T) {
	defs := syntheticTools(nil)
	cm := codemodeTools(&tools.Env{}, defs)

	res, err := cm[0].Handler(context.Background(), map[string]any{
		"code": `
			const desc = describeTool("fake_list_items");
			desc.inputSchema.type = "string";
			return describeTool("fake_list_items").inputSchema.type;
		`,
	})
	require.NoError(t, err)
	assert.Equal(t, testSchemaTypeObject, res.(map[string]any)["result"])
	assert.Equal(t, testSchemaTypeObject, defs[0].InputSchema["type"])
}

func TestCodemodeGuardrails(t *testing.T) {
	t.Run("timeout interrupts infinite loop", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeTimeoutSeconds: 1}}
		cm := codemodeTools(env, syntheticTools(nil))
		start := time.Now()
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `while (true) {}`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "timed out")
		assert.Less(t, time.Since(start), 5*time.Second)
	})

	t.Run("timeout interrupts getter during result export", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeTimeoutSeconds: 1}}
		cm := codemodeTools(env, syntheticTools(nil))
		start := time.Now()
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `return { get x() { while (true) {} } };`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "timed out")
		assert.Less(t, time.Since(start), 5*time.Second)
	})

	t.Run("max calls enforced", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxCalls: 2}}
		cm := codemodeTools(env, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `
				tools.fake_list_items();
				tools.fake_list_items();
				tools.fake_list_items();
			`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "maximum nested tool calls")
	})

	t.Run("log truncation", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxLogBytes: 32}}
		cm := codemodeTools(env, syntheticTools(nil))
		res, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `
				console.log("12345678901234567890");
				console.log("abcdefghijklmnopqrstuvwxyz");
				console.log("ignored");
				return true;
			`,
		})
		require.NoError(t, err)
		logs := res.(map[string]any)["logs"].([]string)
		assert.Contains(t, strings.Join(logs, "\n"), "truncated")
	})

	t.Run("spread console arguments respect aggregate log limit", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxLogBytes: 128}}
		cm := codemodeTools(env, syntheticTools(nil))
		res, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `
				const chunk = "a".repeat(64);
				const arr = new Array(200).fill(chunk);
				console.log(...arr);
				return true;
			`,
		})
		require.NoError(t, err)
		logs := res.(map[string]any)["logs"].([]string)
		assert.Contains(t, strings.Join(logs, "\n"), "truncated")
	})

	t.Run("empty log entries count toward log limit", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxLogBytes: 64}}
		cm := codemodeTools(env, syntheticTools(nil))
		res, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `
				for (let i = 0; i < 100; i++) {
					console.log();
				}
				return true;
			`,
		})
		require.NoError(t, err)
		logs := res.(map[string]any)["logs"].([]string)
		assert.LessOrEqual(t, len(logs), 5)
		assert.Contains(t, strings.Join(logs, "\n"), "truncated")
	})

	t.Run("cyclic console argument does not crash", func(t *testing.T) {
		cm := codemodeTools(&tools.Env{}, syntheticTools(nil))
		res, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `
				const a = {};
				a.self = a;
				console.log(a);
				return "ok";
			`,
		})
		require.NoError(t, err)
		assert.Equal(t, "ok", res.(map[string]any)["result"])
		assert.Equal(t, []string{"[unserializable]"}, res.(map[string]any)["logs"])
	})

	t.Run("sparse array result stops without allocating", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxResultBytes: 1024}}
		cm := codemodeTools(env, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `return new Array(4294967295);`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds maximum size")
	})

	t.Run("exponential DAG result stops before full allocation", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxResultBytes: 1024}}
		cm := codemodeTools(env, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `let a = "x"; for (let i = 0; i < 30; i++) a = [a, a]; return a;`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds maximum size")
	})

	t.Run("exponential DAG nested argument stops before full allocation", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxResultBytes: 1024}}
		cm := codemodeTools(env, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `let a = "x"; for (let i = 0; i < 30; i++) a = [a, a]; return tools.fake_list_items({ unused: a });`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "JSON size limit exceeded")
	})

	t.Run("result size cap", func(t *testing.T) {
		env := &tools.Env{Config: tools.Config{CodemodeMaxResultBytes: 64}}
		cm := codemodeTools(env, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `return "x".repeat(200);`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "exceeds maximum size")
	})

	t.Run("nested tool panic recovered without leaking secret", func(t *testing.T) {
		cm := codemodeTools(&tools.Env{}, syntheticTools(nil))
		_, err := cm[0].Handler(context.Background(), map[string]any{
			"code": `return tools.fake_panics();`,
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "internal error")
		assert.NotContains(t, err.Error(), "secret")
	})
}

func TestCodemodeSchemasAndReadonlyMode(t *testing.T) {
	rwTools := codemodeTools(&tools.Env{Config: tools.Config{Readonly: false}}, tools.AllTools(&tools.Env{}))
	require.Len(t, rwTools, 2)
	for _, tool := range rwTools {
		_, err := schemaFor(tool)
		require.NoError(t, err, tool.Name)
	}

	roTools := codemodeTools(&tools.Env{Config: tools.Config{Readonly: true}}, tools.ActiveTools(&tools.Env{Config: tools.Config{Readonly: true}}))
	require.Len(t, roTools, 1)
	assert.Equal(t, codemodeReadToolName, roTools[0].Name)
}

func TestBuildServerRegistersCodemodeTools(t *testing.T) {
	server := BuildServer(&tools.Env{Config: tools.Config{Readonly: false}})
	ctx := context.Background()
	ct, st := sdkmcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	defer func() { _ = ss.Close() }()

	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test", Version: "0.0.1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	require.NoError(t, err)
	defer func() { _ = cs.Close() }()

	list, err := cs.ListTools(ctx, &sdkmcp.ListToolsParams{})
	require.NoError(t, err)

	found := map[string]*sdkmcp.Tool{}
	for _, tool := range list.Tools {
		found[tool.Name] = tool
	}
	require.Contains(t, found, codemodeReadToolName)
	require.Contains(t, found, codemodeWriteToolName)
	require.NotNil(t, found[codemodeReadToolName].Annotations)
	assert.True(t, found[codemodeReadToolName].Annotations.ReadOnlyHint)
	require.NotNil(t, found[codemodeWriteToolName].Annotations)
	assert.False(t, found[codemodeWriteToolName].Annotations.ReadOnlyHint)
}

func TestMCPConfValidateCodemodeBounds(t *testing.T) {
	valid := config.MCPConf{
		MaxBulkActionItems:       500,
		BodyLimitBytes:           1024,
		MaxInlineAttachmentBytes: 20 * 1024 * 1024,
		CodemodeTimeoutSeconds:   30,
		CodemodeMaxCalls:         100,
		CodemodeMaxLogBytes:      65536,
		CodemodeMaxResultBytes:   1048576,
	}
	require.NoError(t, valid.Validate())

	bad := valid
	bad.CodemodeTimeoutSeconds = 0
	require.Error(t, bad.Validate())

	bad = valid
	bad.CodemodeMaxCalls = 0
	require.Error(t, bad.Validate())

	bad = valid
	bad.CodemodeMaxLogBytes = 0
	require.Error(t, bad.Validate())

	bad = valid
	bad.CodemodeMaxResultBytes = 0
	require.Error(t, bad.Validate())
}
