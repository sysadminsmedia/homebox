package tools

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"gocloud.dev/blob"
)

const (
	// maxThumbnailBytes caps inline base64 thumbnail payloads returned to MCP Apps.
	maxThumbnailBytes = 512 * 1024
)

var allowedThumbnailMIMETypes = map[string]bool{
	"image/jpeg": true,
	"image/jpg":  true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
	"image/avif": true,
}

func appHelperTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "app_config_get",
			Description: "Return Homebox MCP App host configuration for the current tenant.",
			Write:       false,
			UI:          &ToolUIMeta{Visibility: []string{"app"}},
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				currency := ""
				if grp, gErr := env.Repos.Groups.GroupByID(ctx, sc.GID); gErr == nil {
					currency = grp.Currency
				}
				return map[string]any{
					"readonly": env.Config.Readonly,
					"webUrl":   strings.TrimRight(env.Config.WebURL, "/"),
					"appBase":  env.Config.AppBase,
					"tenantId": sc.GID.String(),
					"currency": currency,
				}, nil
			},
		},
		{
			Name:        "items_thumbnail_get",
			Description: "Fetch a size-capped thumbnail image data URL for an item or location (MCP App only).",
			Write:       false,
			UI:          &ToolUIMeta{Visibility: []string{"app"}},
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Entity UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, err
				}
				ent, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
				if err != nil {
					return nil, err
				}
				attID := uuid.Nil
				if ent.ThumbnailId != nil && *ent.ThumbnailId != uuid.Nil {
					attID = *ent.ThumbnailId
				} else if ent.ImageID != nil && *ent.ImageID != uuid.Nil {
					attID = *ent.ImageID
				}
				if attID == uuid.Nil {
					return ToolContentResult{
						TextSummary: "No thumbnail available",
						Value: map[string]any{
							"entityId": id.String(),
							"dataUrl":  "",
						},
					}, nil
				}
				att, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, attID)
				if err != nil {
					return nil, err
				}
				mimeType := strings.ToLower(strings.TrimSpace(strings.SplitN(att.MimeType, ";", 2)[0]))
				if !allowedThumbnailMIMETypes[mimeType] {
					return nil, fmt.Errorf("attachment MIME type %q is not an allowed thumbnail image type", mimeType)
				}
				if mimeType == "image/jpg" {
					mimeType = "image/jpeg"
				}
				bucket, err := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if err != nil {
					return nil, err
				}
				defer func() { _ = bucket.Close() }()

				reader, err := bucket.NewReader(ctx, env.Repos.Attachments.GetFullPath(att.Path), nil)
				if err != nil {
					return nil, err
				}
				defer func() { _ = reader.Close() }()

				data, err := io.ReadAll(io.LimitReader(reader, maxThumbnailBytes+1))
				if err != nil {
					return nil, err
				}
				if len(data) > maxThumbnailBytes {
					return nil, fmt.Errorf("image exceeds maximum inline thumbnail size (%d bytes)", maxThumbnailBytes)
				}
				encoded := base64.StdEncoding.EncodeToString(data)
				return ToolContentResult{
					TextSummary: fmt.Sprintf("Thumbnail loaded for %s (%s, %d bytes)", id.String(), mimeType, len(data)),
					Value: map[string]any{
						"entityId": id.String(),
						"mimeType": mimeType,
						"dataUrl":  fmt.Sprintf("data:%s;base64,%s", mimeType, encoded),
					},
				}, nil
			},
		},
	}
}
