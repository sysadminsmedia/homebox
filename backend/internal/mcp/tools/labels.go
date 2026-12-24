package tools

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/mcp/helpers"
)

func labelTools(env *Env) []ToolDef {
	return []ToolDef{
		{
			Name:        "labels_generate_qr_sheet",
			Description: "Generate a printable A4 PDF sheet of QR code labels for items, locations, tags, or raw URLs.",
			Write:       false,
			InputSchema: schemaObj(map[string]any{
				"entityIds": propStrArray("Item or location UUIDs", 0),
				keyTagIDs:   propStrArray("Include all items carrying these tag UUIDs", 0),
				"urls":      propStrArray("Raw URLs to encode directly", 0),
				"cols":      propInt("Columns per page (default 5, 1-10)", intPtr(1), intPtr(10)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				maxLabels := env.Config.MaxBulkActionItems
				if maxLabels <= 0 {
					maxLabels = 500
				}
				cols := 5
				if c, ok := getInt(args, "cols"); ok && c > 0 {
					cols = c
				}

				webBase := labelBaseURL(ctx, env.Config)

				var entries []helpers.LabelEntry
				var notFound []string

				entityIDs, err := parseUUIDSlice(args, "entityIds")
				if err != nil {
					return nil, err
				}
				for _, id := range entityIDs {
					if len(entries) >= maxLabels {
						break
					}
					ent, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, id)
					if err != nil {
						notFound = append(notFound, id.String())
						continue
					}
					kind := "item"
					if ent.EntityType != nil && ent.EntityType.IsLocation {
						kind = "location"
					}
					entries = append(entries, helpers.LabelEntry{
						URL:     fmt.Sprintf("%s/%s/%s", webBase, kind, ent.ID.String()),
						Caption: ent.Name,
						Kind:    kind,
					})
				}

				tagIDs, err := parseUUIDSlice(args, keyTagIDs)
				if err != nil {
					return nil, err
				}
				if len(tagIDs) > 0 && len(entries) < maxLabels {
					isLoc := false
					res, err := env.Repos.Entities.QueryByGroup(ctx, sc.GID, repo.EntityQuery{
						IsLocation: &isLoc,
						TagIDs:     tagIDs,
						Page:       1,
						PageSize:   maxLabels - len(entries),
					})
					if err != nil {
						return nil, err
					}
					for _, item := range res.Items {
						entries = append(entries, helpers.LabelEntry{
							URL:     fmt.Sprintf("%s/item/%s", webBase, item.ID.String()),
							Caption: item.Name,
							Kind:    "item",
						})
					}
				}

				if rawURLs := getStringSlice(args, "urls"); len(rawURLs) > 0 {
					entries = append(entries, helpers.URLLabelEntries(rawURLs)...)
				}

				if len(entries) > maxLabels {
					entries = entries[:maxLabels]
				}
				pdfBytes, err := helpers.GenerateLabelSheetPDF(entries, cols, env.Config.LabelBrandingText)
				if err != nil {
					return nil, err
				}
				filename := helpers.LabelSheetFilename(entries)
				return ToolContentResult{
					Value: map[string]any{
						"filename": filename,
						"count":    len(entries),
						"notFound": notFound,
					},
					Binaries: []BinaryContent{
						{
							Data:     pdfBytes,
							MimeType: "application/pdf",
							URI:      "homebox://labels/" + filename,
						},
					},
				}, nil
			},
		},
	}
}

// labelBaseURL is the absolute base of the links encoded in QR labels: the
// configured public URL or hostname, else the origin of this request.
func labelBaseURL(ctx context.Context, cfg Config) string {
	origin := cmp.Or(cfg.WebURL, originFrom(ctx), "http://localhost:7745")
	return strings.TrimRight(origin, "/") + strings.TrimRight(cfg.AppBase, "/")
}
