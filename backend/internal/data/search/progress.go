package search

import (
	"context"

	entsql "entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// IndexProgress reports only the requesting collection's current index, not
// provider credentials, documents, queries, or other collections' activity.
type IndexProgress struct {
	Enabled      bool        `json:"enabled"`
	Experimental bool        `json:"experimental"`
	Text         IndexCounts `json:"text"`
	Photos       IndexCounts `json:"photos"`
}

type IndexCounts struct {
	Enabled  bool `json:"enabled"`
	Total    int  `json:"total"`
	Indexed  int  `json:"indexed"`
	Stale    int  `json:"stale"`
	NoSignal int  `json:"noSignal"`
	Ready    bool `json:"ready"`
}

type indexDocument struct {
	id       uuid.UUID
	text     string
	identity string
	hash     string
}

// Share the exact fingerprint with ReindexGroup so edits, model switches and
// profile changes cannot be counted as completed work for the current index.
func (e *EmbeddingEngine) indexDocument(row *ent.Entity, byID map[uuid.UUID]*ent.Entity, docs map[uuid.UUID]experimentalDoc) indexDocument {
	text := buildEmbeddingText(row, buildLocationPath(row, byID, false, nil))
	identity := ""
	if e.experimental {
		doc := docs[row.ID]
		identity, text = doc.identity, doc.detail
		if e.recommended {
			text, identity = doc.rich(), ""
		}
	}
	hash := hashEmbeddingText(identity + "\x00" + text)
	if !e.experimental {
		hash = hashEmbeddingText(text)
	}
	return indexDocument{id: row.ID, text: text, identity: identity, hash: hash}
}

// Progress performs local DB reads only. It does not warm the index or call
// any embedding provider, so polling does not incur inference cost.
func (e *EmbeddingEngine) Progress(ctx context.Context, gid uuid.UUID) (IndexProgress, error) {
	out := IndexProgress{Enabled: true, Experimental: e.experimental, Text: IndexCounts{Enabled: true}, Photos: IndexCounts{Enabled: e.robust && e.CrossModalEnabled()}}
	query := e.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid))).Order(ent.Asc(entity.FieldID)).WithTag().WithFields().WithParent().WithEntityType().WithLocation()
	if out.Photos.Enabled {
		query.WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.Where(attachment.TypeEQ(attachment.TypePhoto)).Order(ent.Desc("primary"), ent.Asc("id")).WithThumbnail()
		})
	}
	rows, err := query.All(ctx)
	if err != nil {
		return out, err
	}
	byID := make(map[uuid.UUID]*ent.Entity, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	hashes, err := e.loadExistingHashes(ctx, gid)
	if err != nil {
		return out, err
	}
	var docs map[uuid.UUID]experimentalDoc
	if e.experimental {
		docs, err = e.experimentalDocs(ctx, gid, rows)
		if err != nil {
			return out, err
		}
	}
	out.Text.Total = len(rows)
	for _, row := range rows {
		if hash, ok := hashes[row.ID]; ok {
			if e.indexDocument(row, byID, docs).hash == hash {
				out.Text.Indexed++
			} else {
				out.Text.Stale++
			}
		}
	}
	e.cacheMu.RLock()
	cached := e.cache[gid]
	out.Text.Ready = out.Text.Indexed == out.Text.Total && cached != nil && cached.ready
	e.cacheMu.RUnlock()
	if out.Photos.Enabled {
		out.Photos, err = e.photoProgress(ctx, gid, rows, docs)
	}
	return out, err
}

func (e *EmbeddingEngine) photoProgress(ctx context.Context, gid uuid.UUID, rows []*ent.Entity, docs map[uuid.UUID]experimentalDoc) (IndexCounts, error) {
	out := IndexCounts{Enabled: true}
	// Read the keys and vector lengths in one tenant-scoped query. Do not
	// deserialize the vectors or count obsolete identities/crop settings.
	sel := entsql.Dialect(e.dialect).Select("cache_key").AppendSelectExpr(entsql.Expr("LENGTH(vector)")).From(entsql.Table(groundedTable)).Where(entsql.EQ("group_id", gid))
	q, args := sel.Query()
	cached, err := e.db.Sql().QueryContext(ctx, q, args...)
	if err != nil {
		return out, err
	}
	defer func() { _ = cached.Close() }()
	sizes := map[string]int{}
	for cached.Next() {
		var key string
		var size int
		if err := cached.Scan(&key, &size); err != nil {
			return out, err
		}
		sizes[key] = size
	}
	if err := cached.Err(); err != nil {
		return out, err
	}
	for _, row := range rows {
		// Match the ordinary active item search candidate population.
		if row.Archived || (row.Edges.EntityType != nil && row.Edges.EntityType.IsLocation) {
			continue
		}
		identity := docs[row.ID].rich()
		for _, original := range row.Edges.Attachments[:min(3, len(row.Edges.Attachments))] {
			a := original
			if thumb := original.Edges.Thumbnail; thumb != nil {
				a = thumb
			}
			// link/url is a link attachment, not a locally stored photo.
			if a.Path == "" || a.MimeType == "link/url" {
				continue
			}
			out.Total++
			size, ok := sizes[e.groundedKey(row.ID, original.ID, a.Path, identity)]
			if !ok {
				continue
			}
			if size == 0 {
				out.NoSignal++
			} else if size <= maxGroundedVectorBytes && size%4 == 0 {
				out.Indexed++
			}
		}
	}
	out.Ready = out.Indexed+out.NoSignal == out.Total && out.Total <= maxGroundedEntries
	return out, nil
}
