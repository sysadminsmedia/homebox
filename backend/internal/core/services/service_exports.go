package services

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"go.opentelemetry.io/otel"
	"gocloud.dev/blob"
	"gocloud.dev/pubsub"

	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytemplate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/utils"
)

// ExportSchemaVersion is the on-disk version of the export zip layout.
// Bump this when manifest/file shapes change in incompatible ways and import
// can no longer round-trip an older export.
const ExportSchemaVersion = 1

// entitiesTable is the on-disk name of the entities table. Hoisted out of
// the exportTables literal so the same string isn't repeated across every
// FK/scope reference that points back at it.
const entitiesTable = "entities"

// Pubsub topic names used by the export and import workers.
const (
	TopicCollectionExport = "collection_export"
	TopicCollectionImport = "collection_import"
)

// Import limits are absolute process-safety boundaries, independent of the
// configurable compressed request-body allowance. Table rows are streamed,
// so these limits bound both archive expansion and the state retained while
// replaying attacker-controlled JSON.
const (
	maxImportZipEntries            = 100_000
	maxImportCentralDirectoryBytes = 16 << 20
	maxImportUncompressedBytes     = uint64(2 << 30)
	maxImportEntryBytes            = uint64(1 << 30)
	maxImportManifestBytes         = uint64(1 << 20)
	maxImportTableBytes            = uint64(128 << 20)
	maxImportJSONRowBytes          = 4 << 20
	maxImportRowsPerTable          = 100_000
	maxImportRowsTotal             = 250_000
	maxZipExpansionRatio           = uint64(100)
)

// ManifestFile is the name of the manifest entry inside the zip artifact.
const manifestFile = "manifest.json"

// attachmentsDir is the prefix inside the zip for attachment blobs.
const attachmentsDir = "attachments/"

// tableSpec describes how to extract one table's rows scoped to a group, and
// how to handle foreign keys on import.
//
// New fields/columns flow through automatically: export uses SELECT * and
// import builds INSERT from the JSON keys. Adding a new TABLE still requires
// editing this list and (probably) the dependency graph; same for adding a
// new FK column to an existing table that points at another exported table.
//
// Every foreign-key column on an exported table MUST be listed in exactly one
// of groupCols, userCols, fkCols or deferCols. The import introspects the
// destination schema's FK columns and refuses any row carrying a FK column
// that is not covered by the spec, so forgetting to add a new FK here fails
// the import loudly instead of letting an attacker-controlled zip write a raw
// UUID into it. See replayImportRows.
type tableSpec struct {
	// name is the SQL table name.
	name string
	// scope is a SQL WHERE fragment with one ? placeholder for the group ID.
	// Use "" to fetch every row in the table.
	scope string
	// pkCol is the primary-key column name. "" for junction tables that have
	// no single-column PK (e.g. tag_entities).
	pkCol string
	// groupCols are columns whose values are remapped to the destination
	// group_id on import (the various "group_xxx" FK columns).
	groupCols []string
	// userCols are columns whose values are remapped to the importing user
	// (notifiers being the only example).
	userCols []string
	// fkCols are immediate foreign keys: { column → target table }. The
	// import looks each value up in the id map populated by earlier table
	// inserts and substitutes the new id.
	fkCols map[string]string
	// deferCols are foreign keys whose target row may not exist yet at the
	// time this row is inserted (self-references and forward-circular refs).
	// They are nulled on insert and patched in a second pass.
	deferCols map[string]string
	// omitFromExport writes the table as an empty array instead of dumping its
	// rows. Used for per-user secrets that must not reach other group members
	// through a group-wide archive. The table stays in the spec so imports of
	// older archives and group wipes still handle it.
	omitFromExport bool
	// keepOnWipe leaves the table alone when a group is wiped for an import.
	keepOnWipe bool
	// mergeKey is a column that is unique within a group: an imported row
	// whose value the group already has is skipped.
	mergeKey string
	// beforeMerge adjusts a merged row against what the group already has.
	beforeMerge func(ctx context.Context, db sqlQuerier, dialect string, gid uuid.UUID, row map[string]any) error
}

// exportTables defines the export/import schema. Order matters: imports run
// in this order, so each table's non-deferred FK targets must already be
// present.
//
// Why every PK is remapped on import: a real "fresh server" import would
// keep original IDs, but if the user re-imports a backup into the same
// server (or a server that already received this export once), reusing PKs
// causes UNIQUE-constraint violations. Remapping always = simpler invariant.
//
// Self-referential FKs (entities.entity_children,
// entities.entity_location_entities, tags.tag_children,
// attachments.attachment_thumbnail) and forward-circular FKs
// (entity_types.entity_type_default_template,
// entity_templates.entity_template_location) live in deferCols so the first
// INSERT pass can succeed; the second pass patches them with remapped IDs.
//
// Known gap: entity_templates.default_tag_ids is a JSON list of tag UUIDs.
// We do not currently rewrite UUIDs nested inside JSON columns, so that
// reference is lost on import. Templates and tags both still come across
// individually; only the template→tag default association is dropped.
var exportTables = []tableSpec{
	{
		name:      "entity_types",
		scope:     "group_entity_types = ?",
		pkCol:     "id",
		groupCols: []string{"group_entity_types"},
		deferCols: map[string]string{"entity_type_default_template": "entity_templates"},
	},
	{
		name:      "entity_templates",
		scope:     "group_entity_templates = ?",
		pkCol:     "id",
		groupCols: []string{"group_entity_templates"},
		deferCols: map[string]string{"entity_template_location": entitiesTable},
	},
	{
		name:   "template_fields",
		scope:  "entity_template_fields IN (SELECT id FROM entity_templates WHERE group_entity_templates = ?)",
		pkCol:  "id",
		fkCols: map[string]string{"entity_template_fields": "entity_templates"},
	},
	{
		name:      "tags",
		scope:     "group_tags = ?",
		pkCol:     "id",
		groupCols: []string{"group_tags"},
		deferCols: map[string]string{"tag_children": "tags"},
	},
	{
		name:      entitiesTable,
		scope:     "group_entities = ?",
		pkCol:     "id",
		groupCols: []string{"group_entities"},
		fkCols:    map[string]string{"entity_type_entities": "entity_types"},
		deferCols: map[string]string{
			"entity_children":          entitiesTable,
			"entity_location_entities": entitiesTable,
		},
	},
	{
		name:   "entity_fields",
		scope:  "entity_fields IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:  "id",
		fkCols: map[string]string{"entity_fields": entitiesTable},
	},
	{
		name:   "maintenance_entries",
		scope:  "entity_id IN (SELECT id FROM entities WHERE group_entities = ?)",
		pkCol:  "id",
		fkCols: map[string]string{"entity_id": entitiesTable},
	},
	{
		// Two-part scope: the regular attachments owned by an entity in this
		// group, PLUS the thumbnail rows those attachments point at (which
		// have entity_attachments=NULL and are linked only via
		// attachment_thumbnail on the parent). Each ? is the same gid;
		// dumpTable/wipeGroup expand based on placeholder count.
		name: "attachments",
		scope: "entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?)" +
			" OR id IN (SELECT attachment_thumbnail FROM attachments" +
			" WHERE attachment_thumbnail IS NOT NULL" +
			" AND entity_attachments IN (SELECT id FROM entities WHERE group_entities = ?))",
		pkCol:     "id",
		fkCols:    map[string]string{"entity_attachments": entitiesTable},
		deferCols: map[string]string{"attachment_thumbnail": "attachments"},
	},
	{
		name:   "tag_entities",
		scope:  "tag_id IN (SELECT id FROM tags WHERE group_tags = ?)",
		fkCols: map[string]string{"tag_id": "tags", "entity_id": entitiesTable},
	},
	{
		// Notifier URLs embed each member's third-party credentials (SMTP
		// passwords, API tokens) and are only readable by their owner, while any
		// group member can create and download an export. Never export them.
		name:           "notifiers",
		scope:          "group_id = ?",
		pkCol:          "id",
		groupCols:      []string{"group_id"},
		userCols:       []string{"user_id"},
		omitFromExport: true,
	},
	{
		// Valuation history cannot be rebuilt, so an import only ever adds to it.
		name:        "value_snapshots",
		scope:       "group_id = ?",
		pkCol:       "id",
		groupCols:   []string{"group_id"},
		keepOnWipe:  true,
		mergeKey:    "date",
		beforeMerge: demoteSecondAutomaticPoint,
	},
}

// Manifest is the contents of manifest.json inside the export zip.
type Manifest struct {
	SchemaVersion  int            `json:"schemaVersion"`
	ExportedAt     time.Time      `json:"exportedAt"`
	GroupID        uuid.UUID      `json:"groupId"`
	HomeboxVersion string         `json:"homeboxVersion,omitempty"`
	Counts         map[string]int `json:"counts"`
}

// ExportService orchestrates the export and import jobs. It is wired into
// AllServices and invoked by the pubsub workers in app/api/recurring.go.
//
// Every public method takes the requesting tenant's group id and refuses to
// operate on data that does not belong to that group.
type ExportService struct {
	db         *ent.Client
	repos      *repo.AllRepos
	bus        *eventbus.EventBus
	storage    config.Storage
	pubSubConn string
	dialect    string // "sqlite3" or "postgres"

	// topics caches the publisher topic per topic name so it is opened once
	// and reused for the lifetime of the process. Publishers must never call
	// Shutdown on these: the default mem:// driver returns a shared singleton
	// per URL, so shutting it down after one send permanently breaks every
	// later publish until restart (#1592).
	topicsMu sync.Mutex
	topics   map[string]*pubsub.Topic
}

// Enqueue creates a pending Export row for gid and publishes a job to the
// export topic. The actual zip-building happens in the worker.
func (s *ExportService) Enqueue(ctx context.Context, gid uuid.UUID) (repo.ExportOut, error) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.Enqueue")
	defer span.End()

	out, err := s.repos.Exports.Create(ctx, gid)
	if err != nil {
		return out, err
	}

	if err := s.publishExportJob(ctx, gid, out.ID); err != nil {
		resultCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.repos.Exports.FailPendingCollectionExport(resultCtx, gid, out.ID); err != nil && !ent.IsNotFound(err) {
			log.Err(err).Msg("export job: failed to record enqueue failure")
		}
		s.publishMutation(gid)
		return out, err
	}

	s.publishMutation(gid)
	return out, nil
}

// EnqueueImport creates a tracked import row pointing at the zip already
// staged at uploadKey and publishes a job for the worker to pick up. The
// returned row carries the ID the frontend can poll for progress.
// uploadKey must live under "{gid}/imports/" — the worker re-validates
// this before reading.
func (s *ExportService) EnqueueImport(ctx context.Context, gid uuid.UUID, userID uuid.UUID, uploadKey string, sizeBytes int64) (repo.ExportOut, error) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.EnqueueImport")
	defer span.End()

	row, err := s.repos.Exports.CreateImport(ctx, gid, uploadKey, sizeBytes)
	if err != nil {
		return row, err
	}

	if err := s.publishImportJob(ctx, gid, userID, row.ID); err != nil {
		// Mark the row failed so the user sees what happened instead of a
		// permanently-pending entry. Best-effort: if the SetFailed also
		// fails we still return the publish error to the caller.
		_ = s.repos.Exports.SetFailed(ctx, gid, row.ID, "failed to enqueue: "+err.Error())
		return row, err
	}
	return row, nil
}

// IsGroupReadyForImport returns true when gid contains no user-created data
// across any table that wipeGroup will delete. Default locations, tags, and
// the lazily-created "Item"/"Location" entity_types from registration are
// tolerated — the import wipes them before restoring. Any extra rows beyond
// those seed baselines, or any presence in tables that aren't seeded
// (entity_templates, notifiers), blocks the import so a one-click restore
// can't silently destroy work.
//
// The seed-baseline counts are coarse: a user who deletes some default tags
// and then adds the same number of custom tags would pass with a false
// negative. Acceptable trade-off versus adding a per-row "is_seed" flag.
//
// Tables not checked explicitly are covered transitively: template_fields
// require templates; entity_fields/attachments/maintenance_entries/tag_entities
// require entities or tags.
func (s *ExportService) IsGroupReadyForImport(ctx context.Context, gid uuid.UUID) (bool, error) {
	items, err := s.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(false)),
	).Count(ctx)
	if err != nil {
		return false, err
	}
	if items > 0 {
		return false, nil
	}

	locations, err := s.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.HasEntityTypeWith(entitytype.IsLocation(true)),
	).Count(ctx)
	if err != nil {
		return false, err
	}
	if locations > len(defaultLocations()) {
		return false, nil
	}

	tags, err := s.db.Tag.Query().Where(tag.HasGroupWith(group.ID(gid))).Count(ctx)
	if err != nil {
		return false, err
	}
	if tags > len(defaultTags()) {
		return false, nil
	}

	// Entity types are lazily created with names "Item" and "Location" the
	// first time GetDefault is called for each. Anything beyond those two
	// implies a user-customized type.
	const defaultEntityTypeCount = 2
	entityTypes, err := s.db.EntityType.Query().Where(entitytype.HasGroupWith(group.ID(gid))).Count(ctx)
	if err != nil {
		return false, err
	}
	if entityTypes > defaultEntityTypeCount {
		return false, nil
	}

	templates, err := s.db.EntityTemplate.Query().Where(entitytemplate.HasGroupWith(group.ID(gid))).Count(ctx)
	if err != nil {
		return false, err
	}
	if templates > 0 {
		return false, nil
	}

	notifiers, err := s.db.Notifier.Query().Where(notifier.HasGroupWith(group.ID(gid))).Count(ctx)
	if err != nil {
		return false, err
	}
	if notifiers > 0 {
		return false, nil
	}

	return true, nil
}

const (
	exportPendingTimeout = 30 * time.Minute
	exportRunTimeout     = time.Hour
)

// RecoverStaleExports marks abandoned jobs failed so users can delete them
// and retry. A running job gets its full runtime plus a grace period.
func (s *ExportService) RecoverStaleExports(ctx context.Context) error {
	now := time.Now()
	groups, err := s.repos.Exports.FailStaleCollectionExports(
		ctx, now.Add(-exportPendingTimeout), now.Add(-exportRunTimeout-5*time.Minute),
	)
	for _, gid := range groups {
		s.publishMutation(gid)
	}
	return err
}

// RunExport is invoked by the pubsub subscriber when an export job message is
// received. It transitions the row through running → completed/failed and
// uploads the artifact to blob storage.
func (s *ExportService) RunExport(ctx context.Context, exportID, gid uuid.UUID) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.RunExport")
	defer span.End()

	// Start the deadline before claiming the row so it always expires before
	// the recovery task can make the running row deletable.
	jobCtx, cancel := context.WithTimeout(ctx, exportRunTimeout)
	defer cancel()

	if err := s.repos.Exports.ClaimCollectionExport(jobCtx, gid, exportID, collectionExportPath(gid, exportID)); err != nil {
		if !ent.IsNotFound(err) {
			log.Err(err).Stringer("export_id", exportID).Msg("export job: failed to claim")
		}
		return
	}
	s.publishMutation(gid)

	artifactPath, sizeBytes, err := s.buildArtifact(jobCtx, exportID, gid)
	resultCtx, cancelResult := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelResult()
	if err != nil {
		log.Err(err).Stringer("export_id", exportID).Msg("export job: failed")
		if err := s.repos.Exports.SetFailed(resultCtx, gid, exportID, err.Error()); err != nil {
			log.Err(err).Msg("export job: failed to mark failed")
		}
	} else if err := s.repos.Exports.SetCompleted(resultCtx, gid, exportID, artifactPath, sizeBytes); err != nil {
		log.Err(err).Msg("export job: failed to mark completed")
	}
	s.publishMutation(gid)
}

func collectionExportPath(gid, exportID uuid.UUID) string {
	return fmt.Sprintf("%s/exports/%s.zip", gid.String(), exportID.String())
}

// buildArtifact does the actual zip generation: dump every group-scoped
// table to JSON, copy attachment blobs, write manifest, upload to blob
// storage. Returns the blob key and total size.
func (s *ExportService) buildArtifact(ctx context.Context, exportID, gid uuid.UUID) (string, int64, error) {
	tmp, err := os.CreateTemp("", fmt.Sprintf("homebox-export-%s-*.zip", exportID))
	if err != nil {
		return "", 0, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	zw := zip.NewWriter(tmp)

	counts := make(map[string]int)
	dbSql := s.db.Sql()
	for i, spec := range exportTables {
		rows := []map[string]any{}
		if !spec.omitFromExport {
			rows, err = dumpTable(ctx, dbSql, s.dialect, spec, gid)
			if err != nil {
				_ = zw.Close()
				return "", 0, fmt.Errorf("dump %s: %w", spec.name, err)
			}
		}
		counts[spec.name] = len(rows)

		w, err := zw.Create(spec.name + ".json")
		if err != nil {
			_ = zw.Close()
			return "", 0, fmt.Errorf("zip create %s.json: %w", spec.name, err)
		}
		enc := json.NewEncoder(w)
		if err := enc.Encode(rows); err != nil {
			_ = zw.Close()
			return "", 0, fmt.Errorf("zip encode %s.json: %w", spec.name, err)
		}

		// Coarse-grained progress: 0..80% spans the table dumps, 80..95% the
		// attachment copies, 95..100% the upload.
		pct := int(float64(i+1) / float64(len(exportTables)) * 80)
		_ = s.repos.Exports.SetProgress(ctx, gid, exportID, pct)
	}

	// Copy attachment blobs into the zip.
	if err := s.copyAttachmentBlobs(ctx, zw, gid); err != nil {
		_ = zw.Close()
		return "", 0, fmt.Errorf("copy attachments: %w", err)
	}
	_ = s.repos.Exports.SetProgress(ctx, gid, exportID, 95)

	// Manifest last so we know the counts.
	mf := Manifest{
		SchemaVersion: ExportSchemaVersion,
		ExportedAt:    time.Now().UTC(),
		GroupID:       gid,
		Counts:        counts,
	}
	mw, err := zw.Create(manifestFile)
	if err != nil {
		_ = zw.Close()
		return "", 0, fmt.Errorf("zip create manifest: %w", err)
	}
	if err := json.NewEncoder(mw).Encode(mf); err != nil {
		_ = zw.Close()
		return "", 0, fmt.Errorf("zip encode manifest: %w", err)
	}

	if err := zw.Close(); err != nil {
		return "", 0, fmt.Errorf("zip close: %w", err)
	}

	// Upload to blob storage.
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", 0, fmt.Errorf("seek temp: %w", err)
	}
	stat, err := tmp.Stat()
	if err != nil {
		return "", 0, fmt.Errorf("stat temp: %w", err)
	}
	size := stat.Size()

	artifactPath := collectionExportPath(gid, exportID)
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return "", 0, fmt.Errorf("open bucket: %w", err)
	}
	defer func() { _ = bucket.Close() }()

	bw, err := bucket.NewWriter(ctx, s.repos.Attachments.GetFullPath(artifactPath), &blob.WriterOptions{
		ContentType: "application/zip",
	})
	if err != nil {
		return "", 0, fmt.Errorf("blob writer: %w", err)
	}
	if _, err := io.Copy(bw, tmp); err != nil {
		_ = bw.Close()
		return "", 0, fmt.Errorf("blob copy: %w", err)
	}
	if err := bw.Close(); err != nil {
		return "", 0, fmt.Errorf("blob close: %w", err)
	}

	return artifactPath, size, nil
}

// copyAttachmentBlobs streams every attachment blob in the group — including
// thumbnail rows — into the zip under attachments/{attachment_id}. Lookup on
// the import side uses the file's stem (the attachment UUID) via the id map.
//
// Reuses the attachments tableSpec scope so the row dump and the blob copy
// can never disagree about which attachments belong to the group.
func (s *ExportService) copyAttachmentBlobs(ctx context.Context, zw *zip.Writer, gid uuid.UUID) error {
	var spec tableSpec
	for _, t := range exportTables {
		if t.name == "attachments" {
			spec = t
			break
		}
	}

	q := "SELECT id, path FROM attachments WHERE " + rebindPlaceholders(spec.scope, s.dialect)
	args := make([]any, 0, strings.Count(spec.scope, "?"))
	for i := 0; i < cap(args); i++ {
		args = append(args, gid.String())
	}
	rows, err := s.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	type attRef struct{ id, path string }
	var refs []attRef
	for rows.Next() {
		var id, path string
		if err := rows.Scan(&id, &path); err != nil {
			return err
		}
		if path == "" {
			continue
		}
		refs = append(refs, attRef{id: id, path: path})
	}
	if err := rows.Err(); err != nil {
		return err
	}

	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()

	for _, ref := range refs {
		r, err := bucket.NewReader(ctx, s.repos.Attachments.GetFullPath(ref.path), nil)
		if err != nil {
			// Don't fail the whole export for one missing blob; just skip it.
			// On import the attachment row will exist but the blob won't —
			// same end state as a thumbnail-generation failure today.
			log.Warn().Err(err).Str("path", ref.path).Msg("export: attachment blob missing, skipping")
			continue
		}
		w, err := zw.Create(attachmentsDir + ref.id)
		if err != nil {
			_ = r.Close()
			return err
		}
		if _, err := io.Copy(w, r); err != nil {
			_ = r.Close()
			return err
		}
		_ = r.Close()
	}
	return nil
}

// openTopic returns the long-lived publisher topic for name, opening and
// caching it on first use. The topic is reused across publishes and stays
// open for the process lifetime — see the topics field doc for why a
// per-publish Shutdown must not be reintroduced here.
func (s *ExportService) openTopic(ctx context.Context, name string) (*pubsub.Topic, error) {
	s.topicsMu.Lock()
	defer s.topicsMu.Unlock()
	if topic, ok := s.topics[name]; ok {
		return topic, nil
	}
	conn, err := utils.GenerateSubPubConn(s.pubSubConn, name)
	if err != nil {
		return nil, err
	}
	topic, err := pubsub.OpenTopic(ctx, conn)
	if err != nil {
		return nil, err
	}
	if s.topics == nil {
		s.topics = make(map[string]*pubsub.Topic)
	}
	s.topics[name] = topic
	return topic, nil
}

// Shutdown flushes and closes every cached publisher topic. It is called
// once from the app's graceful-shutdown path; publishes after Shutdown
// would reopen topics, so it must only run at service teardown.
func (s *ExportService) Shutdown(ctx context.Context) error {
	s.topicsMu.Lock()
	defer s.topicsMu.Unlock()
	var errs []error
	for name, topic := range s.topics {
		if err := topic.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("shutdown topic %q: %w", name, err))
		}
	}
	s.topics = nil
	return errors.Join(errs...)
}

// publishExportJob sends a message on the export topic.
func (s *ExportService) publishExportJob(ctx context.Context, gid, exportID uuid.UUID) error {
	topic, err := s.openTopic(ctx, TopicCollectionExport)
	if err != nil {
		return err
	}
	return topic.Send(ctx, &pubsub.Message{
		Body: []byte("collection_export:" + exportID.String()),
		Metadata: map[string]string{
			"group_id":  gid.String(),
			"export_id": exportID.String(),
		},
	})
}

// publishImportJob sends a message on the import topic. The worker loads
// the tracked import row by importID, reads the staged upload from blob
// storage at the row's artifact_path, unzips, restores into the group
// identified by gid, then deletes the staged upload.
func (s *ExportService) publishImportJob(ctx context.Context, gid, userID, importID uuid.UUID) error {
	topic, err := s.openTopic(ctx, TopicCollectionImport)
	if err != nil {
		return err
	}
	return topic.Send(ctx, &pubsub.Message{
		Body: []byte("collection_import:" + gid.String()),
		Metadata: map[string]string{
			"group_id":  gid.String(),
			"user_id":   userID.String(),
			"import_id": importID.String(),
		},
	})
}

func (s *ExportService) publishMutation(gid uuid.UUID) {
	if s.bus != nil {
		s.bus.Publish(eventbus.EventExportMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

// dumpTable runs SELECT * for spec.scope and returns each row as a JSON-
// friendly map. UUIDs and JSON-blob columns come back from sqlite as []byte;
// we coerce to string here so json.Marshal does the right thing.
//
// Scope clauses may contain multiple ? placeholders (e.g. for an OR-of-
// subqueries). Each placeholder is filled with the same gid — none of the
// existing scopes need to vary by placeholder.
func dumpTable(ctx context.Context, db *sql.DB, dialect string, spec tableSpec, gid uuid.UUID) ([]map[string]any, error) {
	q := "SELECT * FROM " + spec.name
	var args []any
	if spec.scope != "" {
		q += " WHERE " + rebindPlaceholders(spec.scope, dialect)
		for i := 0; i < strings.Count(spec.scope, "?"); i++ {
			args = append(args, gid.String())
		}
	}
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}

	out := make([]map[string]any, 0)
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(map[string]any, len(cols))
		for i, col := range cols {
			row[col] = normalizeScan(vals[i])
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// normalizeScan converts driver-returned values into JSON-marshallable
// shapes. The two big ones: []byte (UUIDs and JSON blobs in sqlite) becomes
// string, and time.Time stays as time.Time so json.Marshal renders RFC3339.
func normalizeScan(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	default:
		return v
	}
}

// rebindPlaceholders rewrites "?" to "$1", "$2", … for postgres. SQLite uses
// "?" natively. Assumes scope clauses use a single placeholder per occurrence.
func rebindPlaceholders(s, dialect string) string {
	if dialect != "postgres" {
		return s
	}
	var b strings.Builder
	n := 0
	for _, ch := range s {
		if ch == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
			continue
		}
		b.WriteRune(ch)
	}
	return b.String()
}

// =============================================================================
// Import path
// =============================================================================

// RunImport is invoked by the pubsub subscriber when an import job message
// is received. It loads the tracked import row, validates the staged
// upload, asserts the destination group is empty, and replays every row.
// Status/progress on the row drives the polling UI on the frontend.
func (s *ExportService) RunImport(ctx context.Context, gid, userID, importID uuid.UUID) {
	ctx, span := otel.Tracer("services").Start(ctx, "ExportService.RunImport")
	defer span.End()

	row, err := s.repos.Exports.Get(ctx, gid, importID)
	if err != nil {
		log.Err(err).Stringer("import_id", importID).Stringer("gid", gid).Msg("import job: row not found or wrong group")
		return
	}
	if row.Kind != "import" {
		log.Error().Stringer("import_id", importID).Str("kind", row.Kind).Msg("import job: row is not an import, refusing")
		return
	}
	if row.Status != "pending" {
		log.Warn().Stringer("import_id", importID).Str("status", row.Status).Msg("import job: not pending, skipping")
		return
	}
	uploadKey := row.ArtifactPath

	// Hard scope check: refuse anything that doesn't live under the caller's
	// group prefix. Defence in depth — the handler already enforced this.
	prefix := gid.String() + "/imports/"
	if !strings.HasPrefix(uploadKey, prefix) {
		log.Error().Str("upload_key", uploadKey).Stringer("gid", gid).Msg("import job: upload key outside group prefix, refusing")
		_ = s.repos.Exports.SetFailed(ctx, gid, importID, "upload outside group prefix")
		s.publishImportFinished(gid)
		return
	}

	if err := s.repos.Exports.SetRunning(ctx, gid, importID); err != nil {
		log.Err(err).Stringer("import_id", importID).Msg("import job: failed to mark running")
		return
	}
	s.publishImportFinished(gid)

	if err := s.runImport(ctx, gid, userID, importID, uploadKey); err != nil {
		log.Err(err).Stringer("gid", gid).Msg("import job: failed")
		_ = s.repos.Exports.SetFailed(ctx, gid, importID, err.Error())
	} else {
		// On success the upload zip has been fully restored; keep the row
		// size_bytes (set when the upload was staged) and just flip status.
		if err := s.repos.Exports.SetCompleted(ctx, gid, importID, uploadKey, row.SizeBytes); err != nil {
			log.Err(err).Stringer("import_id", importID).Msg("import job: failed to mark completed")
		}
	}

	// Cleanup the staging blob whether the import succeeded or not — keeping
	// it around just lets a second delivery race against the populated DB.
	if err := s.deleteUpload(ctx, uploadKey); err != nil {
		log.Warn().Err(err).Str("upload_key", uploadKey).Msg("import job: failed to clean staging upload")
	}

	s.publishImportFinished(gid)
}

func (s *ExportService) runImport(ctx context.Context, gid, userID, importID uuid.UUID, uploadKey string) error {
	// setProgress is best-effort: a failed status update is logged but never
	// aborts the import itself — progress is observability, not correctness.
	setProgress := func(pct int) {
		if err := s.repos.Exports.SetProgress(ctx, gid, importID, pct); err != nil {
			log.Warn().Err(err).Stringer("import_id", importID).Int("pct", pct).Msg("import job: failed to update progress")
		}
		s.publishImportFinished(gid)
	}

	// Precondition: no items (non-location entities) in this group. Default
	// seeded locations/tags/entity_types are fine; we wipe them below before
	// restoring.
	ready, err := s.IsGroupReadyForImport(ctx, gid)
	if err != nil {
		return fmt.Errorf("import precondition: %w", err)
	}
	if !ready {
		return errors.New("import requires a collection with no items")
	}

	// Stream the upload to a temp file so we can use archive/zip's seek API.
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return fmt.Errorf("open bucket: %w", err)
	}
	defer func() { _ = bucket.Close() }()

	r, err := bucket.NewReader(ctx, s.repos.Attachments.GetFullPath(uploadKey), nil)
	if err != nil {
		return fmt.Errorf("open upload: %w", err)
	}
	defer func() { _ = r.Close() }()

	tmp, err := os.CreateTemp("", "homebox-import-*.zip")
	if err != nil {
		return fmt.Errorf("create temp: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	size, err := io.Copy(tmp, r)
	if err != nil {
		return fmt.Errorf("download upload: %w", err)
	}
	if err := enforceZipEntryLimit(tmp, size, maxImportZipEntries); err != nil {
		return err
	}

	zr, err := zip.NewReader(tmp, size)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}

	if err := enforceZipUncompressedLimit(zr, size); err != nil {
		return err
	}
	readBudget := newImportReadBudget(importUncompressedLimit(size))

	mf, err := readManifest(zr, readBudget)
	if err != nil {
		return fmt.Errorf("read manifest: %w", err)
	}
	if mf.SchemaVersion != ExportSchemaVersion {
		return fmt.Errorf("unsupported schema version %d (this server expects %d)", mf.SchemaVersion, ExportSchemaVersion)
	}
	// Progress budget: 0–5% download + manifest, ~5–80% reserved for the DB
	// phase (reported once after commit because intermediate setProgress
	// calls would deadlock on SQLite — the write tx holds the single
	// writer lock and ent's pool can't take it), 80–95% per-file blob
	// restore, 95–100% finalization.
	setProgress(5)

	// All DB work — the seed wipe, every row insert, and the deferred FK
	// patches — runs in a single tx so the group never sits in a half-imported
	// state. If anything below fails, the deferred Rollback unwinds the wipe
	// too. Blob uploads and bus notifications run only after Commit because
	// (a) blobs are not transactional, and (b) restoreAttachmentBlobs needs to
	// look up rows via the ent client, which uses its own pool and would not
	// see uncommitted writes under Postgres READ COMMITTED.
	tx, err := s.db.Sql().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin import tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Wipe the seeded defaults (locations, tags, entity_types, notifiers,
	// etc.) so the imported collection isn't mixed with the auto-created
	// starter content. The empty-group precondition above guarantees this is
	// safe — there are no user-created items to lose.
	if err := wipeGroup(ctx, tx, s.dialect, gid); err != nil {
		return fmt.Errorf("wipe before import: %w", err)
	}

	idMap, kept, err := s.replayImportRows(ctx, tx, zr, readBudget, gid, userID, mf.GroupID)
	if err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit import: %w", err)
	}
	setProgress(80)

	// Restore attachment blobs. The zip names them attachments/{old_uuid};
	// look up the new attachment row through the id map. Must run post-commit
	// because the lookup goes through the ent client, which uses a different
	// connection than our tx.
	blobProgress := func(done, total int) {
		if total <= 0 {
			return
		}
		setProgress(80 + int(float64(done)/float64(total)*15))
	}
	if err := s.restoreAttachmentBlobs(ctx, zr, readBudget, idMap["attachments"], blobProgress); err != nil {
		// The tx is already committed, so a partial blob restore leaves rows
		// pointing at blobs that don't exist on disk and — because
		// IsGroupReadyForImport rejects non-empty groups — blocks any retry.
		// Successfully uploaded blobs are left on disk; on retry the same
		// content hashes will write to the same paths.
		s.undoImport(ctx, gid, kept)
		return fmt.Errorf("restore attachments: %w", err)
	}
	setProgress(95)

	// Notify the frontend that lots of things just appeared.
	if s.bus != nil {
		s.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: gid})
		s.bus.Publish(eventbus.EventTagMutation, eventbus.GroupMutationEvent{GID: gid})
	}
	return nil
}

// undoImport takes a group back to its pre-import (empty) state after an import
// failed with its rows already committed. History the group had before stays.
// It ignores the job's cancellation, which may be why the import failed.
func (s *ExportService) undoImport(ctx context.Context, gid uuid.UUID, kept []keptRow) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()

	if err := wipeGroup(ctx, s.db.Sql(), s.dialect, gid); err != nil {
		log.Err(err).Stringer("gid", gid).Msg("import job: blob restore failed and rollback wipe also failed; group left in partially imported state")
	}
	if err := deleteKeptRows(ctx, s.db.Sql(), s.dialect, kept); err != nil {
		log.Err(err).Stringer("gid", gid).Msg("import job: could not remove the rows merged by the failed import")
	}
}

// restoreAttachmentBlobs iterates attachments/* in the zip and writes each
// file to blob storage at the path recorded on the matching attachment row.
// Filenames in the zip use the source-side attachment UUID; idMap translates
// to the new UUID assigned during the row import. The optional onProgress
// callback is invoked after each blob is written so the import row's
// progress field stays current during what can be the slowest phase of a
// restore.
func (s *ExportService) restoreAttachmentBlobs(ctx context.Context, zr *zip.Reader, readBudget *importReadBudget, idMap map[string]string, onProgress func(done, total int)) error {
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()

	// Pre-count blob entries so onProgress can report a meaningful ratio.
	total := 0
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, attachmentsDir) && !f.FileInfo().IsDir() {
			total++
		}
	}
	done := 0

	for _, f := range zr.File {
		if !strings.HasPrefix(f.Name, attachmentsDir) || f.FileInfo().IsDir() {
			continue
		}
		oldIDStr := strings.TrimPrefix(f.Name, attachmentsDir)
		newIDStr, ok := idMap[oldIDStr]
		if !ok {
			log.Warn().Str("name", f.Name).Msg("import: no attachment row matches blob, skipping")
			continue
		}
		id, err := uuid.Parse(newIDStr)
		if err != nil {
			log.Warn().Str("name", f.Name).Msg("import: remapped attachment id is not a uuid")
			continue
		}
		att, err := s.db.Attachment.Get(ctx, id)
		if err != nil {
			log.Warn().Err(err).Stringer("attachment_id", id).Msg("import: attachment row missing for blob")
			continue
		}
		zf, err := readBudget.open(f, maxImportEntryBytes)
		if err != nil {
			return err
		}
		w, err := bucket.NewWriter(ctx, s.repos.Attachments.GetFullPath(att.Path), &blob.WriterOptions{
			ContentType: att.MimeType,
		})
		if err != nil {
			_ = zf.Close()
			return err
		}
		if _, err := io.Copy(w, zf); err != nil {
			_ = w.Close()
			_ = zf.Close()
			return err
		}
		if err := w.Close(); err != nil {
			_ = zf.Close()
			return err
		}
		_ = zf.Close()
		done++
		if onProgress != nil {
			onProgress(done, total)
		}
	}
	return nil
}

// deleteUpload removes the staged import zip from blob storage.
func (s *ExportService) deleteUpload(ctx context.Context, uploadKey string) error {
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()
	return bucket.Delete(ctx, s.repos.Attachments.GetFullPath(uploadKey))
}

func (s *ExportService) publishImportFinished(gid uuid.UUID) {
	if s.bus != nil {
		s.bus.Publish(eventbus.EventImportMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

// readManifest pulls and parses manifest.json out of the zip under the same
// actual-byte budget used for tables and attachment blobs.
func readManifest(zr *zip.Reader, readBudget *importReadBudget) (Manifest, error) {
	var mf Manifest
	for _, f := range zr.File {
		if f.Name != manifestFile {
			continue
		}
		r, err := readBudget.open(f, maxImportManifestBytes)
		if err != nil {
			return mf, err
		}
		defer func() { _ = r.Close() }()
		dec := json.NewDecoder(r)
		if err := dec.Decode(&mf); err != nil {
			return mf, err
		}
		if err := requireJSONEOF(dec); err != nil {
			return mf, err
		}
		return mf, nil
	}
	return mf, errors.New("manifest.json missing from zip")
}

// forEachTableJSON streams one table row at a time, tolerating an absent table
// for forward compatibility. A row is captured as bounded raw JSON before it
// is decoded, preventing nested structures from multiplying memory use.
func forEachTableJSON(zr *zip.Reader, readBudget *importReadBudget, name string, fn func(map[string]any) error) (int, error) {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		r, err := readBudget.open(f, maxImportTableBytes)
		if err != nil {
			return 0, err
		}
		defer func() { _ = r.Close() }()

		rowReader := newBoundedJSONReader(r, maxImportJSONRowBytes)
		dec := json.NewDecoder(rowReader)
		start, err := dec.Token()
		if err != nil {
			return 0, err
		}
		if delim, ok := start.(json.Delim); !ok || delim != '[' {
			return 0, errors.New("table JSON must be an array")
		}

		count := 0
		for dec.More() {
			if count >= maxImportRowsPerTable {
				return count, fmt.Errorf("table row count exceeds limit %d", maxImportRowsPerTable)
			}
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return count, err
			}
			if len(raw) > maxImportJSONRowBytes {
				return count, fmt.Errorf("table row exceeds limit %d bytes", maxImportJSONRowBytes)
			}
			row, err := decodeImportRow(raw)
			if err != nil {
				return count, err
			}
			if err := fn(row); err != nil {
				return count, err
			}
			count++
			rowReader.reset()
		}
		end, err := dec.Token()
		if err != nil {
			return count, err
		}
		if delim, ok := end.(json.Delim); !ok || delim != ']' {
			return count, errors.New("table JSON array is not closed")
		}
		if err := requireJSONEOF(dec); err != nil {
			return count, err
		}
		return count, nil
	}
	return 0, nil
}

// decodeImportRow accepts exactly the shape emitted by dumpTable: an object
// whose column values are JSON scalars. JSON-valued database columns are
// exported as strings, so nested arrays or objects are never needed and are
// rejected before recursive decoding can amplify attacker-controlled input.
func decodeImportRow(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("table row must be an object")
	}

	encoded := make(map[string]json.RawMessage)
	if err := json.Unmarshal(trimmed, &encoded); err != nil {
		return nil, err
	}
	row := make(map[string]any, len(encoded))
	for column, valueJSON := range encoded {
		valueJSON = bytes.TrimSpace(valueJSON)
		if len(valueJSON) == 0 {
			return nil, fmt.Errorf("column %q has an empty JSON value", column)
		}
		if valueJSON[0] == '{' || valueJSON[0] == '[' {
			return nil, fmt.Errorf("column %q contains nested JSON", column)
		}
		var value any
		if err := json.Unmarshal(valueJSON, &value); err != nil {
			return nil, fmt.Errorf("decode column %q: %w", column, err)
		}
		row[column] = value
	}
	return row, nil
}

func requireJSONEOF(dec *json.Decoder) error {
	var trailing json.RawMessage
	err := dec.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("unexpected data after JSON value")
}

const maxJSONDecoderReadChunk = 4 << 10

// boundedJSONReader stops json.Decoder while it is still scanning an
// oversized row. Decoder may read one small chunk ahead into the next row;
// the explicit RawMessage length check remains the authoritative row limit.
type boundedJSONReader struct {
	r         io.Reader
	limit     int
	remaining int
}

func newBoundedJSONReader(r io.Reader, limit int) *boundedJSONReader {
	b := &boundedJSONReader{r: r, limit: limit}
	b.reset()
	return b
}

func (r *boundedJSONReader) reset() {
	r.remaining = r.limit + maxJSONDecoderReadChunk
}

func (r *boundedJSONReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, fmt.Errorf("table row exceeds limit %d bytes", r.limit)
	}
	if len(p) > maxJSONDecoderReadChunk {
		p = p[:maxJSONDecoderReadChunk]
	}
	if len(p) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.r.Read(p)
	r.remaining -= n
	return n, err
}

// sqlExecer is the minimal interface used by the import path so the same
// helpers work against a *sql.DB (auto-commit) and a *sql.Tx (transactional
// import). Both stdlib types implement ExecContext with this signature.
type sqlExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// sqlQuerier is the read-side counterpart of sqlExecer, used to introspect the
// destination schema before replaying rows into it.
type sqlQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// sqlExecQuerier can both read and write, as a transaction can.
type sqlExecQuerier interface {
	sqlExecer
	sqlQuerier
}

// boolColumns returns the columns of table that the destination database
// stores as booleans.
//
// Exports are portable across engines and sqlite has no native boolean type:
// it returns int64 0/1 for a BOOLEAN column, which marshals to JSON as 0/1 and
// unmarshals back into a float64. Handing that number to a postgres bool
// column fails outright ("unable to encode 0 into binary format for bool
// (OID 16)"), so a sqlite-sourced backup could never be restored into
// postgres. Normalizing on the import side rather than in the dump means the
// export zips users already hold are repaired too.
func boolColumns(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]struct{}, error) {
	if !isValidSQLIdent(table) {
		return nil, fmt.Errorf("invalid table identifier %q", table)
	}

	query := `SELECT name FROM pragma_table_info(?) WHERE lower(type) IN ('bool', 'boolean')`
	if dialect == "postgres" {
		query = `SELECT column_name FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = $1 AND data_type = 'boolean'`
	}

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
		}
		cols[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("introspect bool columns on %q: %w", table, err)
	}
	return cols, nil
}

// fkColumns returns the columns of table that participate in a foreign-key
// constraint on the destination database. The import uses this to make sure
// every FK column a row carries is one the tableSpec knows how to remap; see
// rejectUnmappedFKColumns.
func fkColumns(ctx context.Context, db sqlQuerier, dialect, table string) (map[string]struct{}, error) {
	if !isValidSQLIdent(table) {
		return nil, fmt.Errorf("invalid table identifier %q", table)
	}

	query := `SELECT "from" FROM pragma_foreign_key_list(?)`
	if dialect == "postgres" {
		query = `SELECT kcu.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage kcu
			  ON kcu.constraint_name = tc.constraint_name
			 AND kcu.constraint_schema = tc.constraint_schema
			 AND kcu.table_name = tc.table_name
			WHERE tc.constraint_type = 'FOREIGN KEY'
			  AND tc.table_schema = current_schema()
			  AND tc.table_name = $1`
	}

	rows, err := db.QueryContext(ctx, query, table)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
	}
	defer func() { _ = rows.Close() }()

	cols := make(map[string]struct{})
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
		}
		cols[name] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("introspect foreign keys on %q: %w", table, err)
	}
	return cols, nil
}

// rejectUnmappedFKColumns fails if row carries a non-null value in a
// foreign-key column that the tableSpec does not remap. insertRow turns
// every JSON key into a column, so without this check a crafted archive
// could set e.g. entities.entity_location_entities to a UUID owned by
// another group and the id-only FK constraint would accept it.
func rejectUnmappedFKColumns(row map[string]any, table string, dbFKCols, knownFKCols map[string]struct{}) error {
	for col := range dbFKCols {
		if _, known := knownFKCols[col]; known {
			continue
		}
		v, present := row[col]
		if !present || v == nil || v == "" {
			continue
		}
		return fmt.Errorf("insert %s: foreign key column %q is not supported by this import and cannot be set", table, col)
	}
	return nil
}

// coerceBoolColumns rewrites the boolean-typed entries of row in place so the
// driver is handed a real bool regardless of how the source engine encoded it.
func coerceBoolColumns(row map[string]any, boolCols map[string]struct{}) error {
	for col := range boolCols {
		v, ok := row[col]
		if !ok || v == nil {
			continue
		}
		b, err := valueToBool(v)
		if err != nil {
			return fmt.Errorf("column %q: %w", col, err)
		}
		row[col] = b
	}
	return nil
}

// valueToBool converts a JSON-decoded export value into a bool. Numbers follow
// the sqlite convention (0 false, anything else true); strings cover engines
// and hand-edited exports that render booleans as "true"/"f"/"1".
func valueToBool(v any) (bool, error) {
	switch x := v.(type) {
	case bool:
		return x, nil
	case float64:
		return x != 0, nil
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return false, fmt.Errorf("cannot interpret %q as a boolean", x.String())
		}
		return f != 0, nil
	case string:
		b, err := strconv.ParseBool(strings.TrimSpace(x))
		if err != nil {
			return false, fmt.Errorf("cannot interpret %q as a boolean", x)
		}
		return b, nil
	default:
		return false, fmt.Errorf("cannot interpret %T as a boolean", v)
	}
}

// keptRow is a row an import added to a table that wipeGroup leaves alone.
type keptRow struct {
	table, pkCol, id string
}

// insertImportRow inserts one archive row, skipping it when spec merges and the
// group already has one with the same mergeKey value. It reports whether the
// row was inserted.
func insertImportRow(ctx context.Context, db sqlExecQuerier, dialect string, spec tableSpec, gid uuid.UUID, row map[string]any) (bool, error) {
	if spec.mergeKey != "" {
		exists, err := rowExists(ctx, db, dialect, spec, gid, row[spec.mergeKey])
		if err != nil || exists {
			return false, err
		}
	}
	if spec.beforeMerge != nil {
		if err := spec.beforeMerge(ctx, db, dialect, gid, row); err != nil {
			return false, err
		}
	}
	return true, insertRow(ctx, db, dialect, spec.name, row)
}

// demoteSecondAutomaticPoint makes an imported automatic history point a fixed
// one when the group already has an automatic point that month. The daily task
// updates only one, so a second would be left looking live.
func demoteSecondAutomaticPoint(ctx context.Context, db sqlQuerier, dialect string, gid uuid.UUID, row map[string]any) error {
	date, _ := row["date"].(string)
	if row["automatic"] != true || len(date) < len("2006-01") {
		return nil
	}
	q := "SELECT 1 FROM value_snapshots WHERE group_id = " + placeholder(dialect, 1) +
		" AND automatic = " + placeholder(dialect, 2) +
		" AND date LIKE " + placeholder(dialect, 3)
	rows, err := db.QueryContext(ctx, q, gid.String(), true, date[:len("2006-01")]+"-%")
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		row["automatic"] = false
	}
	return rows.Err()
}

// deleteKeptRows undoes the merged rows of an import that failed after commit.
func deleteKeptRows(ctx context.Context, db sqlExecer, dialect string, rows []keptRow) error {
	for _, r := range rows {
		// Table and column names come from exportTables, never from the archive.
		q := "DELETE FROM " + quoteIdent(dialect, r.table) +
			" WHERE " + quoteIdent(dialect, r.pkCol) + " = " + placeholder(dialect, 1)
		if _, err := db.ExecContext(ctx, q, r.id); err != nil {
			return fmt.Errorf("delete from %s: %w", r.table, err)
		}
	}
	return nil
}

// rowExists reports whether the group already has a row in spec's table with
// this mergeKey value.
func rowExists(ctx context.Context, db sqlQuerier, dialect string, spec tableSpec, gid uuid.UUID, value any) (bool, error) {
	// Table and column names come from exportTables, never from the archive.
	q := "SELECT 1 FROM " + quoteIdent(dialect, spec.name) +
		" WHERE " + quoteIdent(dialect, spec.groupCols[0]) + " = " + placeholder(dialect, 1) +
		" AND " + quoteIdent(dialect, spec.mergeKey) + " = " + placeholder(dialect, 2)
	rows, err := db.QueryContext(ctx, q, gid.String(), value)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	found := rows.Next()
	return found, rows.Err()
}

// insertRow builds and runs an INSERT for one row's worth of column-value
// pairs. Self-maintaining: every JSON key becomes a column.
func insertRow(ctx context.Context, db sqlExecer, dialect, table string, row map[string]any) error {
	if len(row) == 0 {
		return nil
	}
	// Reject any attacker-shaped identifiers before they reach the SQL
	// builder. Column names flow from JSON keys in an attacker-controlled
	// zip; quoteIdent also escapes embedded quotes, but rejecting up front
	// gives a clear error and keeps the SQL we generate trivial to audit.
	if !isValidSQLIdent(table) {
		return fmt.Errorf("invalid table identifier %q", table)
	}
	cols := make([]string, 0, len(row))
	for k := range row {
		if !isValidSQLIdent(k) {
			return fmt.Errorf("invalid column identifier %q on table %q", k, table)
		}
		cols = append(cols, k)
	}
	// Stable column order so generated SQL is deterministic in tests/logs.
	sortStrings(cols)

	args := make([]any, 0, len(cols))
	placeholders := make([]string, 0, len(cols))
	for i, c := range cols {
		args = append(args, row[c])
		placeholders = append(placeholders, placeholder(dialect, i+1))
	}

	q := fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s)",
		quoteIdent(dialect, table),
		joinQuoted(dialect, cols),
		strings.Join(placeholders, ", "),
	)
	_, err := db.ExecContext(ctx, q, args...)
	return err
}

// placeholder returns the dialect-specific positional placeholder.
func placeholder(dialect string, n int) string {
	if dialect == "postgres" {
		return fmt.Sprintf("$%d", n)
	}
	return "?"
}

// quoteIdent quotes an identifier. Both supported dialects accept double
// quotes around identifiers — including sqlite for reserved words like
// "primary" on the attachments table. Any embedded double-quote is escaped
// per the SQL standard (and shared dialect behavior) by doubling it, so a
// stray quote can never close the identifier and inject SQL. Callers should
// still validate identifiers via isValidSQLIdent for attacker-supplied input;
// this escape is defence-in-depth, not the primary gate.
func quoteIdent(_ string, ident string) string {
	return `"` + strings.ReplaceAll(ident, `"`, `""`) + `"`
}

// isValidSQLIdent returns true if s is a syntactically conservative SQL
// identifier: an ASCII letter or underscore followed by letters, digits, or
// underscores. The import path runs JSON map keys through this before they
// are interpolated as column names, so a hostile export zip cannot smuggle
// SQL into a table name or column list. dumpTable populates these keys from
// rows.Columns(), which only ever returns plain identifiers, so every legit
// key satisfies this check.
func isValidSQLIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z',
			r >= 'A' && r <= 'Z',
			r == '_':
			// always allowed
		case (r >= '0' && r <= '9') && i > 0:
			// digits allowed anywhere except the first character
		default:
			return false
		}
	}
	return true
}

func joinQuoted(dialect string, cols []string) string {
	out := make([]string, len(cols))
	for i, c := range cols {
		out[i] = quoteIdent(dialect, c)
	}
	return strings.Join(out, ", ")
}

// rewriteBlobPath swaps the leading "{srcGid}/" segment of an attachment's
// blob key for "{dstGid}/". Anything else (including paths without that
// prefix) is returned unchanged so we never mangle data that happens to
// already point at the destination, or paths from a future scheme that
// doesn't lead with the gid.
func rewriteBlobPath(path string, srcGid, dstGid uuid.UUID) string {
	prefix := srcGid.String() + "/"
	if !strings.HasPrefix(path, prefix) {
		return path
	}
	return dstGid.String() + "/" + strings.TrimPrefix(path, prefix)
}

// enforceZipEntryLimit parses the central directory without constructing a
// zip.File per record. This runs before zip.NewReader so an archive containing
// hundreds of thousands of empty entries cannot exhaust memory during ZIP
// metadata parsing. The directory itself is bounded for the same reason.
func enforceZipEntryLimit(r io.ReaderAt, size int64, maxEntries int) error {
	directoryOffset, directorySize, declaredEntries, err := zipCentralDirectory(r, size)
	if err != nil {
		return fmt.Errorf("open zip: %w", err)
	}
	if declaredEntries > uint64(maxEntries) {
		return fmt.Errorf("import rejected: zip declares %d entries, exceeds limit %d", declaredEntries, maxEntries)
	}
	if directorySize > maxImportCentralDirectoryBytes {
		return fmt.Errorf("import rejected: zip central directory size %d exceeds limit %d", directorySize, maxImportCentralDirectoryBytes)
	}

	const centralHeaderSize = uint64(46)
	var consumed uint64
	count := 0
	header := make([]byte, centralHeaderSize)
	for consumed < directorySize {
		if directorySize-consumed < centralHeaderSize {
			return errors.New("import rejected: malformed zip central directory")
		}
		if _, err := r.ReadAt(header, directoryOffset+int64(consumed)); err != nil {
			return fmt.Errorf("open zip central directory: %w", err)
		}
		if binary.LittleEndian.Uint32(header[:4]) != 0x02014b50 {
			return errors.New("import rejected: malformed zip central directory entry")
		}
		nameLen := uint64(binary.LittleEndian.Uint16(header[28:30]))
		extraLen := uint64(binary.LittleEndian.Uint16(header[30:32]))
		commentLen := uint64(binary.LittleEndian.Uint16(header[32:34]))
		recordSize := centralHeaderSize + nameLen + extraLen + commentLen
		if recordSize > directorySize-consumed {
			return errors.New("import rejected: malformed zip central directory entry length")
		}
		consumed += recordSize
		count++
		if count > maxEntries {
			return fmt.Errorf("import rejected: zip entry count exceeds limit %d", maxEntries)
		}
	}
	return nil
}

// zipCentralDirectory returns the physical location of the central directory,
// including ZIP64 archives. Its size is read before archive/zip allocates any
// per-entry state; individual records are validated by enforceZipEntryLimit.
func zipCentralDirectory(r io.ReaderAt, size int64) (int64, uint64, uint64, error) {
	const (
		directoryEndLen   = 22
		directory64LocLen = 20
		directory64EndLen = 56
		maxDirectoryTail  = 65 * 1024
	)
	if size < directoryEndLen {
		return 0, 0, 0, zip.ErrFormat
	}

	tailLen := int64(maxDirectoryTail)
	if size < tailLen {
		tailLen = size
	}
	tail := make([]byte, tailLen)
	if _, err := r.ReadAt(tail, size-tailLen); err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, 0, err
	}

	endIndex := -1
	for i := len(tail) - directoryEndLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(tail[i:i+4]) != 0x06054b50 {
			continue
		}
		commentLen := int(binary.LittleEndian.Uint16(tail[i+20 : i+22]))
		if i+directoryEndLen+commentLen <= len(tail) {
			endIndex = i
			break
		}
	}
	if endIndex < 0 {
		return 0, 0, 0, zip.ErrFormat
	}

	endOffset := size - tailLen + int64(endIndex)
	directorySize := uint64(binary.LittleEndian.Uint32(tail[endIndex+12 : endIndex+16]))
	records := uint64(binary.LittleEndian.Uint16(tail[endIndex+10 : endIndex+12]))
	directoryRelativeOffset := binary.LittleEndian.Uint32(tail[endIndex+16 : endIndex+20])
	if records == 0xffff || directorySize == 0xffffffff || directoryRelativeOffset == 0xffffffff {
		locatorOffset := endOffset - directory64LocLen
		if locatorOffset < 0 {
			return 0, 0, 0, zip.ErrFormat
		}
		locator := make([]byte, directory64LocLen)
		if _, err := r.ReadAt(locator, locatorOffset); err != nil {
			return 0, 0, 0, err
		}
		if binary.LittleEndian.Uint32(locator[:4]) != 0x07064b50 ||
			binary.LittleEndian.Uint32(locator[4:8]) != 0 ||
			binary.LittleEndian.Uint32(locator[16:20]) != 1 {
			return 0, 0, 0, zip.ErrFormat
		}
		zip64Offset := binary.LittleEndian.Uint64(locator[8:16])
		if size < directory64EndLen || zip64Offset > uint64(size-directory64EndLen) {
			return 0, 0, 0, zip.ErrFormat
		}
		end64 := make([]byte, directory64EndLen)
		if _, err := r.ReadAt(end64, int64(zip64Offset)); err != nil {
			return 0, 0, 0, err
		}
		if binary.LittleEndian.Uint32(end64[:4]) != 0x06064b50 {
			return 0, 0, 0, zip.ErrFormat
		}
		endOffset = int64(zip64Offset)
		records = binary.LittleEndian.Uint64(end64[32:40])
		directorySize = binary.LittleEndian.Uint64(end64[40:48])
	}
	if directorySize > uint64(endOffset) {
		return 0, 0, 0, zip.ErrFormat
	}
	return endOffset - int64(directorySize), directorySize, records, nil
}

// enforceZipUncompressedLimit rejects zip bombs before any member is opened.
// The ratio remains useful for small uploads, while the absolute archive and
// per-entry ceilings prevent a large configured request allowance from scaling
// the expansion budget without bound. Actual output is independently counted
// by importReadBudget as each accepted member is consumed.
func enforceZipUncompressedLimit(zr *zip.Reader, uploadSize int64) error {
	maxUncompressed := importUncompressedLimit(uploadSize)
	var total uint64
	for _, f := range zr.File {
		if f.UncompressedSize64 > maxImportEntryBytes {
			return fmt.Errorf("import rejected: zip entry %q declares uncompressed size %d, exceeds per-entry limit %d", f.Name, f.UncompressedSize64, maxImportEntryBytes)
		}
		if f.UncompressedSize64 > maxUncompressed-total {
			return fmt.Errorf("import rejected: zip cumulative uncompressed size exceeds limit %d", maxUncompressed)
		}
		total += f.UncompressedSize64
	}
	return nil
}

func importUncompressedLimit(uploadSize int64) uint64 {
	if uploadSize <= 0 {
		return 0
	}
	uploadBytes := uint64(uploadSize)
	if uploadBytes > maxImportUncompressedBytes/maxZipExpansionRatio {
		return maxImportUncompressedBytes
	}
	ratioLimit := uploadBytes * maxZipExpansionRatio
	if ratioLimit < maxImportUncompressedBytes {
		return ratioLimit
	}
	return maxImportUncompressedBytes
}

// importReadBudget counts bytes produced by the decompressor rather than
// trusting attacker-controlled central-directory sizes. Each opened member
// gets an additional type-specific ceiling (manifest, table, or attachment).
type importReadBudget struct {
	remaining uint64
}

func newImportReadBudget(limit uint64) *importReadBudget {
	return &importReadBudget{remaining: limit}
}

func (b *importReadBudget) open(f *zip.File, entryLimit uint64) (io.ReadCloser, error) {
	if f.UncompressedSize64 > entryLimit {
		return nil, fmt.Errorf("import rejected: zip entry %q declares uncompressed size %d, exceeds content limit %d", f.Name, f.UncompressedSize64, entryLimit)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	return &budgetedZipReader{
		ReadCloser:     r,
		name:           f.Name,
		entryRemaining: entryLimit,
		budget:         b,
	}, nil
}

type budgetedZipReader struct {
	io.ReadCloser
	name           string
	entryRemaining uint64
	budget         *importReadBudget
}

func (r *budgetedZipReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	allowed := uint64(len(p))
	if allowed > r.entryRemaining {
		allowed = r.entryRemaining
	}
	if allowed > r.budget.remaining {
		allowed = r.budget.remaining
	}
	if allowed == 0 {
		var probe [1]byte
		n, err := r.ReadCloser.Read(probe[:])
		if n == 0 {
			return 0, err
		}
		if r.entryRemaining == 0 {
			return 0, fmt.Errorf("import rejected: decompressed zip entry %q exceeds content limit", r.name)
		}
		return 0, errors.New("import rejected: actual cumulative uncompressed size exceeds limit")
	}

	n, err := r.ReadCloser.Read(p[:int(allowed)])
	r.entryRemaining -= uint64(n)
	r.budget.remaining -= uint64(n)
	return n, err
}

// specFKCols returns the foreign key columns that the import spec remaps.
// Rejecting other foreign key columns prevents references to another group's rows.
func specFKCols(spec tableSpec) map[string]struct{} {
	out := make(map[string]struct{})
	for _, c := range spec.groupCols {
		out[c] = struct{}{}
	}
	for _, c := range spec.userCols {
		out[c] = struct{}{}
	}
	for c := range spec.fkCols {
		out[c] = struct{}{}
	}
	for c := range spec.deferCols {
		out[c] = struct{}{}
	}
	return out
}

// replayImportRows reads each table file from the zip, regenerates every PK,
// remaps group/user/FK columns, rewrites attachment blob paths from the source
// gid prefix to the destination, and inserts the row into tx. Self-referential
// and forward-circular FKs are stashed and patched in a second pass so the
// first INSERT can succeed before the referenced row exists. Returns
// idMap[table][oldID]=newID so the post-commit blob restore can resolve
// attachment file names back to the just-inserted rows.
func (s *ExportService) replayImportRows(ctx context.Context, tx *sql.Tx, zr *zip.Reader, readBudget *importReadBudget, gid, userID, srcGroupID uuid.UUID) (map[string]map[string]string, []keptRow, error) {
	idMap := make(map[string]map[string]string)
	rememberID := func(table, oldID, newID string) {
		if _, ok := idMap[table]; !ok {
			idMap[table] = make(map[string]string)
		}
		idMap[table][oldID] = newID
	}

	// remapFK substitutes an old FK value with its remapped new value. A
	// value that is not in the id map is a hard error: every row an export
	// can legitimately reference lives in the same zip, so an unknown id can
	// only come from a hand-crafted archive. Passing the original value
	// through would let it satisfy the DB FK constraint against a row owned
	// by a different group (the FKs are id-only, with no group component),
	// which is a cross-tenant write.
	remapFK := func(target string, v any) (any, error) {
		if v == nil {
			return nil, nil
		}
		if fmt.Sprint(v) == "" {
			return nil, nil
		}
		s, err := normalizeImportUUID(v)
		if err != nil {
			return nil, fmt.Errorf("foreign key is not a UUID: %w", err)
		}
		if mapping, ok := idMap[target]; ok {
			if newID, found := mapping[s]; found {
				return newID, nil
			}
		}
		return nil, fmt.Errorf("foreign key %q references a %s row that is not part of this export", s, target)
	}

	type deferredUpdate struct {
		table, col, newID, oldFKValue, targetTable string
	}
	var deferred []deferredUpdate
	var kept []keptRow
	totalRows := 0

	for _, spec := range exportTables {
		var boolCols, dbFKCols, knownFKCols map[string]struct{}
		initialized := false
		_, err := forEachTableJSON(zr, readBudget, spec.name+".json", func(row map[string]any) error {
			if totalRows >= maxImportRowsTotal {
				return fmt.Errorf("import row count exceeds limit %d", maxImportRowsTotal)
			}
			totalRows++
			// Introspect lazily and once per non-empty table. The shape is fixed
			// for the whole file even though rows are now decoded one at a time.
			if !initialized {
				var err error
				boolCols, err = boolColumns(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				dbFKCols, err = fkColumns(ctx, tx, s.dialect, spec.name)
				if err != nil {
					return err
				}
				knownFKCols = specFKCols(spec)
				initialized = true
			}
			if err := rejectUnmappedFKColumns(row, spec.name, dbFKCols, knownFKCols); err != nil {
				return err
			}
			if err := coerceBoolColumns(row, boolCols); err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			newID, err := remapImportRow(row, spec, gid, userID, srcGroupID, remapFK, rememberID)
			if err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			for col, target := range spec.deferCols {
				if v, ok := row[col]; ok && v != nil && v != "" {
					if newID != "" {
						oldFKValue, err := normalizeImportUUID(v)
						if err != nil {
							return fmt.Errorf("insert %s: column %q is not a UUID: %w", spec.name, col, err)
						}
						deferred = append(deferred, deferredUpdate{
							table:       spec.name,
							col:         col,
							newID:       newID,
							oldFKValue:  oldFKValue,
							targetTable: target,
						})
					}
					row[col] = nil
				}
			}
			inserted, err := insertImportRow(ctx, tx, s.dialect, spec, gid, row)
			if err != nil {
				return fmt.Errorf("insert %s: %w", spec.name, err)
			}
			if inserted && spec.keepOnWipe {
				kept = append(kept, keptRow{table: spec.name, pkCol: spec.pkCol, id: newID})
			}
			return nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("read %s.json: %w", spec.name, err)
		}
	}

	// Apply deferred updates (self-referential and forward-circular FKs).
	for _, d := range deferred {
		newFK, err := remapFK(d.targetTable, d.oldFKValue)
		if err != nil {
			return nil, nil, fmt.Errorf("deferred update %s.%s: %w", d.table, d.col, err)
		}
		q := fmt.Sprintf("UPDATE %s SET %s = %s WHERE id = %s",
			d.table, d.col, placeholder(s.dialect, 1), placeholder(s.dialect, 2))
		if _, err := tx.ExecContext(ctx, q, newFK, d.newID); err != nil {
			return nil, nil, fmt.Errorf("deferred update %s.%s: %w", d.table, d.col, err)
		}
	}

	return idMap, kept, nil
}

// remapImportRow rewrites a single row in place: regenerates its PK, swaps
// group/user/FK columns, and validates+rewrites attachment blob paths from
// the source gid prefix to the destination gid. Returns the new PK (empty
// for junction tables with no pkCol) so the caller can record deferred FK
// updates against it.
func remapImportRow(
	row map[string]any,
	spec tableSpec,
	gid, userID, srcGroupID uuid.UUID,
	remapFK func(target string, v any) (any, error),
	rememberID func(table, oldID, newID string),
) (string, error) {
	var newID string
	if spec.pkCol != "" {
		if v, ok := row[spec.pkCol]; ok && v != nil {
			old, err := normalizeImportUUID(v)
			if err != nil {
				return "", fmt.Errorf("column %q is not a UUID: %w", spec.pkCol, err)
			}
			newID = uuid.NewString()
			row[spec.pkCol] = newID
			rememberID(spec.name, old, newID)
		}
	}
	for _, col := range spec.groupCols {
		if _, ok := row[col]; ok {
			row[col] = gid.String()
		}
	}
	for _, col := range spec.userCols {
		if _, ok := row[col]; ok {
			row[col] = userID.String()
		}
	}
	for col, target := range spec.fkCols {
		if v, ok := row[col]; ok {
			newV, err := remapFK(target, v)
			if err != nil {
				return "", fmt.Errorf("column %q: %w", col, err)
			}
			row[col] = newV
		}
	}
	// Attachment paths are "{group_id}/documents/{hash}"; rewrite the source
	// gid prefix to the destination so the row points at where we will
	// actually upload the blob and so cascade-cleanup on group delete sweeps
	// it correctly.
	//
	// The zip is attacker-controlled (an admin imports a file they
	// uploaded). Without validation, a crafted path like
	// "{srcGid}/documents/../../etc/foo" would survive rewriteBlobPath
	// (it only swaps the gid prefix) and reach the blob writer; the
	// fileblob backend doesn't resolve ".." segments. Validate the
	// source shape strictly, then re-validate the result.
	if spec.name == "attachments" {
		if err := rewriteAttachmentPath(row, srcGroupID, gid); err != nil {
			return "", err
		}
	}
	return newID, nil
}

func normalizeImportUUID(v any) (string, error) {
	id, err := uuid.Parse(fmt.Sprint(v))
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// rewriteAttachmentPath validates the attachment row's path column, swaps
// the source gid prefix for the destination gid, and re-validates the
// result. Mutates row in place.
func rewriteAttachmentPath(row map[string]any, srcGroupID, dstGroupID uuid.UUID) error {
	v, ok := row["path"]
	if !ok {
		return fmt.Errorf("attachment row missing path column")
	}
	str, ok := v.(string)
	if !ok || str == "" {
		return fmt.Errorf("attachment row has empty/non-string path")
	}
	cleanPath := path.Clean(str)
	srcPrefix := srcGroupID.String() + "/documents/"
	if !strings.HasPrefix(cleanPath, srcPrefix) {
		return fmt.Errorf("attachment path %q does not live under source group's documents prefix", str)
	}
	newPath := rewriteBlobPath(cleanPath, srcGroupID, dstGroupID)
	dstPrefix := dstGroupID.String() + "/documents/"
	if !strings.HasPrefix(newPath, dstPrefix) {
		return fmt.Errorf("rewritten attachment path %q escapes destination group's documents prefix", newPath)
	}
	row["path"] = newPath
	return nil
}

// wipeGroup deletes every group-scoped row in the export table list, in
// reverse dependency order. Used before an import so the seeded
// defaults don't pollute the restored collection.
//
// Reusing exportTables means new tables are wiped automatically once they're
// added to the export schema — no separate list to keep in sync.
func wipeGroup(ctx context.Context, db sqlExecer, dialect string, gid uuid.UUID) error {
	for i := len(exportTables) - 1; i >= 0; i-- {
		spec := exportTables[i]
		if spec.scope == "" || spec.keepOnWipe {
			continue
		}
		q := "DELETE FROM " + quoteIdent(dialect, spec.name) +
			" WHERE " + rebindPlaceholders(spec.scope, dialect)
		args := make([]any, 0, strings.Count(spec.scope, "?"))
		for j := 0; j < cap(args); j++ {
			args = append(args, gid.String())
		}
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("wipe %s: %w", spec.name, err)
		}
	}
	return nil
}

// sortStrings is a tiny inlined sort to keep the file dependency-light.
func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
