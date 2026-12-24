package tools

import (
	"context"
	"fmt"

	qrcode "github.com/skip2/go-qrcode"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func miscTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "currency_list",
			Description: "List supported currencies.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				if _, err := authContext(ctx); err != nil {
					return nil, err
				}
				return env.Services.Currencies.Slice(), nil
			},
		},
		{
			Name:        "assets_get_by_id",
			Description: "Look up entities matching a Homebox asset ID (e.g. '000-001').",
			Write:       false,
			UI:          &ToolUIMeta{ResourceURI: "ui://homebox/inventory-explorer.html"},
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Asset ID such as 000-001 or numeric"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				raw, _ := getString(args, "id")
				if err := ValidateSafeID("id", raw); err != nil {
					return nil, err
				}
				assetID, ok := repo.ParseAssetID(raw)
				if !ok {
					return nil, fmt.Errorf("invalid asset ID %q", raw)
				}
				return env.Repos.Entities.QueryByAssetID(ctx, sc.GID, assetID, 1, 50)
			},
		},
		{
			Name:        "qrcode_generate",
			Description: "Generate a PNG QR code for the given data string.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"data": propStr("Text or URL to encode"),
				"size": propInt("PNG width/height in pixels (default 256)", intPtr(64), intPtr(2048)),
			}, "data"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				if _, err := authContext(ctx); err != nil {
					return nil, err
				}
				data, _ := getString(args, "data")
				if data == "" {
					return nil, fmt.Errorf("data is required")
				}
				size := 256
				if s, ok := getInt(args, "size"); ok && s > 0 {
					// The schema enforces these bounds too; an unbounded size
					// would exhaust memory.
					size = min(max(s, 64), 2048)
				}
				pngBytes, err := qrcode.Encode(data, qrcode.Medium, size)
				if err != nil {
					return nil, err
				}
				return BinaryContent{
					Data:     pngBytes,
					MimeType: "image/png",
					URI:      "homebox://qrcode",
				}, nil
			},
		},
	}
}
