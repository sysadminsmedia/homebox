package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

const (
	defaultMaxUploadBytes           int64 = 100 * 1024 * 1024
	defaultMaxInlineAttachmentBytes int64 = 20 * 1024 * 1024
)

var validAttachmentTypes = map[string]attachment.Type{
	"photo":           attachment.TypePhoto,
	"manual":          attachment.TypeManual,
	"warranty":        attachment.TypeWarranty,
	attTypeAttachment: attachment.TypeAttachment,
	"receipt":         attachment.TypeReceipt,
}

func (e *Env) maxUploadBytes() int64 {
	if e.Config.MaxUploadBytes > 0 {
		return e.Config.MaxUploadBytes
	}
	return defaultMaxUploadBytes
}

func (e *Env) maxInlineAttachmentBytes() int64 {
	if e.Config.MaxInlineAttachmentBytes > 0 {
		return e.Config.MaxInlineAttachmentBytes
	}
	return defaultMaxInlineAttachmentBytes
}

type attachmentInfo struct {
	ID             string `json:"id"`
	EntityID       string `json:"entityId"`
	Title          string `json:"title"`
	Type           string `json:"type"`
	MimeType       string `json:"mimeType"`
	Primary        bool   `json:"primary"`
	SizeBytes      *int64 `json:"sizeBytes"`
	IsExternalLink bool   `json:"isExternalLink"`
	ExternalURL    string `json:"externalUrl,omitempty"`
	ThumbnailID    string `json:"thumbnailId,omitempty"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

func normalizeMIME(raw string) string {
	m := strings.ToLower(strings.TrimSpace(strings.SplitN(raw, ";", 2)[0]))
	if m == "image/jpg" {
		return "image/jpeg"
	}
	if m == "" {
		return "application/octet-stream"
	}
	return m
}

func isExternalAttachmentMIME(mimeType string) bool {
	return normalizeMIME(mimeType) == repo.MimeTypeLinkURL
}

func statAttachmentSize(ctx context.Context, env *Env, bucket *blob.Bucket, relPath string) *int64 {
	if bucket == nil || relPath == "" {
		return nil
	}
	attrs, err := bucket.Attributes(ctx, env.Repos.Attachments.GetFullPath(relPath))
	if err != nil {
		return nil
	}
	sz := attrs.Size
	return &sz
}

func buildAttachmentInfo(ctx context.Context, env *Env, bucket *blob.Bucket, entityID uuid.UUID, a repo.ItemAttachment) attachmentInfo {
	isLink := isExternalAttachmentMIME(a.MimeType)
	info := attachmentInfo{
		ID:             a.ID.String(),
		EntityID:       entityID.String(),
		Title:          a.Title,
		Type:           a.Type,
		MimeType:       a.MimeType,
		Primary:        a.Primary,
		IsExternalLink: isLink,
		CreatedAt:      a.CreatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		UpdatedAt:      a.UpdatedAt.UTC().Format("2006-01-02T15:04:05.999999999Z"),
	}
	if isLink {
		info.ExternalURL = a.Path
	} else {
		info.SizeBytes = statAttachmentSize(ctx, env, bucket, a.Path)
	}
	if a.Thumbnail != nil && a.Thumbnail.ID != uuid.Nil {
		info.ThumbnailID = a.Thumbnail.ID.String()
	}
	return info
}

func buildAttachmentInfoFromEnt(ctx context.Context, env *Env, bucket *blob.Bucket, entityID uuid.UUID, a *ent.Attachment) attachmentInfo {
	return buildAttachmentInfo(ctx, env, bucket, entityID, repo.ItemAttachment{
		ID:        a.ID,
		CreatedAt: a.CreatedAt,
		UpdatedAt: a.UpdatedAt,
		Type:      a.Type.String(),
		Primary:   a.Primary,
		Path:      a.Path,
		Title:     a.Title,
		MimeType:  a.MimeType,
		Thumbnail: a.Edges.Thumbnail,
	})
}

func readAttachmentBlob(ctx context.Context, env *Env, relPath string, maxBytes int64) ([]byte, error) {
	bucket, err := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
	if err != nil {
		return nil, err
	}
	defer func() { _ = bucket.Close() }()

	fullPath := env.Repos.Attachments.GetFullPath(relPath)
	if attrs, err := bucket.Attributes(ctx, fullPath); err == nil && maxBytes > 0 && attrs.Size > maxBytes {
		return nil, NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("attachment size %d bytes exceeds max inline limit of %d bytes; use mode='thumbnail' or mode='metadata_only'", attrs.Size, maxBytes),
			map[string]any{"sizeBytes": attrs.Size, "maxInlineBytes": maxBytes},
		)
	}

	reader, err := bucket.NewReader(ctx, fullPath, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()

	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("attachment exceeds max inline limit of %d bytes; use mode='thumbnail' or mode='metadata_only'", maxBytes),
			map[string]any{"maxInlineBytes": maxBytes},
		)
	}
	return data, nil
}

func decodeBase64Payload(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, NewStructuredError(errCodeValidation, "contentBase64 is required")
	}
	if strings.HasPrefix(trimmed, "data:") {
		idx := strings.Index(trimmed, ",")
		if idx < 0 {
			return nil, NewStructuredError(errCodeValidation, "invalid data URI in contentBase64")
		}
		trimmed = trimmed[idx+1:]
	}
	// Try standard base64 first, then raw (unpadded), then URL-safe.
	if b, err := base64.StdEncoding.DecodeString(trimmed); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(trimmed); err == nil {
		return b, nil
	}
	if b, err := base64.URLEncoding.DecodeString(trimmed); err == nil {
		return b, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(trimmed); err == nil {
		return b, nil
	}
	return nil, NewStructuredError(errCodeValidation, "contentBase64 is not valid base64")
}

func verifyAttachmentUploadIntegrity(args map[string]any, data []byte, maxBytes int64) error {
	if int64(len(data)) > maxBytes {
		return NewStructuredError(
			"payload_too_large",
			fmt.Sprintf("upload size %d bytes exceeds configured limit of %d bytes", len(data), maxBytes),
			map[string]any{"sizeBytes": len(data), "maxUploadBytes": maxBytes},
		)
	}
	if expectedSize, ok := getInt(args, "expectedSizeBytes"); ok && expectedSize >= 0 && len(data) != expectedSize {
		return NewStructuredError(
			errCodeValidation,
			fmt.Sprintf("decoded size %d bytes does not match expectedSizeBytes %d", len(data), expectedSize),
		)
	}
	if expectedSHA, ok := getString(args, "expectedSha256"); ok && strings.TrimSpace(expectedSHA) != "" {
		sum := sha256.Sum256(data)
		got := hex.EncodeToString(sum[:])
		if !strings.EqualFold(strings.TrimSpace(expectedSHA), got) {
			return NewStructuredError(
				errCodeValidation,
				fmt.Sprintf("sha256 mismatch: expected %s, got %s", strings.TrimSpace(expectedSHA), got),
			)
		}
	}
	return nil
}

func parseAttachmentType(raw string) (attachment.Type, error) {
	if raw == "" {
		return attachment.TypeAttachment, nil
	}
	t, ok := validAttachmentTypes[strings.ToLower(strings.TrimSpace(raw))]
	if !ok {
		return "", NewStructuredError(errCodeValidation, fmt.Sprintf("invalid attachment type %q (expected photo, manual, warranty, attachment, or receipt)", raw))
	}
	return t, nil
}

func attachmentTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "attachments_list",
			Description: "List an item's attachments with IDs, original filenames, MIME types, sizes, categories, and primary-photo status.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"includeThumbnails": propBool("Include internal thumbnail attachment rows (default false)"),
			}, keyItemID),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				entOut, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID)
				if err != nil {
					return nil, err
				}
				includeThumbs, _ := getBool(args, "includeThumbnails")

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}

				list := make([]attachmentInfo, 0, len(entOut.Attachments))
				for _, a := range entOut.Attachments {
					if !includeThumbs && a.Type == attachment.TypeThumbnail.String() {
						continue
					}
					list = append(list, buildAttachmentInfo(ctx, env, bucket, itemID, a))
				}
				return map[string]any{
					keyItemID:     itemID.String(),
					keyCount:      len(list),
					"attachments": list,
				}, nil
			},
		},
		{
			Name:        "attachments_get",
			Description: "Retrieve an attachment's metadata and bytes (native MCP image content for supported images, embedded resource for PDFs/documents, or base64 JSON). Supports thumbnail mode for efficient inspection.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id":       propSafeID("Attachment UUID"),
				keyItemID:  propSafeID("Optional item UUID to verify ownership"),
				"mode":     propEnum("Retrieval mode: original (default), thumbnail, or metadata_only", "original", "thumbnail", "metadata_only"),
				"encoding": propEnum("Payload encoding: mcp (default native ImageContent/EmbeddedResource) or base64 (JSON dataBase64 field)", "mcp", "base64"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				var checkItemID uuid.UUID
				if _, has := getString(args, keyItemID); has {
					checkItemID, err = requireUUID(args, keyItemID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
				}
				att, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, attID)
				if err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", attID))
				}
				var entityID uuid.UUID
				if att.Edges.Entity != nil {
					entityID = att.Edges.Entity.ID
				}
				if checkItemID != uuid.Nil && entityID != checkItemID {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s does not belong to item %s", attID, checkItemID))
				}

				mode, _ := getString(args, "mode")
				if mode == "" {
					mode = "original"
				}
				encoding, _ := getString(args, "encoding")
				if encoding == "" {
					encoding = "mcp"
				}

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}
				meta := buildAttachmentInfoFromEnt(ctx, env, bucket, entityID, att)

				if mode == "metadata_only" || meta.IsExternalLink {
					return map[string]any{
						attTypeAttachment: meta,
						"mode":            mode,
					}, nil
				}

				targetAtt := att
				usedMode := "original"
				if mode == "thumbnail" {
					if att.Edges.Thumbnail != nil && att.Edges.Thumbnail.ID != uuid.Nil {
						targetAtt = att.Edges.Thumbnail
						usedMode = "thumbnail"
					} else {
						mime := normalizeMIME(att.MimeType)
						if !strings.HasPrefix(mime, "image/") {
							return map[string]any{
								attTypeAttachment: meta,
								"mode":            "metadata_only",
								"note":            "no thumbnail available for non-image attachment",
							}, nil
						}
						usedMode = "original"
					}
				}

				data, err := readAttachmentBlob(ctx, env, targetAtt.Path, env.maxInlineAttachmentBytes())
				if err != nil {
					return nil, err
				}
				mime := normalizeMIME(targetAtt.MimeType)
				sum := sha256.Sum256(data)
				shaHex := hex.EncodeToString(sum[:])

				val := map[string]any{
					attTypeAttachment: meta,
					"mode":            usedMode,
					"mimeType":        mime,
					"sizeBytes":       len(data),
					"sha256":          shaHex,
				}
				if encoding == "base64" {
					val["dataBase64"] = base64.StdEncoding.EncodeToString(data)
					return val, nil
				}
				return ToolContentResult{
					Value:       val,
					TextSummary: fmt.Sprintf("Attachment %s (%s, %s, %d bytes, mode=%s, sha256=%s)", meta.ID, meta.Title, mime, len(data), usedMode, shaHex),
					Binaries: []BinaryContent{
						{
							Data:     data,
							MimeType: mime,
							URI:      fmt.Sprintf("homebox://attachments/%s", targetAtt.ID.String()),
						},
					},
				}, nil
			},
		},
		{
			Name:        "attachments_upload",
			Description: "Upload a photo, receipt, manual, or other document via base64. Deduplicates by content hash per item so retries never create duplicate records.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"filename":          propStr("Original filename to preserve"),
				"contentBase64":     propStr("File bytes encoded as base64 (or a data: URI)"),
				"type":              propEnum("Attachment category (default attachment)", "photo", "manual", "warranty", attTypeAttachment, "receipt"),
				"primary":           propBool("Set as primary photo (only applies when type=photo)"),
				"deduplicate":       propBool("Reuse an existing attachment on this item with identical content hash (default true)"),
				"expectedSizeBytes": propInt("Optional integrity check: exact decoded byte length", intPtr(0), nil),
				"expectedSha256":    propStr("Optional integrity check: expected lowercase/uppercase hex SHA-256"),
			}, keyItemID, "filename", "contentBase64"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				filename, _ := getString(args, "filename")
				filename = strings.TrimSpace(filename)
				if filename == "" {
					return nil, NewStructuredError(errCodeValidation, "filename is required")
				}
				rawType, _ := getString(args, "type")
				attType, err := parseAttachmentType(rawType)
				if err != nil {
					return nil, err
				}
				primary, _ := getBool(args, "primary")
				dedup := true
				if b, ok := getBool(args, "deduplicate"); ok {
					dedup = b
				}
				rawB64, _ := getString(args, "contentBase64")
				data, err := decodeBase64Payload(rawB64)
				if err != nil {
					return nil, err
				}
				if err := verifyAttachmentUploadIntegrity(args, data, env.maxUploadBytes()); err != nil {
					return nil, err
				}
				// Verify entity belongs to caller's group.
				if _, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID); err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("item %s not found", itemID))
				}

				sum := sha256.Sum256(data)
				shaHex := hex.EncodeToString(sum[:])

				if dedup {
					relPath, _ := env.Repos.Attachments.ComputeContentPath(sc.GID, data)
					existing, fErr := env.Repos.Attachments.FindByEntityAndPath(ctx, sc.GID, itemID, relPath)
					if fErr != nil {
						return nil, fErr
					}
					if existing != nil {
						bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
						if bErr == nil {
							defer func() { _ = bucket.Close() }()
						}
						return map[string]any{
							"deduplicated":    true,
							"sha256":          shaHex,
							attTypeAttachment: buildAttachmentInfoFromEnt(ctx, env, bucket, itemID, existing),
						}, nil
					}
				}

				created, err := env.Repos.Attachments.Create(ctx, itemID, repo.ItemCreateAttachment{
					Title:   filename,
					Content: bytes.NewReader(data),
				}, attType, primary)
				if err != nil {
					return nil, err
				}
				_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, itemID)

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}
				return map[string]any{
					"deduplicated":    false,
					"sha256":          shaHex,
					attTypeAttachment: buildAttachmentInfoFromEnt(ctx, env, bucket, itemID, created),
				}, nil
			},
		},
		{
			Name:        "attachments_add_link",
			Description: "Attach an external http:// or https:// documentation or receipt link to an item.",
			Write:       true,
			Annotations: &ToolAnnotations{OpenWorld: false},
			InputSchema: schemaObj(map[string]any{
				keyItemID: propSafeID("Item or location UUID"),
				"url":     propStr("External http:// or https:// URL"),
				"title":   propStr("Display title for the link"),
				"type":    propEnum("Attachment category (default attachment)", "photo", "manual", "warranty", attTypeAttachment, "receipt"),
			}, keyItemID, "url", "title"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				rawURL, _ := getString(args, "url")
				u, err := url.Parse(strings.TrimSpace(rawURL))
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					return nil, NewStructuredError(errCodeValidation, "url must be a valid http:// or https:// URL")
				}
				title, _ := getString(args, "title")
				title = strings.TrimSpace(title)
				if title == "" {
					return nil, NewStructuredError(errCodeValidation, "title is required")
				}
				rawType, _ := getString(args, "type")
				attType, err := parseAttachmentType(rawType)
				if err != nil {
					return nil, err
				}
				entOut, err := env.Services.Entities.AttachmentAddExternalLink(sc, itemID, "link", u.String(), title, attType)
				if err != nil {
					return nil, err
				}
				_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, itemID)
				return map[string]any{
					keyItemID:         itemID.String(),
					"url":             u.String(),
					"title":           title,
					"type":            attType.String(),
					"attachmentCount": len(entOut.Attachments),
				}, nil
			},
		},
		{
			Name:        "attachments_update",
			Description: "Partially update an attachment's title, category (type), or primary-photo status without resetting omitted fields.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID: propSafeID("Item or location UUID"),
				"id":      propSafeID("Attachment UUID"),
				"title":   propStr("New title / filename"),
				"type":    propEnum("New attachment category", "photo", "manual", "warranty", attTypeAttachment, "receipt"),
				"primary": propBool("Set primary photo status (only applies when type is photo)"),
			}, keyItemID, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				var titlePtr *string
				if t, ok := getString(args, "title"); ok {
					titlePtr = &t
				}
				var typePtr *string
				if rawType, ok := getString(args, "type"); ok {
					parsed, err := parseAttachmentType(rawType)
					if err != nil {
						return nil, err
					}
					s := parsed.String()
					typePtr = &s
				}
				var primaryPtr *bool
				if p, ok := getBool(args, "primary"); ok {
					primaryPtr = &p
				}
				updated, err := env.Repos.Attachments.UpdateMetadata(ctx, sc.GID, itemID, attID, titlePtr, typePtr, primaryPtr)
				if err != nil {
					return nil, err
				}
				_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, itemID)

				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}
				return map[string]any{
					attTypeAttachment: buildAttachmentInfoFromEnt(ctx, env, bucket, itemID, updated),
				}, nil
			},
		},
		{
			Name:        "attachments_replace",
			Description: "Explicitly replace an individual attachment's file bytes (preserving omitted metadata). Uploads the new attachment before deleting the old one.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:           propSafeID("Item or location UUID"),
				"id":                propSafeID("Existing attachment UUID to replace"),
				"contentBase64":     propStr("Replacement file bytes encoded as base64 (or a data: URI)"),
				"filename":          propStr("Optional new filename (defaults to existing title)"),
				"type":              propEnum("Optional new attachment category (defaults to existing type)", "photo", "manual", "warranty", attTypeAttachment, "receipt"),
				"primary":           propBool("Optional new primary photo status (defaults to existing)"),
				"expectedSizeBytes": propInt("Optional integrity check: exact decoded byte length", intPtr(0), nil),
				"expectedSha256":    propStr("Optional integrity check: expected hex SHA-256"),
			}, keyItemID, "id", "contentBase64"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				oldID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				oldAtt, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, oldID)
				if err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", oldID))
				}
				if oldAtt.Edges.Entity == nil || oldAtt.Edges.Entity.ID != itemID {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s does not belong to item %s", oldID, itemID))
				}

				rawB64, _ := getString(args, "contentBase64")
				data, err := decodeBase64Payload(rawB64)
				if err != nil {
					return nil, err
				}
				if err := verifyAttachmentUploadIntegrity(args, data, env.maxUploadBytes()); err != nil {
					return nil, err
				}

				filename := oldAtt.Title
				if f, ok := getString(args, "filename"); ok && strings.TrimSpace(f) != "" {
					filename = strings.TrimSpace(f)
				}
				attType := oldAtt.Type
				if rawType, ok := getString(args, "type"); ok && rawType != "" {
					attType, err = parseAttachmentType(rawType)
					if err != nil {
						return nil, err
					}
				}
				primary := oldAtt.Primary
				if p, ok := getBool(args, "primary"); ok {
					primary = p
				}

				newAtt, err := env.Repos.Attachments.Create(ctx, itemID, repo.ItemCreateAttachment{
					Title:   filename,
					Content: bytes.NewReader(data),
				}, attType, primary)
				if err != nil {
					return nil, err
				}
				if delErr := env.Services.Entities.AttachmentDelete(ctx, sc.GID, oldID); delErr != nil {
					return nil, fmt.Errorf("new attachment %s created, but deleting old attachment %s failed: %w", newAtt.ID, oldID, delErr)
				}
				_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, itemID)

				sum := sha256.Sum256(data)
				bucket, bErr := blob.OpenBucket(ctx, env.Repos.Attachments.GetConnString())
				if bErr == nil {
					defer func() { _ = bucket.Close() }()
				}
				return map[string]any{
					"replacedId":      oldID.String(),
					"sha256":          hex.EncodeToString(sum[:]),
					attTypeAttachment: buildAttachmentInfoFromEnt(ctx, env, bucket, itemID, newAtt),
				}, nil
			},
		},
		{
			Name:        "attachments_delete",
			Description: "Explicitly delete an individual attachment by ID.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				"id":      propSafeID("Attachment UUID"),
				keyItemID: propSafeID("Optional item UUID to verify ownership before deleting"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				attID, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				att, err := env.Services.Entities.AttachmentPath(ctx, sc.GID, attID)
				if err != nil {
					return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s not found", attID))
				}
				var entityID uuid.UUID
				if att.Edges.Entity != nil {
					entityID = att.Edges.Entity.ID
				}
				if _, has := getString(args, keyItemID); has {
					checkItemID, err := requireUUID(args, keyItemID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					if entityID != checkItemID {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("attachment %s does not belong to item %s", attID, checkItemID))
					}
				}
				if err := env.Services.Entities.AttachmentDelete(ctx, sc.GID, attID); err != nil {
					return nil, err
				}
				if entityID != uuid.Nil {
					_ = env.Repos.Entities.TouchUpdatedAt(ctx, sc.GID, entityID)
				}
				return map[string]any{resDeleted: true, "id": attID.String(), keyItemID: entityID.String()}, nil
			},
		},
	}
}
