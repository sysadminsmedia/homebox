package repo

import (
	"bytes"
	"context"
	"crypto/md5"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/evanoberholster/imagemeta"
	"github.com/gen2brain/avif"
	"github.com/gen2brain/heic"
	"github.com/gen2brain/jpegxl"
	"github.com/gen2brain/webp"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
	"github.com/zeebo/blake3"
	"go.opentelemetry.io/otel"

	entsql "entgo.io/ent/dialect/sql"
	"golang.org/x/image/draw"

	"gocloud.dev/blob"
	_ "gocloud.dev/blob/azureblob"
	_ "gocloud.dev/blob/fileblob"
	_ "gocloud.dev/blob/gcsblob"
	_ "gocloud.dev/blob/memblob"
	_ "gocloud.dev/blob/s3blob"

	"gocloud.dev/pubsub"
	_ "gocloud.dev/pubsub/awssnssqs"
	_ "gocloud.dev/pubsub/azuresb"
	_ "gocloud.dev/pubsub/gcppubsub"
	_ "gocloud.dev/pubsub/kafkapubsub"
	_ "gocloud.dev/pubsub/mempubsub"
	_ "gocloud.dev/pubsub/natspubsub"
	_ "gocloud.dev/pubsub/rabbitpubsub"
)

// AttachmentRepo is a repository for Attachments table that links Items to their
// associated files while also specifying the type of the attachment.
type AttachmentRepo struct {
	db         *ent.Client
	storage    config.Storage
	pubSubConn string
	thumbnail  config.Thumbnail
}

type (
	ItemAttachment struct {
		ID        uuid.UUID       `json:"id"`
		CreatedAt time.Time       `json:"createdAt"`
		UpdatedAt time.Time       `json:"updatedAt"`
		Type      string          `json:"type"`
		Primary   bool            `json:"primary"`
		Path      string          `json:"path"`
		Title     string          `json:"title"`
		MimeType  string          `json:"mimeType,omitempty"`
		Thumbnail *ent.Attachment `json:"thumbnail,omitempty"`
	}

	ItemAttachmentUpdate struct {
		ID      uuid.UUID `json:"-"`
		Type    string    `json:"type"`
		Title   string    `json:"title"`
		Primary bool      `json:"primary"`
	}

	ItemCreateAttachment struct {
		Title   string    `json:"title"`
		Content io.Reader `json:"content"`
	}
)

const MimeTypeLinkURL = "link/url"

var externalLinkMimeTypes = []string{
	MimeTypeLinkURL,
}

func MimeTypeForSourceType(sourceType string) (string, bool) {
	switch sourceType {
	case "link":
		return MimeTypeLinkURL, true
	default:
		return "", false
	}
}

func isExternalLink(mimeType string) bool {
	for _, m := range externalLinkMimeTypes {
		if m == mimeType {
			return true
		}
	}
	return false
}

func ToItemAttachment(attachment *ent.Attachment) ItemAttachment {
	return ItemAttachment{
		ID:        attachment.ID,
		CreatedAt: attachment.CreatedAt,
		UpdatedAt: attachment.UpdatedAt,
		Type:      attachment.Type.String(),
		Primary:   attachment.Primary,
		Path:      attachment.Path,
		Title:     attachment.Title,
		MimeType:  attachment.MimeType,
		Thumbnail: attachment.QueryThumbnail().FirstX(context.Background()),
	}
}

// normalizePath converts backslashes to forward slashes and trims slashes from both ends
// This ensures consistent path separators for blob storage which expects forward slashes
func normalizePath(path string) string {
	path = strings.ReplaceAll(path, "\\", "/")
	path = strings.Trim(path, "/")

	// Validate against path traversal sequences for defense-in-depth
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			log.Warn().Str("path", path).Msg("path traversal attempt detected")
			return ""
		}
	}

	return path
}

// legacyFlatPathToken is the gocloud fileblob escape sequence for a backslash
// (0x5c). On Windows, pre-v0.22.1 attachment keys built with filepath.Join used
// "\" as the path separator; fileblob escaped that to this token, so files were
// stored as flat names at the bucket root. v0.22.1+ uses "/" so files now live
// in real subdirectories.
const legacyFlatPathToken = "__0x5c__"

// bucketLocalDir returns the absolute on-disk directory backing the fileblob
// bucket, or "" if the storage backend is not a file:// URL.
func (r *AttachmentRepo) bucketLocalDir() (string, error) {
	cs := r.storage.ConnString
	if !strings.HasPrefix(cs, "file://") {
		return "", nil
	}
	// Homebox-specific shortcut for "relative to cwd".
	if strings.HasPrefix(cs, "file:///./") {
		return filepath.Abs(strings.TrimPrefix(cs, "file:///./"))
	}
	raw := strings.TrimPrefix(cs, "file://")
	if i := strings.IndexAny(raw, "?#"); i >= 0 {
		raw = raw[:i]
	}
	// On Windows a file URL looks like file:///C:/foo, so strip the empty-host
	// leading slash before treating the rest as a native path.
	if runtime.GOOS == "windows" && len(raw) >= 3 && raw[0] == '/' && raw[2] == ':' {
		raw = raw[1:]
	}
	return filepath.Abs(raw)
}

// MigrateLegacyFlatPaths renames attachment files written by older homebox
// versions on Windows from a flat-escaped layout into a real subdirectory
// layout. It is a no-op when the storage backend is not file:// or when no
// matching files are found, so it is safe to run on every startup. Callers
// should gate invocation on runtime.GOOS == "windows" since no other platform
// can produce these files.
func (r *AttachmentRepo) MigrateLegacyFlatPaths() error {
	root, err := r.bucketLocalDir()
	if err != nil {
		return err
	}
	if root == "" {
		return nil
	}
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return nil
	}

	entries, err := os.ReadDir(root)
	if err != nil {
		return fmt.Errorf("read bucket root %s: %w", root, err)
	}

	moved, skipped := 0, 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.Contains(name, legacyFlatPathToken) {
			continue
		}

		decoded := strings.ReplaceAll(name, legacyFlatPathToken, string(filepath.Separator))
		oldPath := filepath.Join(root, name)
		newPath := filepath.Join(root, decoded)

		if _, statErr := os.Stat(newPath); statErr == nil {
			log.Warn().Str("source", oldPath).Str("target", newPath).
				Msg("legacy attachment migration: target already exists, leaving source in place")
			skipped++
			continue
		} else if !os.IsNotExist(statErr) {
			log.Err(statErr).Str("target", newPath).Msg("legacy attachment migration: failed to stat target")
			skipped++
			continue
		}

		if err := os.MkdirAll(filepath.Dir(newPath), 0o755); err != nil {
			log.Err(err).Str("dir", filepath.Dir(newPath)).Msg("legacy attachment migration: failed to create parent directory")
			skipped++
			continue
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			log.Err(err).Str("source", oldPath).Str("target", newPath).Msg("legacy attachment migration: failed to rename file")
			skipped++
			continue
		}
		moved++
	}

	if moved > 0 || skipped > 0 {
		log.Info().Int("moved", moved).Int("skipped", skipped).
			Msg("migrated legacy flat-encoded attachment files")
	}
	return nil
}

func (r *AttachmentRepo) path(gid uuid.UUID, hash string) string {
	// Always use forward slashes for consistency across platforms
	// This ensures paths are stored in the database with forward slashes
	return fmt.Sprintf("%s/documents/%s", gid.String(), hash)
}

func (r *AttachmentRepo) fullPath(relativePath string) string {
	// Normalize path separators to forward slashes for blob storage
	// The blob library expects forward slashes in keys regardless of OS
	normalizedRelativePath := normalizePath(relativePath)

	// Always use forward slashes when joining paths for blob storage
	if r.storage.PrefixPath == "" {
		return normalizedRelativePath
	}
	normalizedPrefix := normalizePath(r.storage.PrefixPath)

	if normalizedPrefix == "" {
		return normalizedRelativePath
	}

	return fmt.Sprintf("%s/%s", normalizedPrefix, normalizedRelativePath)
}

func (r *AttachmentRepo) GetFullPath(relativePath string) string {
	return r.fullPath(relativePath)
}

// ComputeContentPath computes the exact content-addressed relative blob path
// and hex blake3 key used by UploadFile for deduplication checks.
func (r *AttachmentRepo) ComputeContentPath(gid uuid.UUID, content []byte) (string, string) {
	hashOut := make([]byte, 32)
	blake3.DeriveKey(gid.String(), content, hashOut)
	hashHex := fmt.Sprintf("%x", hashOut)
	return r.path(gid, hashHex), hashHex
}

// FindByEntityAndPath returns an existing attachment row on the specified entity
// and group whose stored relative path matches relPath, or nil if none exists.
func (r *AttachmentRepo) FindByEntityAndPath(ctx context.Context, gid, entityID uuid.UUID, relPath string) (*ent.Attachment, error) {
	att, err := r.db.Attachment.Query().
		Where(
			attachment.Path(relPath),
			attachment.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))),
		).
		WithThumbnail().
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return att, nil
}

// UpdateMetadata partially updates an attachment's title, type, and/or primary
// status within the given group and entity, leaving nil fields unchanged.
func (r *AttachmentRepo) UpdateMetadata(ctx context.Context, gid, entityID, id uuid.UUID, title *string, typ *string, primary *bool) (*ent.Attachment, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := tx.Attachment.Query().
		Where(
			attachment.ID(id),
			attachment.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))),
		).
		Only(ctx)
	if err != nil {
		return nil, err
	}

	nextType := existing.Type
	if typ != nil {
		nextType = attachment.Type(*typ)
	}
	nextPrimary := existing.Primary
	if primary != nil {
		nextPrimary = *primary
	}
	if nextType != attachment.TypePhoto {
		nextPrimary = false
	}

	upd := tx.Attachment.UpdateOneID(id).
		SetType(nextType).
		SetPrimary(nextPrimary)
	if title != nil {
		upd.SetTitle(*title)
	}
	if _, err := upd.Save(ctx); err != nil {
		return nil, err
	}

	if nextType == attachment.TypePhoto && nextPrimary {
		if err := tx.Attachment.Update().
			Where(
				attachment.HasEntityWith(entity.ID(entityID), entity.HasGroupWith(group.ID(gid))),
				attachment.IDNEQ(id),
				attachment.TypeEQ(attachment.TypePhoto),
			).
			SetPrimary(false).
			Exec(ctx); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.Get(ctx, gid, id)
}

func (r *AttachmentRepo) GetConnString() string {
	// Handle the default case for file storage
	// which is file:///./ meaning relative to the current working directory
	if strings.HasPrefix(r.storage.ConnString, "file:///./") {
		dir, err := filepath.Abs(strings.TrimPrefix(r.storage.ConnString, "file:///./"))
		if runtime.GOOS == "windows" {
			dir = fmt.Sprintf("/%s", dir)
		}
		if err != nil {
			log.Err(err).Msg("failed to get absolute path for attachment directory")
			return r.storage.ConnString
		}
		return strings.ReplaceAll(fmt.Sprintf("file://%s?no_tmp_dir=true", dir), "\\", "/")
	} else if strings.HasPrefix(r.storage.ConnString, "file://") {
		// Handle the case for file storage with an absolute path
		// Convert Windows paths to a format compatible with fileblob
		// e.g. file:///C:/path/to/file becomes file:///C/path
		dir := strings.TrimPrefix(strings.ReplaceAll(r.storage.ConnString, "\\", "/"), "file://")
		if runtime.GOOS == "windows" {
			// Remove the colon from the drive letter (in case the user adds it)
			dir = strings.ReplaceAll(dir, ":", "")
			// Ensure the path starts with a slash for Windows compatibility
			dir = fmt.Sprintf("/%s", dir)
		}
		return fmt.Sprintf("file://%s", dir)
	}
	return r.storage.ConnString
}

func (r *AttachmentRepo) Create(ctx context.Context, itemID uuid.UUID, doc ItemCreateAttachment, typ attachment.Type, primary bool) (*ent.Attachment, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.Create")
	defer span.End()

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return nil, err
	}

	// If there is an error during file creation rollback the database
	defer func() {
		if v := recover(); v != nil {
			err := tx.Rollback()
			if err != nil {
				return
			}
		}
	}()

	// Gives up without losing why: returning the rollback's result would report success,
	// and the caller would believe the file was kept.
	abort := func(cause error) (*ent.Attachment, error) {
		if err := tx.Rollback(); err != nil {
			log.Err(err).Msg("failed to roll back attachment creation")
		}
		return nil, cause
	}

	bldrId := uuid.New()

	bldr := tx.Attachment.Create().
		SetID(bldrId).
		SetCreatedAt(time.Now()).
		SetUpdatedAt(time.Now()).
		SetType(typ).
		SetEntityID(itemID).
		SetTitle(doc.Title)

	if typ == attachment.TypePhoto && primary {
		bldr = bldr.SetPrimary(true)
		err := tx.Attachment.Update().
			Where(
				attachment.HasEntityWith(entity.ID(itemID)),
				attachment.IDNEQ(bldrId),
			).
			SetPrimary(false).
			Exec(ctx)
		if err != nil {
			log.Err(err).Msg("failed to remove primary from other attachments")
			return abort(err)
		}
	} else if typ == attachment.TypePhoto {
		// Autoset primary to true if this is the first attachment
		// that is of type photo
		cnt, err := tx.Attachment.Query().
			Where(
				attachment.HasEntityWith(entity.ID(itemID)),
				attachment.TypeEQ(typ),
			).
			Count(ctx)
		if err != nil {
			log.Err(err).Msg("failed to count attachments")
			return abort(err)
		}

		if cnt == 0 {
			bldr = bldr.SetPrimary(true)
		}
	}

	// Get the group ID for the item the attachment is being created for
	itemGroup, err := tx.Entity.Query().QueryGroup().Where(group.HasEntitiesWith(entity.ID(itemID))).First(ctx)
	if err != nil {
		log.Err(err).Msg("failed to get item group")
		return abort(err)
	}

	// Upload the file to the storage bucket
	uploadResult, err := r.UploadFile(ctx, itemGroup, doc)
	if err != nil {
		return abort(err)
	}

	bldr = bldr.SetMimeType(uploadResult.ContentType)
	bldr = bldr.SetPath(uploadResult.Path)

	attachmentDb, err := bldr.Save(ctx)
	if err != nil {
		log.Err(err).Msg("failed to save attachment to database")
		return abort(err)
	}

	if err := tx.Commit(); err != nil {
		log.Err(err).Msg("failed to commit transaction")
		return nil, err
	}

	if r.thumbnail.Enabled {
		pubsubString, err := utils.GenerateSubPubConn(r.pubSubConn, "thumbnails")
		if err != nil {
			log.Err(err).Msg("failed to generate pubsub connection string")
			return nil, err
		}
		topic, err := pubsub.OpenTopic(ctx, pubsubString)
		if err != nil {
			log.Err(err).Msg("failed to open pubsub topic")
			return nil, err
		}

		err = topic.Send(ctx, &pubsub.Message{
			Body: []byte(fmt.Sprintf("attachment_created:%s", attachmentDb.ID.String())),
			Metadata: map[string]string{
				"group_id":      itemGroup.ID.String(),
				"attachment_id": attachmentDb.ID.String(),
				"title":         doc.Title,
				"path":          attachmentDb.Path,
			},
		})
		if err != nil {
			log.Err(err).Msg("failed to send message to topic")
			return nil, err
		}
	}

	return attachmentDb, nil
}

func (r *AttachmentRepo) CreateExternalLink(ctx context.Context, entityID uuid.UUID, externalID string, title string, mimeType string, attType attachment.Type) (*ent.Attachment, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateExternalLink")
	defer span.End()

	if attType == "" {
		attType = attachment.TypeAttachment
	}

	att, err := r.db.Attachment.Create().
		SetID(uuid.New()).
		SetCreatedAt(time.Now()).
		SetUpdatedAt(time.Now()).
		SetType(attType).
		SetEntityID(entityID).
		SetTitle(title).
		SetPath(externalID).
		SetMimeType(mimeType).
		SetPrimary(false).
		Save(ctx)
	if err != nil {
		return nil, err
	}

	return att, nil
}

func (r *AttachmentRepo) Get(ctx context.Context, gid uuid.UUID, id uuid.UUID) (*ent.Attachment, error) {
	first, err := r.db.Attachment.Query().Where(attachment.ID(id)).Only(ctx)
	if err != nil {
		return nil, err
	}
	if first.Type == attachment.TypeThumbnail {
		// If the attachment is a thumbnail, get the parent attachment and check if it belongs to the specified group
		return r.db.Attachment.
			Query().
			Where(attachment.ID(id),
				attachment.HasThumbnailWith(attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid)))),
			).
			WithEntity().
			WithThumbnail().
			Only(ctx)
	} else {
		// For regular attachments, check if the attachment's item belongs to the specified group
		return r.db.Attachment.
			Query().
			Where(attachment.ID(id),
				attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
			).
			WithEntity().
			WithThumbnail().
			Only(ctx)
	}
}

func (r *AttachmentRepo) Update(ctx context.Context, gid uuid.UUID, id uuid.UUID, data *ItemAttachmentUpdate) (*ent.Attachment, error) {
	// Validate that the attachment belongs to the specified group
	_, err := r.db.Attachment.Query().
		Where(
			attachment.ID(id),
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
		).
		Only(ctx)
	if err != nil {
		return nil, err
	}

	// TODO: execute within Tx
	typ := attachment.Type(data.Type)

	bldr := r.db.Attachment.UpdateOneID(id).
		SetType(typ)

	// Primary only applies to photos
	if typ == attachment.TypePhoto {
		bldr = bldr.SetPrimary(data.Primary)
	} else {
		bldr = bldr.SetPrimary(false)
	}

	updatedAttachment, err := bldr.Save(ctx)
	if err != nil {
		return nil, err
	}

	attachmentItem, err := updatedAttachment.QueryEntity().Only(ctx)
	if err != nil {
		return nil, err
	}

	// Only remove primary status from other photo attachments when setting a new photo as primary
	if typ == attachment.TypePhoto && data.Primary {
		err = r.db.Attachment.Update().
			Where(
				attachment.HasEntityWith(entity.ID(attachmentItem.ID)),
				attachment.IDNEQ(updatedAttachment.ID),
				attachment.TypeEQ(attachment.TypePhoto),
			).
			SetPrimary(false).
			Exec(ctx)
		if err != nil {
			return nil, err
		}
	}

	return r.Get(ctx, gid, updatedAttachment.ID)
}

func (r *AttachmentRepo) Delete(ctx context.Context, gid uuid.UUID, id uuid.UUID) error {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.Delete")
	defer span.End()

	// Validate that the attachment belongs to the specified group
	doc, err := r.db.Attachment.Query().
		Where(
			attachment.ID(id),
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
		).
		Only(ctx)
	if err != nil {
		return err
	}

	if isExternalLink(doc.MimeType) {
		return r.db.Attachment.DeleteOneID(id).Exec(ctx)
	}

	all, err := r.db.Attachment.Query().Where(attachment.Path(doc.Path)).All(ctx)
	if err != nil {
		return err
	}
	// If this is the last attachment for this path, delete the file
	if len(all) == 1 {
		// Only follow the thumbnail edge to a row whose blob lives under this
		// group's prefix. The attachment_thumbnail FK is id-only, so a row
		// that was linked to another group's thumbnail (e.g. via a crafted
		// import) must not be able to delete that group's blob or row.
		thumb, err := doc.QueryThumbnail().
			Where(attachment.PathHasPrefix(gid.String() + "/")).
			First(ctx)
		if err != nil && !ent.IsNotFound(err) {
			log.Err(err).Msg("failed to query thumbnail for attachment")
			return err
		}
		if thumb != nil {
			// If any other attachment row still points at this thumbnail,
			// just unlink ours and leave the shared row and blob alone.
			others, err := r.db.Attachment.Query().
				Where(
					attachment.IDNEQ(doc.ID),
					func(s *entsql.Selector) {
						s.Where(entsql.EQ(s.C(attachment.ThumbnailColumn), thumb.ID))
					},
				).
				Count(ctx)
			if err != nil {
				return err
			}
			if others > 0 {
				_ = doc.Update().SetNillableThumbnailID(nil).SaveX(ctx)
				thumb = nil
			}
		}
		if thumb != nil {
			thumbBucket, err := blob.OpenBucket(ctx, r.GetConnString())
			if err != nil {
				log.Err(err).Msg("failed to open bucket for thumbnail deletion")
				return err
			}
			err = thumbBucket.Delete(ctx, r.fullPath(thumb.Path))
			if err != nil {
				return err
			}
			_ = doc.Update().SetNillableThumbnailID(nil).SaveX(ctx)
			_ = thumb.Update().SetNillableThumbnailID(nil).SaveX(ctx)
			err = r.db.Attachment.DeleteOneID(thumb.ID).Exec(ctx)
			if err != nil {
				return err
			}
		}
		bucket, err := blob.OpenBucket(ctx, r.GetConnString())
		if err != nil {
			log.Err(err).Msg("failed to open bucket")
			return err
		}
		defer func(bucket *blob.Bucket) {
			err := bucket.Close()
			if err != nil {
				log.Err(err).Msg("failed to close bucket")
			}
		}(bucket)
		err = bucket.Delete(ctx, r.fullPath(doc.Path))
		if err != nil {
			return err
		}
	}

	return r.db.Attachment.DeleteOneID(id).Exec(ctx)
}

func (r *AttachmentRepo) Rename(ctx context.Context, gid uuid.UUID, id uuid.UUID, title string) (*ent.Attachment, error) {
	// Validate that the attachment belongs to the specified group
	_, err := r.db.Attachment.Query().
		Where(
			attachment.ID(id),
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
		).
		Only(ctx)
	if err != nil {
		return nil, err
	}

	return r.db.Attachment.UpdateOneID(id).SetTitle(title).Save(ctx)
}

// ErrThumbnailNotSupported is returned by CreateThumbnail for a file that no
// thumbnail is made for, such as a PDF. This is expected for documents, so
// callers log it at debug level, not as an error.
var ErrThumbnailNotSupported = errors.New("file type is not supported for thumbnail creation")

//nolint:gocyclo
func (r *AttachmentRepo) CreateThumbnail(ctx context.Context, groupId, attachmentId uuid.UUID, title string, path string) error {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateThumbnail")
	defer span.End()

	log.Debug().Msg("starting thumbnail creation")
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	// Always end the transaction, whatever the return path
	// After a successful Commit this is a no-op (returns sql.ErrTxDone)
	defer func() { _ = tx.Rollback() }()
	// If there is an error during file creation rollback the database
	defer func() {
		if v := recover(); v != nil {
			err := tx.Rollback()
			if err != nil {
				return
			}
		}
	}()

	log.Debug().Msg("set initial database transaction")
	att := tx.Attachment.Create().
		SetID(uuid.New()).
		SetTitle(fmt.Sprintf("%s-thumb", title)).
		SetType("thumbnail")

	log.Debug().Msg("opening original file")
	bucket, err := blob.OpenBucket(ctx, r.GetConnString())
	if err != nil {
		log.Err(err).Msg("failed to open bucket")
		err := tx.Rollback()
		if err != nil {
			return err
		}
		return err
	}
	defer func(bucket *blob.Bucket) {
		err := bucket.Close()
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return
			}
			log.Err(err).Msg("failed to close bucket")
		}
	}(bucket)

	origFile, err := bucket.Open(r.fullPath(path))
	if err != nil {
		err := tx.Rollback()
		if err != nil {
			return err
		}
		return err
	}
	defer func(file fs.File) {
		err := file.Close()
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return
			}
			log.Err(err).Msg("failed to close file")
		}
	}(origFile)

	log.Debug().Msg("stat original file for file size")
	stats, err := origFile.Stat()
	if err != nil {
		err := tx.Rollback()
		if err != nil {
			return err
		}
		log.Err(err).Msg("failed to stat original file")
		return err
	}

	if stats.Size() > 100*1024*1024 {
		return fmt.Errorf("original file %s is too large to create a thumbnail", title)
	}

	log.Debug().Msg("reading original file content")
	// Use LimitReader as a safety measure to prevent reading more than 100MB
	// even if the stat size is incorrect or tampered
	limitedReader := io.LimitReader(origFile, 100*1024*1024)
	contentBytes, err := io.ReadAll(limitedReader)
	if err != nil {
		err := tx.Rollback()
		if err != nil {
			return err
		}
		log.Err(err).Msg("failed to read original file content")
		return err
	}

	log.Debug().Msg("detecting content type of original file")
	contentType := http.DetectContentType(contentBytes[:min(512, len(contentBytes))])

	if contentType == "application/octet-stream" {
		switch {
		case strings.HasSuffix(title, ".heic") || strings.HasSuffix(title, ".heif"):
			contentType = "image/heic"
		case strings.HasSuffix(title, ".avif"):
			contentType = "image/avif"
		case strings.HasSuffix(title, ".jxl"):
			contentType = "image/jxl"
		}
	}

	// Read the declared dimensions before decoding. Decoded memory scales with
	// width*height, which the file header sets independently of the compressed
	// size, so a sub-megabyte image can otherwise force a multi-gigabyte
	// allocation and take the whole process down.
	if err := checkThumbnailSourceDimensions(contentType, contentBytes, r.thumbnail.MaxPixels); err != nil {
		log.Warn().Err(err).Str("title", title).Msg("skipping thumbnail creation")
		if rbErr := tx.Rollback(); rbErr != nil {
			return rbErr
		}
		return err
	}

	// Pre-read orientation once for all image types that support it
	// This avoids re-decoding the metadata for each image type
	var orientation uint16 = 1 // Default orientation
	if contentType != "image/avif" && contentType != "image/jxl" {
		imageMeta, err := imagemeta.Decode(bytes.NewReader(contentBytes))
		if err == nil {
			// imagemeta v1 groups the primary image tags under IFD0 rather than
			// exposing Orientation directly on Exif.
			orientation = uint16(imageMeta.IFD0.Orientation)
		}
		// If error, just use default orientation (1)
	}

	switch {
	case isImageFile(contentType):
		log.Debug().Msg("creating thumbnail for image file")
		img, _, err := image.Decode(bytes.NewReader(contentBytes))
		if err != nil {
			log.Err(err).Msg("failed to decode image file")
			err := tx.Rollback()
			if err != nil {
				log.Err(err).Msg("failed to rollback transaction")
				return err
			}
			return err
		}
		uploadResult, err := r.processThumbnailFromImage(ctx, groupId, img, title, orientation)
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		att.SetPath(uploadResult.Path)
	case contentType == "image/webp":
		log.Debug().Msg("creating thumbnail for webp file")
		img, err := webp.Decode(bytes.NewReader(contentBytes))
		if err != nil {
			log.Err(err).Msg("failed to decode webp image")
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		uploadResult, err := r.processThumbnailFromImage(ctx, groupId, img, title, orientation)
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		att.SetPath(uploadResult.Path)
	case contentType == "image/avif":
		log.Debug().Msg("creating thumbnail for avif file")
		img, err := avif.Decode(bytes.NewReader(contentBytes))
		if err != nil {
			log.Err(err).Msg("failed to decode avif image")
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		uploadResult, err := r.processThumbnailFromImage(ctx, groupId, img, title, uint16(1))
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		att.SetPath(uploadResult.Path)
	case contentType == "image/heic" || contentType == "image/heif":
		log.Debug().Msg("creating thumbnail for heic file")
		img, err := heic.Decode(bytes.NewReader(contentBytes))
		if err != nil {
			log.Err(err).Msg("failed to decode avif image")
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		uploadResult, err := r.processThumbnailFromImage(ctx, groupId, img, title, orientation)
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		att.SetPath(uploadResult.Path)
	case contentType == "image/jxl":
		log.Debug().Msg("creating thumbnail for jpegxl file")
		img, err := jpegxl.Decode(bytes.NewReader(contentBytes))
		if err != nil {
			log.Err(err).Msg("failed to decode avif image")
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		uploadResult, err := r.processThumbnailFromImage(ctx, groupId, img, title, uint16(1))
		if err != nil {
			err := tx.Rollback()
			if err != nil {
				return err
			}
			return err
		}
		att.SetPath(uploadResult.Path)
	default:
		return fmt.Errorf("%w: %s (or document thumbnails are disabled)", ErrThumbnailNotSupported, title)
	}

	att.SetMimeType("image/webp")

	log.Debug().Msg("saving thumbnail attachment to database")
	thumbnail, err := att.Save(ctx)
	if err != nil {
		return err
	}

	_, err = tx.Attachment.UpdateOneID(attachmentId).SetThumbnail(thumbnail).Save(ctx)
	if err != nil {
		return err
	}

	log.Debug().Msg("finishing thumbnail creation transaction")
	if err := tx.Commit(); err != nil {
		log.Err(err).Msg("failed to commit transaction")
		return err
	}
	return nil
}

func (r *AttachmentRepo) CreateMissingThumbnails(ctx context.Context, groupId uuid.UUID) (int, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.CreateMissingThumbnails")
	defer span.End()

	attachments, err := r.db.Attachment.Query().
		Where(
			attachment.HasEntityWith(entity.HasGroupWith(group.ID(groupId))),
			attachment.TypeNEQ("thumbnail"),
		).
		All(ctx)
	if err != nil {
		return 0, err
	}

	pubsubString, err := utils.GenerateSubPubConn(r.pubSubConn, "thumbnails")
	if err != nil {
		log.Err(err).Msg("failed to generate pubsub connection string")
	}
	topic, err := pubsub.OpenTopic(ctx, pubsubString)
	if err != nil {
		log.Err(err).Msg("failed to open pubsub topic")
	}

	count := 0
	for _, attachment := range attachments {
		if r.thumbnail.Enabled {
			if !attachment.QueryThumbnail().ExistX(ctx) {
				if count > 0 && count%100 == 0 {
					time.Sleep(2 * time.Second)
				}
				err = topic.Send(ctx, &pubsub.Message{
					Body: []byte(fmt.Sprintf("attachment_created:%s", attachment.ID.String())),
					Metadata: map[string]string{
						"group_id":      groupId.String(),
						"attachment_id": attachment.ID.String(),
						"title":         attachment.Title,
						"path":          attachment.Path,
					},
				})
				if err != nil {
					log.Err(err).Msg("failed to send message to topic")
					continue
				} else {
					count++
				}
			}
		}
	}

	return count, nil
}

// UploadResult contains the results of uploading a file
type UploadResult struct {
	Path        string
	ContentType string
}

func (r *AttachmentRepo) UploadFile(ctx context.Context, itemGroup *ent.Group, doc ItemCreateAttachment) (UploadResult, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.UploadFile")
	defer span.End()

	// Prepare for the hashing of the file contents
	hashOut := make([]byte, 32)

	// Use a buffer to store content for blake3 key derivation and storage
	// While buffering, we compute MD5 and blake3 hashes in parallel for efficiency
	buf := new(bytes.Buffer)

	// Create hash writers
	blake3Hasher := blake3.New()
	md5Hasher := md5.New()

	// Use MultiWriter to write to buffer and both hashers simultaneously
	multiWriter := io.MultiWriter(buf, blake3Hasher, md5Hasher)

	_, err := io.Copy(multiWriter, doc.Content)
	if err != nil {
		log.Err(err).Msg("failed to read file content")
		return UploadResult{}, err
	}

	// Now the buffer contains all the data, and streaming hashes are computed
	contentBytes := buf.Bytes()

	// Derive the blake3 key using the group ID as context
	// Note: DeriveKey requires the full content buffer (not streaming)
	blake3.DeriveKey(itemGroup.ID.String(), contentBytes, hashOut)

	// Write the file to the blob storage bucket which might be a local file system or cloud storage
	bucket, err := blob.OpenBucket(ctx, r.GetConnString())
	if err != nil {
		log.Err(err).Msg("failed to open bucket")
		return UploadResult{}, err
	}
	defer func(bucket *blob.Bucket) {
		err := bucket.Close()
		if err != nil {
			log.Err(err).Msg("failed to close bucket")
		}
	}(bucket)

	contentType := detectContentType(contentBytes)
	options := &blob.WriterOptions{
		ContentType: contentType,
		ContentMD5:  md5Hasher.Sum(nil),
	}
	relativePath := r.path(itemGroup.ID, fmt.Sprintf("%x", hashOut))
	fullPath := r.fullPath(relativePath)
	err = bucket.WriteAll(ctx, fullPath, contentBytes, options)
	if err != nil {
		log.Err(err).Msg("failed to write file to bucket")
		return UploadResult{}, err
	}

	return UploadResult{
		Path:        relativePath,
		ContentType: contentType,
	}, nil
}

// detectContentType is http.DetectContentType plus the phone video containers
// it does not know, such as the QuickTime files an iPhone records.
func detectContentType(data []byte) string {
	head := data[:min(512, len(data))]
	contentType := http.DetectContentType(head)
	if contentType != "application/octet-stream" || len(head) < 12 || string(head[4:8]) != "ftyp" {
		return contentType
	}

	// The major brand of the ISO base media file type box. Anything else that
	// uses the container (HEIC, AVIF, M4A) is left alone.
	switch brand := string(head[8:12]); {
	case brand == "qt  ":
		return "video/quicktime"
	case strings.HasPrefix(brand, "3gp"):
		return "video/3gpp"
	case strings.HasPrefix(brand, "3g2"):
		return "video/3gpp2"
	case brand == "M4V ", brand == "isom", brand == "iso2", brand == "mp41", brand == "mp42", brand == "avc1":
		return "video/mp4"
	}

	return contentType
}

// checkThumbnailSourceDimensions reads only the header of an image and rejects it
// when its decoded pixel count exceeds maxPixels. Content types the thumbnail
// worker does not decode are passed through unchanged. maxPixels <= 0 disables
// the check.
func checkThumbnailSourceDimensions(contentType string, data []byte, maxPixels int) error {
	if maxPixels <= 0 {
		return nil
	}

	var (
		cfg image.Config
		err error
	)

	switch {
	case isImageFile(contentType):
		cfg, _, err = image.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/avif":
		cfg, err = avif.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/heic" || contentType == "image/heif":
		cfg, err = heic.DecodeConfig(bytes.NewReader(data))
	case contentType == "image/jxl":
		cfg, err = jpegxl.DecodeConfig(bytes.NewReader(data))
	default:
		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to read image dimensions: %w", err)
	}

	if cfg.Width <= 0 || cfg.Height <= 0 {
		return fmt.Errorf("image has invalid dimensions %dx%d", cfg.Width, cfg.Height)
	}

	if int64(cfg.Width)*int64(cfg.Height) > int64(maxPixels) {
		return fmt.Errorf("image dimensions %dx%d exceed the %d pixel thumbnail limit", cfg.Width, cfg.Height, maxPixels)
	}

	return nil
}

func isImageFile(mimetype string) bool {
	// Check file extension for image types
	return strings.Contains(mimetype, "image/jpeg") || strings.Contains(mimetype, "image/png") || strings.Contains(mimetype, "image/gif")
}

// calculateThumbnailDimensions calculates new dimensions that preserve aspect ratio
// while fitting within the configured maximum width and height
func calculateThumbnailDimensions(origWidth, origHeight, maxWidth, maxHeight int) (int, int) {
	if origWidth <= maxWidth && origHeight <= maxHeight {
		return origWidth, origHeight
	}

	// Calculate scaling factors for both dimensions
	scaleX := float64(maxWidth) / float64(origWidth)
	scaleY := float64(maxHeight) / float64(origHeight)

	// Use the smaller scaling factor to ensure both dimensions fit
	scale := scaleX
	if scaleY < scaleX {
		scale = scaleY
	}

	newWidth := int(float64(origWidth) * scale)
	newHeight := int(float64(origHeight) * scale)

	// Ensure we don't get zero dimensions
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}

	return newWidth, newHeight
}

// processThumbnailFromImage handles the common thumbnail processing logic after image decoding
// Returns the thumbnail file path or an error
func (r *AttachmentRepo) processThumbnailFromImage(ctx context.Context, groupId uuid.UUID, img image.Image, title string, orientation uint16) (UploadResult, error) {
	ctx, span := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.processThumbnailFromImage")
	defer span.End()

	bounds := img.Bounds()

	_, exifSpan := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.processThumbnailFromImage.exif")
	// Apply EXIF orientation if needed
	if orientation > 1 {
		img = utils.ApplyOrientation(img, orientation)
		bounds = img.Bounds()
	}
	exifSpan.End()

	_, resizeSpan := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.processThumbnailFromImage.resize")
	newWidth, newHeight := calculateThumbnailDimensions(bounds.Dx(), bounds.Dy(), r.thumbnail.Width, r.thumbnail.Height)
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))
	draw.CatmullRom.Scale(dst, dst.Rect, img, img.Bounds(), draw.Over, nil)
	resizeSpan.End()

	_, encodeSpan := otel.Tracer("data").Start(ctx, "repo.AttachmentRepo.processThumbnailFromImage.encode")
	buf := new(bytes.Buffer)
	err := webp.Encode(buf, dst, webp.Options{Quality: 80, Lossless: false})
	if err != nil {
		return UploadResult{}, err
	}
	contentBytes := buf.Bytes()
	encodeSpan.End()

	log.Debug().Msg("uploading thumbnail file")
	// Get the group for uploading the thumbnail
	group, err := r.db.Group.Get(ctx, groupId)
	if err != nil {
		return UploadResult{}, err
	}

	uploadResult, err := r.UploadFile(ctx, group, ItemCreateAttachment{
		Title:   fmt.Sprintf("%s-thumb", title),
		Content: bytes.NewReader(contentBytes),
	})
	if err != nil {
		log.Err(err).Msg("failed to upload thumbnail file")
		return UploadResult{}, err
	}

	return uploadResult, nil
}
