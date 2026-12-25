package repo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/samber/lo/mutable"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services/reporting/eventbus"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/maintenanceentry"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/predicate"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/search"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func entityTracer() trace.Tracer {
	return otel.Tracer("data")
}

func recordSpanError(span trace.Span, err error) {
	if err == nil {
		return
	}
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}

type EntityRepository struct {
	db          *ent.Client
	bus         *eventbus.EventBus
	attachments *AttachmentRepo
	search      search.Engine
}

type (
	FieldQuery struct {
		Name  string
		Value string
	}

	EntityQuery struct {
		IsLocation       *bool        `json:"isLocation"` // nil=all, true=locations only, false=items only
		Search           string       `json:"search"`
		ImageQuery       []byte       `json:"-"`
		Insured          *bool        `json:"insured"`    // nil=all
		NameBefore       string       `json:"nameBefore"` // only names sorting before this, ignoring case
		SortBy           string       `json:"sortBy"`
		OrderBy          string       `json:"orderBy"`
		OrderDirection   string       `json:"orderDirection"`
		EntityTypeIDs    []uuid.UUID  `json:"entityTypeIds"`
		ParentIDs        []uuid.UUID  `json:"parentIds"`
		TagIDs           []uuid.UUID  `json:"tagIds"`
		ParentItemIDs    []uuid.UUID  `json:"parentItemIds"`
		Fields           []FieldQuery `json:"fields"`
		Page             int
		PageSize         int
		AssetID          AssetID `json:"assetId"`
		MatchAllTags     bool    `json:"matchAllTags"` // require every selected tag (AND) instead of any (OR); ignored when NegateTags is set
		NegateTags       bool    `json:"negateTags"`
		OnlyWithoutPhoto bool    `json:"onlyWithoutPhoto"`
		OnlyWithPhoto    bool    `json:"onlyWithPhoto"`
		IncludeArchived  bool    `json:"includeArchived"`
		OnlyArchived     bool    `json:"onlyArchived"`   // only archived entities; overrides IncludeArchived
		FilterChildren   bool    `json:"filterChildren"` // when true, only return root entities (no parent)
	}

	DuplicateOptions struct {
		CopyMaintenance  bool   `json:"copyMaintenance"`
		CopyAttachments  bool   `json:"copyAttachments"`
		CopyCustomFields bool   `json:"copyCustomFields"`
		CopyPrefix       string `json:"copyPrefix"`
	}

	EntityFieldData struct {
		ID           uuid.UUID  `json:"id,omitempty"`
		Type         string     `json:"type"                validate:"entity_field_type"`
		Name         string     `json:"name"                validate:"required,max_bytes=255"`
		TextValue    string     `json:"textValue"           validate:"max_bytes=500"`
		NumberValue  int        `json:"numberValue"`
		BooleanValue bool       `json:"booleanValue"`
		TimeValue    *FieldTime `json:"timeValue,omitempty" swaggertype:"string"`
	}

	EntityCreate struct {
		ImportRef    string    `json:"-"`
		ParentID     uuid.UUID `json:"parentId"     extensions:"x-nullable"`
		Name         string    `json:"name"         validate:"required,min=1,max=255"`
		Quantity     float64   `json:"quantity"`
		Description  string    `json:"description"  validate:"max=1000"`
		AssetID      AssetID   `json:"-"`
		EntityTypeID uuid.UUID `json:"entityTypeId" extensions:"x-nullable,x-omitempty"`
		// Only needed when ParentID is another item and this lives elsewhere (#1688).
		LocationID uuid.UUID `json:"locationId" extensions:"x-nullable,x-omitempty"`

		// Identifications — optional at create time; populated e.g. by the
		// barcode product-search import flow (#1578).
		ModelNumber  string `json:"modelNumber"  validate:"max=255" extensions:"x-nullable,x-omitempty"`
		Manufacturer string `json:"manufacturer" validate:"max=255" extensions:"x-nullable,x-omitempty"`

		// Edges
		TagIDs []uuid.UUID       `json:"tagIds"`
		Fields []EntityFieldData `json:"fields,omitempty" validate:"dive" extensions:"x-nullable,x-omitempty"`
	}

	EntityUpdate struct {
		WarrantyExpires types.Date `json:"warrantyExpires"`
		// Purchase
		PurchaseDate types.Date `json:"purchaseDate"`
		// Estimated Used-Market Value
		EstimatedMarketValueDate          types.Date `json:"estimatedMarketValueDate"`
		EstimatedMarketValueJustification string     `json:"estimatedMarketValueJustification" validate:"max=1000"`
		// Sold
		SoldDate    types.Date `json:"soldDate"`
		Name        string     `json:"name"        validate:"required,min=1,max=255"`
		Description string     `json:"description" validate:"max=1000"`
		// Identifications
		SerialNumber    string `json:"serialNumber"`
		ModelNumber     string `json:"modelNumber"`
		Manufacturer    string `json:"manufacturer"`
		WarrantyDetails string `json:"warrantyDetails"`
		PurchaseFrom    string `json:"purchaseFrom"    validate:"max=255"`
		SoldTo          string `json:"soldTo"          validate:"max=255"`
		SoldNotes       string `json:"soldNotes"`
		// Extras
		Notes string `json:"notes"`
		// Edges
		TagIDs               []uuid.UUID       `json:"tagIds"`
		Fields               []EntityFieldData `json:"fields"               validate:"dive"`
		AssetID              AssetID           `json:"assetId"              swaggertype:"string"`
		Quantity             float64           `json:"quantity"`
		PurchasePrice        float64           `json:"purchasePrice"        extensions:"x-nullable,x-omitempty"`
		EstimatedMarketValue *float64          `json:"estimatedMarketValue" extensions:"x-nullable,x-omitempty"`
		SoldPrice            float64           `json:"soldPrice"            extensions:"x-nullable,x-omitempty"`
		ParentID             uuid.UUID         `json:"parentId"             extensions:"x-nullable,x-omitempty"`
		// Only needed when ParentID is another item and this lives elsewhere (#1688).
		// Otherwise ParentID carries the location. See resolveLocationOverride.
		LocationID               uuid.UUID `json:"locationId"               extensions:"x-nullable,x-omitempty"`
		ID                       uuid.UUID `json:"id"`
		EntityTypeID             uuid.UUID `json:"entityTypeId"             extensions:"x-nullable,x-omitempty"`
		Insured                  bool      `json:"insured"`
		Archived                 bool      `json:"archived"`
		SyncChildEntityLocations bool      `json:"syncChildEntityLocations"`
		// Warranty
		LifetimeWarranty         bool `json:"lifetimeWarranty"`
		NotifyWarrantyExpiration bool `json:"notifyWarrantyExpiration"`
	}

	EntityPatch struct {
		ID           uuid.UUID   `json:"id"`
		Quantity     *float64    `json:"quantity,omitempty" extensions:"x-nullable,x-omitempty"`
		ImportRef    *string     `json:"-"                  extensions:"x-nullable,x-omitempty"`
		ParentID     uuid.UUID   `json:"parentId"           extensions:"x-nullable,x-omitempty"`
		LocationID   uuid.UUID   `json:"locationId"         extensions:"x-nullable,x-omitempty"`
		EntityTypeID uuid.UUID   `json:"entityTypeId"       extensions:"x-nullable,x-omitempty"`
		TagIDs       []uuid.UUID `json:"tagIds"             extensions:"x-nullable,x-omitempty"`
		Archived     *bool       `json:"archived,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	EntitySummary struct {
		ImportRef   string    `json:"-"`
		ID          uuid.UUID `json:"id"`
		AssetID     AssetID   `json:"assetId,string"`
		Name        string    `json:"name"`
		Description string    `json:"description"`
		Quantity    float64   `json:"quantity"`
		Insured     bool      `json:"insured"`
		Archived    bool      `json:"archived"`
		CreatedAt   time.Time `json:"createdAt"`
		UpdatedAt   time.Time `json:"updatedAt"`

		// Identifications, so clients can match a looked-up product against a
		// whole inventory without fetching every entity.
		Manufacturer string `json:"manufacturer"`
		ModelNumber  string `json:"modelNumber"`

		PurchasePrice        float64  `json:"purchasePrice"`
		EstimatedMarketValue *float64 `json:"estimatedMarketValue" extensions:"x-nullable,x-omitempty"`

		// Edges
		Parent *EntitySummary `json:"parent,omitempty" extensions:"x-nullable,x-omitempty"`
		// Location is set only when this entity has its own location, i.e. it is
		// stored somewhere other than its parent item. Unlike EntityOut.Location
		// it is not resolved, which would cost an ancestor walk per row.
		Location   *EntitySummary     `json:"location,omitempty"   extensions:"x-nullable,x-omitempty"`
		EntityType *EntityTypeSummary `json:"entityType,omitempty" extensions:"x-nullable,x-omitempty"`
		Tags       []TagSummary       `json:"tags"`

		// BoxCode is the value of the "Box Code" custom field, for list cards.
		BoxCode string `json:"boxCode,omitempty" extensions:"x-nullable,x-omitempty"`

		ImageID     *uuid.UUID `json:"imageId,omitempty"     extensions:"x-nullable,x-omitempty"`
		ThumbnailId *uuid.UUID `json:"thumbnailId,omitempty" extensions:"x-nullable,x-omitempty"`

		// Sale details
		SoldDate types.Date `json:"soldDate"`

		// Container-specific (populated when querying locations)
		ItemCount float64 `json:"itemCount,omitempty"`
	}

	EntityOut struct {
		// Embedded first: swag merges fields in order, so the Parent and Location
		// below must come after it to keep their own docs in the generated spec.
		EntitySummary
		Parent *EntitySummary `json:"parent,omitempty" extensions:"x-nullable,x-omitempty"`
		// Location is resolved: this entity's own location, else the nearest
		// location ancestor. Read-only — write via LocationID.
		Location *EntitySummary `json:"location,omitempty" extensions:"x-nullable,x-omitempty"`
		// LocationID is set only when this entity has its own location, nil when
		// inherited. Same name as the EntityUpdate field so a GET/PUT round trip
		// doesn't pin an inherited location or drop an explicit one.
		LocationID *uuid.UUID `json:"locationId,omitempty" extensions:"x-nullable,x-omitempty"`
		AssetID    AssetID    `json:"assetId,string"`

		SyncChildEntityLocations bool `json:"syncChildEntityLocations"`

		SerialNumber string `json:"serialNumber"`
		ModelNumber  string `json:"modelNumber"`
		Manufacturer string `json:"manufacturer"`

		// Warranty
		LifetimeWarranty         bool       `json:"lifetimeWarranty"`
		WarrantyExpires          types.Date `json:"warrantyExpires"`
		WarrantyDetails          string     `json:"warrantyDetails"`
		NotifyWarrantyExpiration bool       `json:"notifyWarrantyExpiration"`

		// Purchase
		PurchaseDate types.Date `json:"purchaseDate"`
		PurchaseFrom string     `json:"purchaseFrom"`

		// Estimated Used-Market Value
		EstimatedMarketValueDate          types.Date `json:"estimatedMarketValueDate"`
		EstimatedMarketValueJustification string     `json:"estimatedMarketValueJustification"`

		// Sold
		SoldDate  types.Date `json:"soldDate"`
		SoldTo    string     `json:"soldTo"`
		SoldPrice float64    `json:"soldPrice"`
		SoldNotes string     `json:"soldNotes"`

		// Extras
		Notes string `json:"notes"`

		Attachments []ItemAttachment  `json:"attachments"`
		Fields      []EntityFieldData `json:"fields"`

		// Container-specific fields (for entities whose entity_type.is_location = true)
		Children   []EntitySummary `json:"children,omitempty"`
		TotalPrice float64         `json:"totalPrice,omitempty"`
	}

	// EntityOutCount is used for container listing with child count.
	EntityOutCount struct {
		EntitySummary
		ItemCount float64 `json:"itemCount"`
	}
)

var mapEntitiesSummaryErr = mapTEachErrFunc(mapEntitySummary)

func mapEntitySummary(e *ent.Entity) EntitySummary {
	var parent *EntitySummary
	if e.Edges.Parent != nil {
		p := mapEntitySummary(e.Edges.Parent)
		parent = &p
	}

	var location *EntitySummary
	if e.Edges.Location != nil {
		l := mapEntitySummary(e.Edges.Location)
		location = &l
	}

	var et *EntityTypeSummary
	if e.Edges.EntityType != nil {
		s := mapEntityTypeSummary(e.Edges.EntityType)
		et = &s
	}

	tags := lo.Ternary(e.Edges.Tag != nil, mapEach(e.Edges.Tag, mapTagSummary), []TagSummary{})

	var imageID *uuid.UUID
	var thumbnailID *uuid.UUID
	if e.Edges.Attachments != nil {
		if a, ok := lo.Find(e.Edges.Attachments, func(a *ent.Attachment) bool {
			return a.Primary && a.Type == attachment.TypePhoto
		}); ok {
			imageID = &a.ID
			if a.Edges.Thumbnail != nil && a.Edges.Thumbnail.ID != uuid.Nil {
				thumbnailID = &a.Edges.Thumbnail.ID
			}
		}
	}

	return EntitySummary{
		ID:                   e.ID,
		AssetID:              AssetID(e.AssetID),
		Name:                 e.Name,
		Description:          e.Description,
		Manufacturer:         e.Manufacturer,
		ModelNumber:          e.ModelNumber,
		ImportRef:            e.ImportRef,
		Quantity:             e.Quantity,
		CreatedAt:            e.CreatedAt,
		UpdatedAt:            e.UpdatedAt,
		Archived:             e.Archived,
		PurchasePrice:        e.PurchasePrice,
		EstimatedMarketValue: e.EstimatedMarketValue,

		// Edges
		Parent:     parent,
		Location:   location,
		EntityType: et,
		Tags:       tags,
		BoxCode:    boxCode(e.Edges.Fields),

		// Warranty
		Insured:     e.Insured,
		ImageID:     imageID,
		ThumbnailId: thumbnailID,

		// Sale
		SoldDate: types.DateFromDBTime(e.SoldDate),
	}
}

var (
	mapEntityOutErr   = mapTErrFunc(mapEntityOut)
	mapEntitiesOutErr = mapTEachErrFunc(mapEntityOut)
)

// FieldTime is a JSON-friendly timestamp for EntityFieldData that accepts
// null, empty string (""), YYYY-MM-DD, RFC3339, or RFC3339Nano without failing
// legacy clients that send "" for unused timeValue fields.
type FieldTime struct {
	time.Time
}

func (ft *FieldTime) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" || s == `""` {
		ft.Time = time.Time{}
		return nil
	}
	unquoted := strings.Trim(s, `"`)
	if unquoted == "" {
		ft.Time = time.Time{}
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05", "2006-01-02"} {
		if t, err := time.Parse(layout, unquoted); err == nil {
			ft.Time = t.UTC()
			return nil
		}
	}
	return fmt.Errorf("invalid timeValue %q", unquoted)
}

func (ft FieldTime) MarshalJSON() ([]byte, error) {
	if ft.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + ft.UTC().Format(time.RFC3339) + `"`), nil
}

func mapEntityFields(fields []*ent.EntityField) []EntityFieldData {
	return lo.Map(fields, func(f *ent.EntityField, _ int) EntityFieldData {
		d := EntityFieldData{
			ID:           f.ID,
			Type:         f.Type.String(),
			Name:         f.Name,
			TextValue:    f.TextValue,
			NumberValue:  f.NumberValue,
			BooleanValue: f.BooleanValue,
		}
		if f.Type == entityfield.TypeTime && !f.TimeValue.IsZero() {
			t := FieldTime{Time: f.TimeValue.UTC()}
			d.TimeValue = &t
		}
		return d
	})
}

func mapEntityOut(e *ent.Entity) EntityOut {
	var attachments []ItemAttachment
	if e.Edges.Attachments != nil {
		attachments = mapEach(e.Edges.Attachments, ToItemAttachment)
	}

	var fields []EntityFieldData
	if e.Edges.Fields != nil {
		fields = mapEntityFields(e.Edges.Fields)
	}

	var parent *EntitySummary
	if e.Edges.Parent != nil {
		p := mapEntitySummary(e.Edges.Parent)
		parent = &p
	}

	var children []EntitySummary
	if e.Edges.Children != nil {
		// Only include location-type children (sub-containers), not items
		children = lo.FilterMap(e.Edges.Children, func(c *ent.Entity, _ int) (EntitySummary, bool) {
			if c.Edges.EntityType != nil && c.Edges.EntityType.IsLocation {
				return mapEntitySummary(c), true
			}
			return EntitySummary{}, false
		})
	}

	return EntityOut{
		Parent:                   parent,
		AssetID:                  AssetID(e.AssetID),
		EntitySummary:            mapEntitySummary(e),
		LifetimeWarranty:         e.LifetimeWarranty,
		WarrantyExpires:          types.DateFromDBTime(e.WarrantyExpires),
		WarrantyDetails:          e.WarrantyDetails,
		NotifyWarrantyExpiration: e.NotifyWarrantyExpiration,
		SyncChildEntityLocations: e.SyncChildEntityLocations,

		// Identification
		SerialNumber: e.SerialNumber,
		ModelNumber:  e.ModelNumber,
		Manufacturer: e.Manufacturer,

		// Purchase
		PurchaseDate: types.DateFromDBTime(e.PurchaseDate),
		PurchaseFrom: e.PurchaseFrom,

		// Estimated Used-Market Value
		EstimatedMarketValueDate:          types.DateFromDBTime(e.EstimatedMarketValueDate),
		EstimatedMarketValueJustification: e.EstimatedMarketValueJustification,

		// Sold
		SoldDate:  types.DateFromDBTime(e.SoldDate),
		SoldTo:    e.SoldTo,
		SoldPrice: e.SoldPrice,
		SoldNotes: e.SoldNotes,

		// Extras
		Notes:       e.Notes,
		Attachments: attachments,
		Fields:      fields,
		Children:    children,
	}
}

// GetWarrantyExpiringOn returns the entities in a group whose warranty expires
// on the given date and that have opted in to warranty-expiration notifications.
func (r *EntityRepository) GetWarrantyExpiringOn(ctx context.Context, gid uuid.UUID, dt types.Date) ([]EntityOut, error) {
	start := dt.Time()
	end := start.AddDate(0, 0, 1)

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.NotifyWarrantyExpiration(true),
			entity.LifetimeWarranty(false),
			entity.WarrantyExpiresGTE(start),
			entity.WarrantyExpiresLT(end),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}

	return mapEach(entities, mapEntityOut), nil
}

// resolveDefaultEntityType finds or creates the default location entity type for a group.
func (r *EntityRepository) resolveDefaultEntityType(ctx context.Context, gid uuid.UUID, isLocation bool) (uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.resolveDefaultEntityType",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("entity_type.is_location", isLocation),
		))
	defer span.End()

	et, err := r.db.EntityType.Query().
		Where(
			entitytype.HasGroupWith(group.ID(gid)),
			entitytype.IsLocation(isLocation),
		).
		Order(entitytype.ByCreatedAt()).
		First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			name := "Item"
			if isLocation {
				name = "Location"
			}
			createCtx, createSpan := entityTracer().Start(ctx, "repo.EntityRepository.resolveDefaultEntityType.create",
				trace.WithAttributes(attribute.String("entity_type.name", name)))
			created, err := r.db.EntityType.Create().
				SetName(name).
				SetDescription("").
				SetIsLocation(isLocation).
				SetGroupID(gid).
				Save(createCtx)
			if err != nil {
				recordSpanError(createSpan, err)
				createSpan.End()
				recordSpanError(span, err)
				return uuid.Nil, err
			}
			createSpan.SetAttributes(attribute.String("entity_type.id", created.ID.String()))
			createSpan.End()
			span.SetAttributes(attribute.String("entity_type.id", created.ID.String()))
			return created.ID, nil
		}
		recordSpanError(span, err)
		return uuid.Nil, err
	}
	span.SetAttributes(attribute.String("entity_type.id", et.ID.String()))
	return et.ID, nil
}

func (r *EntityRepository) publishMutationEvent(gid uuid.UUID) {
	if r.bus != nil {
		r.bus.Publish(eventbus.EventEntityMutation, eventbus.GroupMutationEvent{GID: gid})
	}
}

func (r *EntityRepository) getOneTx(ctx context.Context, tx *ent.Tx, where ...predicate.Entity) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.getOneTx",
		trace.WithAttributes(
			attribute.Bool("tx", tx != nil),
			attribute.Int("predicate.count", len(where)),
		))
	defer span.End()

	var q *ent.EntityQuery
	if tx != nil {
		q = tx.Entity.Query().Where(where...)
	} else {
		q = r.db.Entity.Query().Where(where...)
	}

	e, err := q.
		WithFields().
		WithTag().
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithEntityType().
		WithGroup().
		WithChildren(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
			// Match the case-insensitive name order of the locations tree.
			eq.Order(func(s *sql.Selector) {
				s.OrderBy(sql.Lower(s.C(entity.FieldName)), s.C(entity.FieldID))
			})
		}).
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.WithThumbnail()
		}).
		Only(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	out := mapEntityOut(e)

	var client *ent.EntityClient
	if tx != nil {
		client = tx.Entity
	} else {
		client = r.db.Entity
	}
	loc, err := resolveEntityLocation(ctx, client, e)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	out.Location = loc
	if e.Edges.Location != nil {
		id := e.Edges.Location.ID
		out.LocationID = &id
	}

	span.SetAttributes(
		attribute.String("entity.id", out.ID.String()),
		attribute.Int("entity.fields.count", len(out.Fields)),
		attribute.Int("entity.tags.count", len(out.Tags)),
		attribute.Int("entity.attachments.count", len(out.Attachments)),
		attribute.Int("entity.children.count", len(out.Children)),
	)
	return out, nil
}

// maxAncestorDepth bounds the parent-chain walk in nearestLocationAncestor so
// a corrupted tree with a cycle can't spin forever.
const maxAncestorDepth = 64

// nearestLocationAncestor walks up the parent chain starting at start (an
// already-loaded direct parent, or nil) and returns the first ancestor whose
// entity type is a location. Returns nil when the chain runs out without
// hitting a location. start must have its EntityType edge loaded; ancestors
// above it are fetched one level at a time.
func nearestLocationAncestor(ctx context.Context, client *ent.EntityClient, start *ent.Entity) (*EntitySummary, error) {
	cur := start
	for depth := 0; cur != nil && depth < maxAncestorDepth; depth++ {
		if cur.Edges.EntityType != nil && cur.Edges.EntityType.IsLocation {
			s := mapEntitySummary(cur)
			return &s, nil
		}
		next, err := client.Query().
			Where(entity.ID(cur.ID)).
			QueryParent().
			WithEntityType().
			First(ctx)
		if err != nil {
			if ent.IsNotFound(err) {
				return nil, nil
			}
			return nil, err
		}
		cur = next
	}
	return nil, nil
}

func (r *EntityRepository) getOne(ctx context.Context, where ...predicate.Entity) (EntityOut, error) {
	return r.getOneTx(ctx, nil, where...)
}

// GetOne returns a single entity by ID. If the entity does not exist, an error is returned.
func (r *EntityRepository) GetOne(ctx context.Context, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetOne",
		trace.WithAttributes(attribute.String("entity.id", id.String())))
	defer span.End()

	out, err := r.getOne(ctx, entity.ID(id))
	recordSpanError(span, err)
	return out, err
}

func (r *EntityRepository) CheckRef(ctx context.Context, gid uuid.UUID, ref string) (bool, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CheckRef",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.import_ref", ref),
		))
	defer span.End()

	q := r.db.Entity.Query().Where(entity.HasGroupWith(group.ID(gid)))
	exists, err := q.Where(entity.ImportRef(ref)).Exist(ctx)
	if err != nil {
		recordSpanError(span, err)
		return exists, err
	}
	span.SetAttributes(attribute.Bool("entity.exists", exists))
	return exists, nil
}

func (r *EntityRepository) GetByRef(ctx context.Context, gid uuid.UUID, ref string) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetByRef",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.import_ref", ref),
		))
	defer span.End()

	out, err := r.getOne(ctx, entity.ImportRef(ref), entity.HasGroupWith(group.ID(gid)))
	recordSpanError(span, err)
	return out, err
}

// GetOneByGroup returns a single entity by ID, verified to belong to a specific group.
func (r *EntityRepository) GetOneByGroup(ctx context.Context, gid, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetOneByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	out, err := r.getOne(ctx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}

	// Child locations need the same item count the location list returns,
	// so their cards on the location page can show it.
	if len(out.Children) > 0 {
		ids := lo.Map(out.Children, func(c EntitySummary, _ int) uuid.UUID { return c.ID })
		counts, cErr := r.getChildItemCounts(ctx, gid, ids)
		if cErr != nil {
			recordSpanError(span, cErr)
		} else {
			for i := range out.Children {
				out.Children[i].ItemCount = counts[out.Children[i].ID]
			}
		}
	}
	return out, nil
}

func entityQuerySpanAttrs(gid uuid.UUID, q EntityQuery) []attribute.KeyValue {
	isLocSet := q.IsLocation != nil
	isLocValue := false
	if isLocSet {
		isLocValue = *q.IsLocation
	}
	return []attribute.KeyValue{
		attribute.String("group.id", gid.String()),
		attribute.Int("query.page", q.Page),
		attribute.Int("query.page_size", q.PageSize),
		attribute.Int("query.search.length", len(q.Search)),
		attribute.Int("query.tag_ids.count", len(q.TagIDs)),
		attribute.Bool("query.negate_tags", q.NegateTags),
		attribute.Bool("query.match_all_tags", q.MatchAllTags),
		attribute.Int("query.parent_ids.count", len(q.ParentIDs)),
		attribute.Int("query.entity_type_ids.count", len(q.EntityTypeIDs)),
		attribute.Int("query.parent_item_ids.count", len(q.ParentItemIDs)),
		attribute.Int("query.fields.count", len(q.Fields)),
		attribute.Bool("query.only_with_photo", q.OnlyWithPhoto),
		attribute.Bool("query.only_without_photo", q.OnlyWithoutPhoto),
		attribute.Bool("query.include_archived", q.IncludeArchived),
		attribute.Bool("query.only_archived", q.OnlyArchived),
		attribute.Bool("query.filter_children", q.FilterChildren),
		attribute.String("query.order_by", q.OrderBy),
		attribute.String("query.order_direction", q.OrderDirection),
		attribute.Bool("query.is_location.set", isLocSet),
		attribute.Bool("query.is_location.value", isLocValue),
		attribute.Bool("query.asset_id.set", !q.AssetID.Nil()),
	}
}

// tagPredicates translates the tag filter portion of q into predicates that
// QueryByGroup ANDs with the rest of the query. Selected tags also match any
// of their descendant tags.
func (r *EntityRepository) tagPredicates(ctx context.Context, q EntityQuery) []predicate.Entity {
	tagRepo := &TagRepository{r.db, r.bus}
	ctxDescendants, descSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.tagDescendants",
		trace.WithAttributes(attribute.Int("query.tag_ids.count", len(q.TagIDs))))
	defer descSpan.End()

	// expandTags returns the given tags plus all their descendant tags,
	// falling back to just the given tags when expansion fails.
	expandTags := func(ids []uuid.UUID) []uuid.UUID {
		descendants, err := tagRepo.GetDescendantTagIDs(ctxDescendants, ids)
		if err != nil {
			recordSpanError(descSpan, err)
			log.Warn().Err(err).Msg("failed to get descendant tags, using only direct tags")
			return ids
		}
		if len(descendants) == 0 {
			return ids
		}
		return descendants
	}

	hasTag := func(l uuid.UUID, _ int) predicate.Entity {
		return entity.HasTagWith(tag.ID(l))
	}

	switch {
	case q.NegateTags:
		descendants := expandTags(q.TagIDs)
		descSpan.SetAttributes(attribute.Int("query.tag_descendants.count", len(descendants)))
		notTag := lo.Map(descendants, func(l uuid.UUID, _ int) predicate.Entity {
			return entity.Not(entity.HasTagWith(tag.ID(l)))
		})
		return []predicate.Entity{entity.And(notTag...)}
	case q.MatchAllTags:
		// Every selected tag must be present, where each tag also counts as
		// matched by any of its descendants.
		preds := make([]predicate.Entity, 0, len(q.TagIDs))
		for _, id := range q.TagIDs {
			expanded := expandTags([]uuid.UUID{id})
			preds = append(preds, entity.Or(lo.Map(expanded, hasTag)...))
		}
		return preds
	default:
		descendants := expandTags(q.TagIDs)
		descSpan.SetAttributes(attribute.Int("query.tag_descendants.count", len(descendants)))
		return []predicate.Entity{entity.Or(lo.Map(descendants, hasTag)...)}
	}
}

// orderByLocation orders the entities of a group by their location, matching
// the Location field computed by nearestLocationAncestor: when the direct
// parent is a location it is used as-is, otherwise the parent chain is climbed
// until a location is found. Ent has no support for recursive CTEs, so the
// chain is walked with the dialect-aware sql builder, which keeps every value
// bound as a query argument and every identifier quoted for the dialect in
// use.
//
// Locations are compared by name. Entities without a location sort last in
// both directions, and entities sharing a location fall back to their own name
// so pages stay stable.
func orderByLocation(gid uuid.UUID, desc bool) entity.OrderOption {
	return func(s *sql.Selector) {
		// Names of the CTEs and of the columns they add.
		const (
			ancestorsCTE       = "entity_ancestors"
			nearestLocationCTE = "entity_nearest_location"

			colAncestorID   = "ancestor_id"
			colDepth        = "depth"
			colLocationName = "location_name"
		)

		d := sql.Dialect(s.Dialect())

		// Seed the walk with every entity in the group that has a parent,
		// paired with that parent and a depth of zero.
		child := d.Table(entity.Table)
		seed := d.Select(child.C(entity.FieldID), child.C(entity.ParentColumn)).
			AppendSelectExpr(sql.Expr("0")). // literal, so Postgres can type the depth column
			From(child).
			Where(sql.And(
				sql.EQ(child.C(entity.GroupColumn), gid),
				sql.NotNull(child.C(entity.ParentColumn)),
			))

		// Climb one level for as long as the ancestor reached so far is not a
		// location, bounded by maxAncestorDepth so a cyclic tree terminates.
		walked := d.Table(ancestorsCTE)
		parent := d.Table(entity.Table).As("parent")
		parentType := d.Table(entitytype.Table).As("parent_type")
		climb := d.Select(walked.C(entity.FieldID), parent.C(entity.ParentColumn)).
			AppendSelectExpr(sql.ExprFunc(func(b *sql.Builder) {
				b.Ident(walked.C(colDepth)).WriteOp(sql.OpAdd).WriteString("1")
			})).
			From(walked).
			Join(parent).On(parent.C(entity.FieldID), walked.C(colAncestorID)).
			Join(parentType).On(parentType.C(entitytype.FieldID), parent.C(entity.EntityTypeColumn)).
			Where(sql.And(
				sql.EQ(parentType.C(entitytype.FieldIsLocation), false),
				sql.NotNull(parent.C(entity.ParentColumn)),
				sql.LT(walked.C(colDepth), maxAncestorDepth),
			))

		// Every chain stops at the first location it reaches, so at most one
		// row per entity survives this filter.
		ancestors := d.Table(ancestorsCTE)
		location := d.Table(entity.Table).As("location")
		locationType := d.Table(entitytype.Table).As("location_type")
		nearest := d.Select(
			ancestors.C(entity.FieldID),
			sql.Min(sql.Lower(location.C(entity.FieldName))),
		).
			From(ancestors).
			Join(location).On(location.C(entity.FieldID), ancestors.C(colAncestorID)).
			Join(locationType).On(locationType.C(entitytype.FieldID), location.C(entity.EntityTypeColumn)).
			Where(sql.EQ(locationType.C(entitytype.FieldIsLocation), true)).
			GroupBy(ancestors.C(entity.FieldID))

		ctes := sql.WithRecursive(ancestorsCTE, entity.FieldID, colAncestorID, colDepth).
			As(seed.UnionAll(climb)).
			With(nearestLocationCTE, entity.FieldID, colLocationName).
			As(nearest)
		ctes.SetDialect(s.Dialect())
		s.Prefix(ctes)

		nearestTable := d.Table(nearestLocationCTE)
		s.LeftJoin(nearestTable).On(nearestTable.C(entity.FieldID), s.C(entity.FieldID))

		// Ordering is written the same way ent writes its own order terms, see
		// (*sql.OrderFieldTerm).ToFunc.
		s.OrderExprFunc(func(b *sql.Builder) {
			b.Ident(nearestTable.C(colLocationName))
			if desc {
				b.WriteString(" DESC")
			}
			// SQLite and Postgres disagree on where NULLs land by default, so
			// the entities without a location are placed explicitly.
			b.WriteString(" NULLS LAST")
		})
		// Tie-break so entities sharing a location paginate consistently.
		s.OrderExprFunc(func(b *sql.Builder) {
			b.Ident(sql.Lower(s.C(entity.FieldName)))
		})
	}
}

// orderByRankedIDs orders entities to match the rank order returned by a
// search.Ranker (highest relevance first), using sql.ExprFunc via OrderExpr
// so bound arguments are preserved across SQLite and PostgreSQL.
func orderByRankedIDs(ids []uuid.UUID) func(*sql.Selector) {
	return func(s *sql.Selector) {
		s.OrderExpr(sql.ExprFunc(func(b *sql.Builder) {
			b.WriteString("CASE ").Ident(s.C(entity.FieldID))
			for i, id := range ids {
				b.WriteString(" WHEN ").Arg(id).WriteString(" THEN ").WriteString(strconv.Itoa(i))
			}
			b.WriteString(" ELSE ").WriteString(strconv.Itoa(len(ids))).WriteString(" END ASC")
		}))
		s.OrderBy(sql.Asc(sql.Lower(s.C(entity.FieldName))), sql.Asc(s.C(entity.FieldID)))
	}
}

// resolveSearchPredicate delegates free-text matching to the configured search
// engine, requesting relevance-ranked IDs when no explicit sort field (or
// orderBy=relevance) is active and the engine implements search.Ranker.
func (r *EntityRepository) resolveSearchPredicate(ctx context.Context, gid uuid.UUID, q EntityQuery) (predicate.Entity, []uuid.UUID, error) {
	if q.Search == "" {
		return nil, nil, nil
	}
	if q.OrderBy == "" || q.OrderBy == "relevance" {
		if ranker, ok := r.search.(search.Ranker); ok {
			return ranker.Rank(ctx, gid, q.Search)
		}
	}
	pred, err := r.search.Predicate(ctx, gid, q.Search)
	return pred, nil, err
}

// orderByName orders by name, ignoring case.
func orderByName(desc bool) entity.OrderOption {
	return func(s *sql.Selector) {
		s.OrderExprFunc(func(b *sql.Builder) {
			b.WriteString("LOWER(").Ident(s.C(entity.FieldName)).WriteString(")")
			if desc {
				b.WriteString(" DESC")
			}
		})
	}
}

// nameBefore matches names that orderByName puts ahead of value. It compares
// with the same collation the ordering uses, so the number of matches is the
// position of the first name at or after value.
func nameBefore(value string) predicate.Entity {
	lower := strings.ToLower(value)
	return func(s *sql.Selector) {
		s.Where(sql.P(func(b *sql.Builder) {
			b.WriteString("LOWER(").Ident(s.C(entity.FieldName)).WriteString(") < ").Arg(lower)
		}))
	}
}

// applyEntityOrder applies the ORDER BY for q.OrderBy / q.OrderDirection and
// returns the resolved order field name for logging. When no direction is
// given, timestamps sort newest first and every other field ascending.
func applyEntityOrder(qb *ent.EntityQuery, gid uuid.UUID, q EntityQuery) (*ent.EntityQuery, string) {
	var orderBy string
	defaultDesc := false

	switch q.OrderBy {
	case "createdAt":
		orderBy = entity.FieldCreatedAt
		defaultDesc = true
	case "updatedAt":
		orderBy = entity.FieldUpdatedAt
		defaultDesc = true
	case "assetId":
		orderBy = entity.FieldAssetID
	case "quantity":
		orderBy = entity.FieldQuantity
	case "insured":
		orderBy = entity.FieldInsured
	case "archived":
		orderBy = entity.FieldArchived
	case "purchasePrice":
		orderBy = entity.FieldPurchasePrice
	case "estimatedMarketValue":
		opts := []sql.OrderTermOption{sql.OrderNullsLast()}
		if q.OrderDirection == "desc" {
			opts = append(opts, sql.OrderDesc())
		}
		return qb.Order(entity.ByEstimatedMarketValue(opts...), ent.Asc(entity.FieldID)), entity.FieldEstimatedMarketValue
	case "location":
		// Sort by the name of the nearest location ancestor.
		return qb.Order(orderByLocation(gid, q.OrderDirection == "desc")), "location"
	default: // "name"
		// Ignore case, so names group by letter; SQLite would otherwise put
		// every capital before every lower-case letter.
		desc := q.OrderDirection == "desc"
		return qb.Order(orderByName(desc), ent.Asc(entity.FieldID)), entity.FieldName
	}

	desc := q.OrderDirection == "desc" || (q.OrderDirection == "" && defaultDesc)
	if desc {
		return qb.Order(ent.Desc(orderBy)), orderBy
	}
	return qb.Order(ent.Asc(orderBy)), orderBy
}

// QueryByGroup returns a list of entities that belong to a specific group based on the provided query.
//
//nolint:gocyclo // Existing filtering and validation branches remain explicit.
func (r *EntityRepository) QueryByGroup(ctx context.Context, gid uuid.UUID, q EntityQuery) (PaginationResult[EntitySummary], error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup",
		trace.WithAttributes(entityQuerySpanAttrs(gid, q)...))
	defer span.End()

	qb := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
	)

	// Filter by exact entity types when provided; otherwise use legacy
	// location-vs-item behavior for backward compatibility.
	if len(q.EntityTypeIDs) > 0 {
		qb = qb.Where(entity.HasEntityTypeWith(entitytype.IDIn(q.EntityTypeIDs...)))
	} else {
		switch {
		case q.IsLocation != nil && *q.IsLocation:
			qb = qb.Where(entity.HasEntityTypeWith(entitytype.IsLocation(true)))
		default:
			// nil or false: exclude locations
			qb = qb.Where(
				entity.Or(
					entity.Not(entity.HasEntityType()),
					entity.HasEntityTypeWith(entitytype.IsLocation(false)),
				),
			)
		}
	}

	if q.FilterChildren {
		qb = qb.Where(entity.Not(entity.HasParent()))
	}

	if q.Insured != nil {
		qb = qb.Where(entity.Insured(*q.Insured))
	}

	switch {
	case q.OnlyArchived:
		qb = qb.Where(entity.Archived(true))
	case q.IncludeArchived:
		qb = qb.Where(
			entity.Or(
				entity.Archived(true),
				entity.Archived(false),
			),
		)
	default:
		qb = qb.Where(entity.Archived(false))
	}

	if !q.AssetID.Nil() {
		qb = qb.Where(entity.AssetID(int64(q.AssetID)))
	}

	var andPredicates []predicate.Entity
	{
		if len(q.TagIDs) > 0 {
			andPredicates = append(andPredicates, r.tagPredicates(ctx, q)...)
		}

		if q.OnlyWithoutPhoto {
			andPredicates = append(andPredicates, entity.Not(
				entity.HasAttachmentsWith(
					attachment.And(
						attachment.Primary(true),
						attachment.TypeEQ(attachment.TypePhoto),
					),
				)),
			)
		}

		if q.OnlyWithPhoto {
			andPredicates = append(andPredicates, entity.HasAttachmentsWith(
				attachment.And(
					attachment.Primary(true),
					attachment.TypeEQ(attachment.TypePhoto),
				),
			),
			)
		}

		if len(q.ParentIDs) > 0 {
			// The UI's location filter. Matches the effective location so an
			// item nested under another item but stored elsewhere lands in the
			// right list (#1688).
			if r.RobustSearchEnabled() && (q.Search != "" || !q.AssetID.Nil()) {
				descendants, err := r.robustPhysicalDescendants(ctx, gid, q.ParentIDs)
				if err != nil {
					return PaginationResult[EntitySummary]{}, err
				}
				andPredicates = append(andPredicates, entity.IDIn(descendants...))
			} else {
				andPredicates = append(andPredicates, effectiveLocationIn(q.ParentIDs))
			}
		}

		if len(q.Fields) > 0 {
			fieldPredicates := lo.Map(q.Fields, func(f FieldQuery, _ int) predicate.Entity {
				return entity.HasFieldsWith(
					entityfield.And(
						entityfield.Name(f.Name),
						entityfield.TextValue(f.Value),
					),
				)
			})
			andPredicates = append(andPredicates, entity.Or(fieldPredicates...))
		}

		if len(q.ParentItemIDs) > 0 {
			andPredicates = append(andPredicates, entity.HasParentWith(entity.IDIn(q.ParentItemIDs...)))
		}
	}

	if len(andPredicates) > 0 {
		qb = qb.Where(entity.And(andPredicates...))
	}

	var searchPred predicate.Entity
	var rankedIDs []uuid.UUID
	var err error
	if len(q.ImageQuery) > 0 {
		rankedIDs, err = r.rankImages(ctx, gid, qb, q.ImageQuery)
		searchPred = entity.IDIn(rankedIDs...)
		q.OrderBy = "relevance"
	} else if ranker, ok := r.search.(*search.EmbeddingEngine); ok && ranker.Experimental() && q.Search != "" {
		eligible, eligibleErr := qb.Clone().IDs(ctx)
		if eligibleErr != nil {
			return PaginationResult[EntitySummary]{}, eligibleErr
		}
		if eligible == nil {
			eligible = []uuid.UUID{}
		}
		searchPred, rankedIDs, err = ranker.RankEligibleWithImages(ctx, gid, q.Search, eligible, func(photoCtx context.Context, text string, identities map[uuid.UUID]string) (search.PhotoRankings, error) {
			return r.rankTextPhotos(photoCtx, gid, qb.Clone(), text, identities)
		})
	} else {
		searchPred, rankedIDs, err = r.resolveSearchPredicate(ctx, gid, q)
	}
	if err != nil {
		return PaginationResult[EntitySummary]{}, err
	}
	if searchPred != nil {
		qb = qb.Where(searchPred)
	}

	span.SetAttributes(attribute.Int("query.predicates.and.count", len(andPredicates)))

	// Applied after search matching, not with the filters above: the ranking
	// engines decide what matches from the rows they are given, and this must
	// only count part of that result.
	if q.NameBefore != "" {
		qb = qb.Where(nameBefore(q.NameBefore))
	}

	countCtx, countSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.count")
	count, err := qb.Count(countCtx)
	if err != nil {
		recordSpanError(countSpan, err)
		countSpan.End()
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}
	countSpan.SetAttributes(attribute.Int("query.total.count", count))
	countSpan.End()

	var orderBy string
	if len(rankedIDs) > 0 && (q.OrderBy == "" || q.OrderBy == "relevance") {
		qb = qb.Order(orderByRankedIDs(rankedIDs))
		orderBy = "relevance"
	} else {
		qb, orderBy = applyEntityOrder(qb, gid, q)
	}

	// log order direction
	log.Debug().
		Str("orderBy", orderBy).
		Str("orderDirection", q.OrderDirection).
		Msg("QueryByGroup order")

	qb = qb.
		WithTag().
		// The parent's type tells the UI whether to link it as an item or a
		// location; the location edge is the item's own location (#1688).
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation().
		WithEntityType().
		WithFields(boxCodeFields).
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.Where(
				attachment.Primary(true),
			)
			aq.WithThumbnail()
		})

	if q.Page != -1 || q.PageSize != -1 {
		qb = qb.
			Offset(calculateOffset(q.Page, q.PageSize)).
			Limit(q.PageSize)
	}

	fetchCtx, fetchSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.fetch")
	entities, err := mapEntitiesSummaryErr(qb.All(fetchCtx))
	if err != nil {
		recordSpanError(fetchSpan, err)
		fetchSpan.End()
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}
	fetchSpan.SetAttributes(attribute.Int("query.results.count", len(entities)))
	fetchSpan.End()

	// Populate ItemCount for location-type entities
	if q.IsLocation != nil && *q.IsLocation && len(entities) > 0 {
		childCtx, childSpan := entityTracer().Start(ctx, "repo.EntityRepository.QueryByGroup.childItemCounts",
			trace.WithAttributes(attribute.Int("locations.count", len(entities))))
		ids := lo.Map(entities, func(e EntitySummary, _ int) uuid.UUID { return e.ID })
		counts, cErr := r.getChildItemCounts(childCtx, gid, ids)
		if cErr != nil {
			recordSpanError(childSpan, cErr)
		} else {
			for i := range entities {
				if c, ok := counts[entities[i].ID]; ok {
					entities[i].ItemCount = c
				}
			}
		}
		childSpan.End()
	}

	span.SetAttributes(
		attribute.Int("query.results.count", len(entities)),
		attribute.Int("query.total.count", count),
	)

	return PaginationResult[EntitySummary]{
		Page:     q.Page,
		PageSize: q.PageSize,
		Total:    count,
		Items:    entities,
	}, nil
}

// getChildItemCounts returns a map of entity ID → sum of child item quantities for the given location IDs.
func (r *EntityRepository) getChildItemCounts(ctx context.Context, gid uuid.UUID, locationIDs []uuid.UUID) (map[uuid.UUID]float64, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.getChildItemCounts",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int("locations.count", len(locationIDs)),
		))
	defer span.End()

	if len(locationIDs) == 0 {
		return nil, nil
	}

	// Build placeholders for the IN clause
	placeholders := make([]string, len(locationIDs))
	args := make([]any, 0, len(locationIDs)+1)
	args = append(args, gid)
	for i, id := range locationIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args = append(args, id)
	}

	// Count by effective location, not by parent (#1688).
	eff := locationOrParentColumn("e")
	query := fmt.Sprintf(`
		SELECT %s, COALESCE(SUM(e.quantity), 0)
		FROM entities e
		JOIN entity_types et ON et.id = e.entity_type_entities
		WHERE e.group_entities = $1
			AND et.is_location = false
			AND e.archived = false
			AND %s IN (%s)
		GROUP BY %s
	`, eff, eff, strings.Join(placeholders, ","), eff)

	rows, err := r.db.Sql().QueryContext(ctx, query, args...)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	result := make(map[uuid.UUID]float64)
	for rows.Next() {
		var parentID uuid.UUID
		var count float64
		if err := rows.Scan(&parentID, &count); err != nil {
			recordSpanError(span, err)
			return nil, err
		}
		result[parentID] = count
	}
	if err := rows.Err(); err != nil {
		recordSpanError(span, err)
		return result, err
	}
	span.SetAttributes(attribute.Int("results.count", len(result)))
	return result, nil
}

// QueryByAssetID returns entities by asset ID.
func (r *EntityRepository) QueryByAssetID(ctx context.Context, gid uuid.UUID, assetID AssetID, page int, pageSize int) (PaginationResult[EntitySummary], error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.QueryByAssetID",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int64("entity.asset_id", int64(assetID)),
			attribute.Int("query.page", page),
			attribute.Int("query.page_size", pageSize),
		))
	defer span.End()

	qb := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.AssetID(int64(assetID)),
	)

	if page != -1 || pageSize != -1 {
		qb.Offset(calculateOffset(page, pageSize)).
			Limit(pageSize)
	} else {
		page = -1
		pageSize = -1
	}

	entities, err := mapEntitiesSummaryErr(
		qb.Order(ent.Asc(entity.FieldName)).
			WithTag().
			// Same edges as QueryByGroup, so cards on the asset page show the
			// own-location badge and link item parents correctly.
			WithParent(func(eq *ent.EntityQuery) {
				eq.WithEntityType()
			}).
			WithLocation().
			WithEntityType().
			WithFields(boxCodeFields).
			WithAttachments(func(aq *ent.AttachmentQuery) {
				aq.WithThumbnail()
			}).
			All(ctx),
	)
	if err != nil {
		recordSpanError(span, err)
		return PaginationResult[EntitySummary]{}, err
	}

	span.SetAttributes(attribute.Int("query.results.count", len(entities)))
	return PaginationResult[EntitySummary]{
		Page:     page,
		PageSize: pageSize,
		Total:    len(entities),
		Items:    entities,
	}, nil
}

// GetIDsByAssetIDRange returns the IDs of entities in the group whose asset ID
// falls within [start, end], keyed by asset ID. Asset IDs without an entity are
// absent from the map.
func (r *EntityRepository) GetIDsByAssetIDRange(ctx context.Context, gid uuid.UUID, start, end AssetID) (map[AssetID]uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetIDsByAssetIDRange",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Int64("asset_id.start", int64(start)),
			attribute.Int64("asset_id.end", int64(end)),
		))
	defer span.End()

	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.AssetIDGTE(int64(start)),
			entity.AssetIDLTE(int64(end)),
		).
		// Same ordering as QueryByAssetID, so duplicates resolve the same way
		Order(ent.Asc(entity.FieldName)).
		Select(entity.FieldID, entity.FieldAssetID).
		All(ctx)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	ids := make(map[AssetID]uuid.UUID, len(entities))
	for _, e := range entities {
		// Asset IDs aren't enforced unique; keep the first by name
		if _, ok := ids[AssetID(e.AssetID)]; !ok {
			ids[AssetID(e.AssetID)] = e.ID
		}
	}

	span.SetAttributes(attribute.Int("results.count", len(ids)))
	return ids, nil
}

// GetAll returns all the entities in the database with the Tags, Parent, and EntityType eager loaded.
func (r *EntityRepository) GetAll(ctx context.Context, gid uuid.UUID) ([]EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAll",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	out, err := mapEntitiesOutErr(r.db.Entity.Query().
		Where(entity.HasGroupWith(group.ID(gid))).
		WithTag().
		WithParent(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithLocation(func(eq *ent.EntityQuery) {
			eq.WithEntityType()
		}).
		WithEntityType().
		WithFields().
		WithAttachments(func(aq *ent.AttachmentQuery) {
			aq.WithThumbnail()
		}).
		All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("entities.count", len(out)))
	return out, nil
}

func (r *EntityRepository) GetAllZeroAssetID(ctx context.Context, gid uuid.UUID) ([]EntitySummary, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllZeroAssetID",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	q := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.AssetID(0),
	).Order(
		ent.Asc(entity.FieldCreatedAt),
	)

	out, err := mapEntitiesSummaryErr(q.All(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("entities.count", len(out)))
	return out, nil
}

func (r *EntityRepository) GetHighestAssetIDTx(ctx context.Context, tx *ent.Tx, gid uuid.UUID) (AssetID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetHighestAssetIDTx",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("tx", tx != nil),
		))
	defer span.End()

	var q *ent.EntityQuery
	if tx != nil {
		q = tx.Entity.Query().Where(
			entity.HasGroupWith(group.ID(gid)),
		).Order(
			ent.Desc(entity.FieldAssetID),
		).Limit(1)
	} else {
		q = r.db.Entity.Query().Where(
			entity.HasGroupWith(group.ID(gid)),
		).Order(
			ent.Desc(entity.FieldAssetID),
		).Limit(1)
	}

	result, err := q.First(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return 0, nil
		}
		recordSpanError(span, err)
		return 0, err
	}

	span.SetAttributes(attribute.Int64("entity.asset_id.highest", result.AssetID))
	return AssetID(result.AssetID), nil
}

func (r *EntityRepository) GetHighestAssetID(ctx context.Context, gid uuid.UUID) (AssetID, error) {
	return r.GetHighestAssetIDTx(ctx, nil, gid)
}

func (r *EntityRepository) SetAssetID(ctx context.Context, gid uuid.UUID, id uuid.UUID, assetID AssetID) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.SetAssetID",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
			attribute.Int64("entity.asset_id", int64(assetID)),
		))
	defer span.End()

	q := r.db.Entity.Update().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.ID(id),
	)

	_, err := q.SetAssetID(int64(assetID)).Save(ctx)
	recordSpanError(span, err)
	return err
}

func validateQuantity(op string, quantity float64) error {
	if math.IsNaN(quantity) || math.IsInf(quantity, 0) {
		return fmt.Errorf("%s: invalid quantity: must be a finite number", op)
	}
	if quantity < 0 {
		return fmt.Errorf("%s: invalid quantity: must not be negative", op)
	}

	return nil
}

func (r *EntityRepository) Create(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Create",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.name", data.Name),
			attribute.Float64("entity.quantity", data.Quantity),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Int("entity.tags.count", len(data.TagIDs)),
			attribute.Int("entity.fields.count", len(data.Fields)),
			attribute.Int64("entity.asset_id", int64(data.AssetID)),
		))
	defer span.End()

	if err := validateQuantity("create entity", data.Quantity); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// Reject cross-group UUIDs in the request body before any write hits the DB.
	// Without these checks, an authenticated caller in group A could reparent
	// onto group B's location, attach group B's tags, or set a group B
	// entity type — corrupting tenant trees and confirming cross-group UUIDs.
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertTagsInGroup(ctx, r.db.Tag, gid, data.TagIDs); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	parentID, locationOverride, err := resolveLocationOverride(ctx, r.db.Entity, gid, uuid.Nil, data.ParentID, data.LocationID)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	entityTypeID := data.EntityTypeID
	if entityTypeID == uuid.Nil {
		// Resolve through the pool before holding a transaction connection.
		entityTypeID, err = r.resolveDefaultEntityType(ctx, gid, false)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed := false
	defer func() {
		if !committed {
			if rollbackErr := tx.Rollback(); rollbackErr != nil {
				log.Warn().Err(rollbackErr).Msg("failed to rollback transaction during entity creation")
			}
		}
	}()

	q := tx.Entity.Create().
		SetImportRef(data.ImportRef).
		SetName(data.Name).
		SetQuantity(data.Quantity).
		SetDescription(data.Description).
		SetModelNumber(data.ModelNumber).
		SetManufacturer(data.Manufacturer).
		SetGroupID(gid).
		SetAssetID(int64(data.AssetID))

	if parentID != uuid.Nil {
		q.SetParentID(parentID)
	}

	if locationOverride != uuid.Nil {
		q.SetLocationID(locationOverride)
	}

	q.SetEntityTypeID(entityTypeID)

	if len(data.TagIDs) > 0 {
		q.AddTagIDs(data.TagIDs...)
	}

	result, err := q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	for _, field := range data.Fields {
		builder := tx.EntityField.Create().
			SetEntityID(result.ID).
			SetType(entityfield.Type(field.Type)).
			SetName(field.Name)
		switch field.Type {
		case "number":
			builder.SetNumberValue(field.NumberValue)
		case "boolean":
			builder.SetBooleanValue(field.BooleanValue)
		case "time":
			if field.TimeValue != nil {
				builder.SetTimeValue(field.TimeValue.Time)
			} else {
				builder.SetTimeValue(time.Time{})
			}
		default:
			builder.SetTextValue(field.TextValue)
		}
		if _, err = builder.Save(ctx); err != nil {
			wrapped := fmt.Errorf("failed to create field %s: %w", field.Name, err)
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
	}

	if err = tx.Commit(); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed = true

	span.SetAttributes(
		attribute.String("entity.id", result.ID.String()),
		attribute.Bool("entity.location_override.set", locationOverride != uuid.Nil),
	)
	r.publishMutationEvent(gid)
	out, err := r.GetOne(ctx, result.ID)
	recordSpanError(span, err)
	return out, err
}

// EntityCreateFromTemplate contains all data needed to create an entity from a template.
type EntityCreateFromTemplate struct {
	Name             string
	Description      string
	Manufacturer     string
	ModelNumber      string
	WarrantyDetails  string
	TagIDs           []uuid.UUID
	Fields           []EntityFieldData
	Quantity         float64
	ParentID         uuid.UUID
	LocationID       uuid.UUID
	EntityTypeID     uuid.UUID
	Insured          bool
	LifetimeWarranty bool
}

// CreateFromTemplate creates an entity with all template data in a single transaction.
func (r *EntityRepository) CreateFromTemplate(ctx context.Context, gid uuid.UUID, data EntityCreateFromTemplate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.name", data.Name),
			attribute.Float64("entity.quantity", data.Quantity),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Int("entity.tags.count", len(data.TagIDs)),
			attribute.Int("entity.fields.count", len(data.Fields)),
		))
	defer span.End()

	if err := validateQuantity("create entity from template", data.Quantity); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// Same group-ownership checks as Create. Done before opening the tx so a
	// rejected request doesn't leave a dangling transaction.
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertTagsInGroup(ctx, r.db.Tag, gid, data.TagIDs); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// entity_type is a required edge. The user-selected type takes precedence;
	// fall back to the group's default item type when none was provided so
	// creation from a template doesn't fail the required-edge validation.
	if data.EntityTypeID == uuid.Nil {
		etID, err := r.resolveDefaultEntityType(ctx, gid, false)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		data.EntityTypeID = etID
	}

	templateParentID, templateLocationOverride, err := resolveLocationOverride(ctx, r.db.Entity, gid, uuid.Nil, data.ParentID, data.LocationID)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during template entity creation")
			}
		}
	}()

	// Get next asset ID within transaction
	nextAssetID, err := r.GetHighestAssetIDTx(ctx, tx, gid)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	nextAssetID++
	span.SetAttributes(attribute.Int64("entity.asset_id", int64(nextAssetID)))

	// Create entity with all template data
	newEntityID := uuid.New()
	span.SetAttributes(attribute.String("entity.id", newEntityID.String()))

	entityCtx, entitySpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.entity")
	entityBuilder := tx.Entity.Create().
		SetID(newEntityID).
		SetName(data.Name).
		SetDescription(data.Description).
		SetQuantity(data.Quantity).
		SetGroupID(gid).
		SetAssetID(int64(nextAssetID)).
		SetInsured(data.Insured).
		SetManufacturer(data.Manufacturer).
		SetModelNumber(data.ModelNumber).
		SetLifetimeWarranty(data.LifetimeWarranty).
		SetWarrantyDetails(data.WarrantyDetails)

	if templateParentID != uuid.Nil {
		entityBuilder.SetParentID(templateParentID)
	}

	if templateLocationOverride != uuid.Nil {
		entityBuilder.SetLocationID(templateLocationOverride)
	}

	entityBuilder.SetEntityTypeID(data.EntityTypeID)

	if len(data.TagIDs) > 0 {
		entityBuilder.AddTagIDs(data.TagIDs...)
	}

	_, err = entityBuilder.Save(entityCtx)
	if err != nil {
		recordSpanError(entitySpan, err)
		entitySpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	entitySpan.End()

	if len(data.Fields) > 0 {
		fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.fields",
			trace.WithAttributes(attribute.Int("fields.count", len(data.Fields))))
		for _, field := range data.Fields {
			fieldBuilder := tx.EntityField.Create().
				SetEntityID(newEntityID).
				SetType(entityfield.Type(field.Type)).
				SetName(field.Name)
			switch field.Type {
			case "number":
				fieldBuilder.SetNumberValue(field.NumberValue)
			case "boolean":
				fieldBuilder.SetBooleanValue(field.BooleanValue)
			default:
				fieldBuilder.SetTextValue(field.TextValue)
			}
			_, err = fieldBuilder.Save(fieldsCtx)
			if err != nil {
				wrapped := fmt.Errorf("failed to create field %s: %w", field.Name, err)
				recordSpanError(fieldsSpan, wrapped)
				fieldsSpan.End()
				recordSpanError(span, wrapped)
				return EntityOut{}, wrapped
			}
		}
		fieldsSpan.End()
	}

	_, commitSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateFromTemplate.commit")
	if err = tx.Commit(); err != nil {
		recordSpanError(commitSpan, err)
		commitSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	commitSpan.End()
	committed = true

	r.publishMutationEvent(gid)
	out, err := r.GetOne(ctx, newEntityID)
	recordSpanError(span, err)
	return out, err
}

func (r *EntityRepository) Delete(ctx context.Context, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Delete",
		trace.WithAttributes(attribute.String("entity.id", id.String())))
	defer span.End()

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.Delete.load")
	e, err := r.db.Entity.Query().
		Where(entity.ID(id)).
		WithGroup().
		WithAttachments().
		Only(loadCtx)
	if err != nil {
		recordSpanError(loadSpan, err)
		loadSpan.End()
		recordSpanError(span, err)
		return err
	}
	loadSpan.End()

	// Get the group ID for attachment deletion
	var gid uuid.UUID
	if e.Edges.Group != nil {
		gid = e.Edges.Group.ID
	}
	span.SetAttributes(
		attribute.String("group.id", gid.String()),
		attribute.Int("entity.attachments.count", len(e.Edges.Attachments)),
	)

	if len(e.Edges.Attachments) > 0 {
		attCtx, attSpan := entityTracer().Start(ctx, "repo.EntityRepository.Delete.attachments",
			trace.WithAttributes(attribute.Int("attachments.count", len(e.Edges.Attachments))))
		for _, att := range e.Edges.Attachments {
			err := r.attachments.Delete(attCtx, gid, att.ID)
			if err != nil {
				recordSpanError(attSpan, err)
				log.Err(err).Str("attachment_id", att.ID.String()).Msg("failed to delete attachment during entity deletion")
			}
		}
		attSpan.End()
	}

	_, deleteSpan := entityTracer().Start(ctx, "repo.EntityRepository.Delete.entity")
	err = r.db.Entity.DeleteOneID(id).Exec(ctx)
	if err != nil {
		recordSpanError(deleteSpan, err)
		deleteSpan.End()
		recordSpanError(span, err)
		return err
	}
	deleteSpan.End()

	r.publishMutationEvent(id)
	return nil
}

func (r *EntityRepository) DeleteByGroup(ctx context.Context, gid, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.DeleteByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.DeleteByGroup.load")
	e, err := r.db.Entity.Query().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).
		WithAttachments().
		Only(loadCtx)
	if err != nil {
		recordSpanError(loadSpan, err)
		loadSpan.End()
		recordSpanError(span, err)
		return err
	}
	loadSpan.End()

	span.SetAttributes(attribute.Int("entity.attachments.count", len(e.Edges.Attachments)))

	if len(e.Edges.Attachments) > 0 {
		attCtx, attSpan := entityTracer().Start(ctx, "repo.EntityRepository.DeleteByGroup.attachments",
			trace.WithAttributes(attribute.Int("attachments.count", len(e.Edges.Attachments))))
		for _, att := range e.Edges.Attachments {
			err := r.attachments.Delete(attCtx, gid, att.ID)
			if err != nil {
				recordSpanError(attSpan, err)
				log.Err(err).Str("attachment_id", att.ID.String()).Msg("failed to delete attachment during entity deletion")
			}
		}
		attSpan.End()
	}

	_, deleteSpan := entityTracer().Start(ctx, "repo.EntityRepository.DeleteByGroup.entity")
	_, err = r.db.Entity.
		Delete().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).Exec(ctx)
	if err != nil {
		recordSpanError(deleteSpan, err)
		deleteSpan.End()
		recordSpanError(span, err)
		return err
	}
	deleteSpan.End()

	r.publishMutationEvent(gid)
	return nil
}

func (r *EntityRepository) WipeInventory(ctx context.Context, gid uuid.UUID, wipeTags bool, wipeContainers bool, wipeMaintenance bool) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("wipe.tags", wipeTags),
			attribute.Bool("wipe.containers", wipeContainers),
			attribute.Bool("wipe.maintenance", wipeMaintenance),
		))
	defer span.End()

	deleted := 0

	// Wipe maintenance records if requested
	// IMPORTANT: Must delete maintenance records BEFORE entities since they are linked to entities
	if wipeMaintenance {
		maintCtx, maintSpan := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory.maintenance")
		maintenanceCount, err := r.db.MaintenanceEntry.Delete().
			Where(maintenanceentry.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
			Exec(maintCtx)
		if err != nil {
			recordSpanError(maintSpan, err)
			log.Err(err).Msg("failed to delete maintenance entries during wipe inventory")
		} else {
			maintSpan.SetAttributes(attribute.Int("deleted.count", maintenanceCount))
			log.Info().Int("count", maintenanceCount).Msg("deleted maintenance entries during wipe inventory")
			deleted += maintenanceCount
		}
		maintSpan.End()
	}

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory.loadEntities")
	entities, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		).
		WithAttachments().
		All(loadCtx)
	if err != nil {
		recordSpanError(loadSpan, err)
		loadSpan.End()
		recordSpanError(span, err)
		return 0, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(entities)))
	loadSpan.End()

	entCtx, entSpan := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory.deleteEntities",
		trace.WithAttributes(attribute.Int("entities.count", len(entities))))
	entityDeleted := 0
	attachmentsDeleted := 0
	for _, e := range entities {
		for _, att := range e.Edges.Attachments {
			err := r.attachments.Delete(entCtx, gid, att.ID)
			if err != nil {
				recordSpanError(entSpan, err)
				log.Err(err).Str("attachment_id", att.ID.String()).Msg("failed to delete attachment during wipe inventory")
				continue
			}
			attachmentsDeleted++
		}

		_, err = r.db.Entity.
			Delete().
			Where(
				entity.ID(e.ID),
				entity.HasGroupWith(group.ID(gid)),
				entity.HasEntityTypeWith(entitytype.IsLocation(false)),
			).Exec(entCtx)
		if err != nil {
			recordSpanError(entSpan, err)
			log.Err(err).Str("entity_id", e.ID.String()).Msg("failed to delete entity during wipe inventory")
			continue
		}

		entityDeleted++
	}
	entSpan.SetAttributes(
		attribute.Int("entities.deleted.count", entityDeleted),
		attribute.Int("attachments.deleted.count", attachmentsDeleted),
	)
	entSpan.End()
	deleted += entityDeleted

	// Wipe tags if requested
	if wipeTags {
		tagCtx, tagSpan := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory.tags")
		tagCount, err := r.db.Tag.Delete().Where(tag.HasGroupWith(group.ID(gid))).Exec(tagCtx)
		if err != nil {
			recordSpanError(tagSpan, err)
			log.Err(err).Msg("failed to delete tags during wipe inventory")
		} else {
			tagSpan.SetAttributes(attribute.Int("deleted.count", tagCount))
			log.Info().Int("count", tagCount).Msg("deleted tags during wipe inventory")
			deleted += tagCount
		}
		tagSpan.End()
	}

	// Wipe containers (location-type entities) if requested
	if wipeContainers {
		containerCtx, containerSpan := entityTracer().Start(ctx, "repo.EntityRepository.WipeInventory.containers")
		containerCount, err := r.db.Entity.Delete().
			Where(
				entity.HasGroupWith(group.ID(gid)),
				entity.HasEntityTypeWith(entitytype.IsLocation(true)),
			).Exec(containerCtx)
		if err != nil {
			recordSpanError(containerSpan, err)
			log.Err(err).Msg("failed to delete containers during wipe inventory")
		} else {
			containerSpan.SetAttributes(attribute.Int("deleted.count", containerCount))
			log.Info().Int("count", containerCount).Msg("deleted containers during wipe inventory")
			deleted += containerCount
		}
		containerSpan.End()
	}

	span.SetAttributes(attribute.Int("deleted.count.total", deleted))
	r.publishMutationEvent(gid)
	return deleted, nil
}

func (r *EntityRepository) UpdateByGroup(ctx context.Context, gid uuid.UUID, data EntityUpdate) (EntityOut, error) { //nolint:gocyclo // updates all entity fields, edges, and custom fields
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", data.ID.String()),
			attribute.String("entity.name", data.Name),
			attribute.Float64("entity.quantity", data.Quantity),
			attribute.Bool("entity.archived", data.Archived),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Bool("entity.sync_child_locations", data.SyncChildEntityLocations),
			attribute.Int("entity.tags.count", len(data.TagIDs)),
			attribute.Int("entity.fields.count", len(data.Fields)),
		))
	defer span.End()

	if err := validateQuantity("update entity", data.Quantity); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// The entity being updated must itself live in the caller's group. The
	// group predicate on the update below makes a cross-tenant ID a silent
	// no-op rather than an error, so without this guard execution falls
	// through to the field sync — which can only scope by entity ID — and
	// mutates a foreign group's fields before the scoped read at the end
	// turns the request into a 404. Fail closed up front instead, so any
	// edge added to this function later inherits the check.
	if data.ID == uuid.Nil {
		err := &ent.NotFoundError{}
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// See EntityRepository.Create for the rationale on these cross-group
	// reference checks. Applied before the update so a rejected request never
	// mutates the row.
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	if err := assertTagsInGroup(ctx, r.db.Tag, gid, data.TagIDs); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	// parentID may come back rewritten; see repo_entity_location.go.
	parentID, locationOverride, err := resolveMove(ctx, r.db.Entity, gid, data.ID, data.ParentID, data.LocationID)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	span.SetAttributes(attribute.Bool("entity.location_override.set", locationOverride != uuid.Nil))

	q := r.db.Entity.Update().Where(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))).
		SetName(data.Name).
		SetDescription(data.Description).
		SetSerialNumber(data.SerialNumber).
		SetModelNumber(data.ModelNumber).
		SetManufacturer(data.Manufacturer).
		SetArchived(data.Archived).
		SetPurchaseFrom(data.PurchaseFrom).
		SetPurchasePrice(data.PurchasePrice).
		SetEstimatedMarketValueJustification(data.EstimatedMarketValueJustification).
		SetSoldTo(data.SoldTo).
		SetSoldPrice(data.SoldPrice).
		SetSoldNotes(data.SoldNotes).
		SetNotes(data.Notes).
		SetLifetimeWarranty(data.LifetimeWarranty).
		SetNotifyWarrantyExpiration(data.NotifyWarrantyExpiration).
		SetInsured(data.Insured).
		SetWarrantyDetails(data.WarrantyDetails).
		SetQuantity(data.Quantity).
		SetAssetID(int64(data.AssetID)).
		SetSyncChildEntityLocations(data.SyncChildEntityLocations)

	// Date fields are nullable. Writing types.Date{}.Time() would persist
	// the 0001-01-01 sentinel that ZeroOutTimeFields then has to chase —
	// clear the column instead so absent dates round-trip as NULL/"".
	if t := data.PurchaseDate.Time(); t.IsZero() {
		q.ClearPurchaseDate()
	} else {
		q.SetPurchaseDate(t)
	}
	if data.EstimatedMarketValue == nil {
		q.ClearEstimatedMarketValue()
	} else {
		q.SetEstimatedMarketValue(*data.EstimatedMarketValue)
	}
	if t := data.EstimatedMarketValueDate.Time(); t.IsZero() {
		q.ClearEstimatedMarketValueDate()
	} else {
		q.SetEstimatedMarketValueDate(t)
	}
	if t := data.SoldDate.Time(); t.IsZero() {
		q.ClearSoldDate()
	} else {
		q.SetSoldDate(t)
	}
	if t := data.WarrantyExpires.Time(); t.IsZero() {
		q.ClearWarrantyExpires()
	} else {
		q.SetWarrantyExpires(t)
	}

	if data.EntityTypeID != uuid.Nil {
		q.SetEntityTypeID(data.EntityTypeID)
	}

	tagsCtx, tagsSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.tags")
	currentTags, err := r.db.Entity.Query().
		Where(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))).
		QueryTag().All(tagsCtx)
	if err != nil {
		recordSpanError(tagsSpan, err)
		tagsSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	set := newIDSet(currentTags)

	added := 0
	for _, l := range data.TagIDs {
		if set.Contains(l) {
			set.Remove(l)
			continue
		}
		q.AddTagIDs(l)
		added++
	}

	removed := set.Len()
	if removed > 0 {
		q.RemoveTagIDs(set.Slice()...)
	}
	tagsSpan.SetAttributes(
		attribute.Int("tags.added.count", added),
		attribute.Int("tags.removed.count", removed),
	)
	tagsSpan.End()

	if parentID != uuid.Nil {
		q.SetParentID(parentID)
	} else {
		q.ClearParent()
	}

	if locationOverride != uuid.Nil {
		q.SetLocationID(locationOverride)
	} else {
		q.ClearLocation()
	}

	_, execSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.exec")
	err = q.Exec(ctx)
	if err != nil {
		recordSpanError(execSpan, err)
		execSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	execSpan.End()

	// Sync means "children have no location of their own", so drop theirs.
	// Only the location column: touching parent here is what flattened the
	// hierarchy on every save before #1591.
	if data.SyncChildEntityLocations {
		syncCtx, syncSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.syncChildLocations")
		cleared, err := clearChildLocationOverrides(syncCtx, r.db.Entity, gid, data.ID)
		if err != nil {
			recordSpanError(syncSpan, err)
			syncSpan.End()
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		syncSpan.SetAttributes(attribute.Int("children.location_overrides.cleared", cleared))
		syncSpan.End()
	}

	fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateByGroup.fields",
		trace.WithAttributes(attribute.Int("fields.input.count", len(data.Fields))))
	fields, err := r.db.EntityField.Query().
		Where(entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid)))).
		All(fieldsCtx)
	if err != nil {
		recordSpanError(fieldsSpan, err)
		fieldsSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	fieldIds := newIDSet(fields)
	fieldsSpan.SetAttributes(attribute.Int("fields.existing.count", len(fields)))

	createdFields := 0
	updatedFields := 0
	// Update Existing Fields
	for _, f := range data.Fields {
		if f.ID == uuid.Nil {
			create := r.db.EntityField.Create().
				SetEntityID(data.ID).
				SetType(entityfield.Type(f.Type)).
				SetName(f.Name).
				SetTextValue(f.TextValue).
				SetNumberValue(f.NumberValue).
				SetBooleanValue(f.BooleanValue)
			if f.TimeValue != nil {
				create.SetTimeValue(f.TimeValue.Time)
			} else if entityfield.Type(f.Type) == entityfield.TypeTime {
				create.SetTimeValue(time.Time{})
			}
			_, err = create.Save(fieldsCtx)
			if err != nil {
				recordSpanError(fieldsSpan, err)
				fieldsSpan.End()
				recordSpanError(span, err)
				return EntityOut{}, err
			}
			createdFields++
			continue
		}

		opt := r.db.EntityField.Update().
			Where(
				entityfield.ID(f.ID),
				entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))),
			).
			SetType(entityfield.Type(f.Type)).
			SetName(f.Name).
			SetTextValue(f.TextValue).
			SetNumberValue(f.NumberValue).
			SetBooleanValue(f.BooleanValue)
		if f.TimeValue != nil {
			opt.SetTimeValue(f.TimeValue.Time)
		} else if entityfield.Type(f.Type) == entityfield.TypeTime {
			opt.SetTimeValue(time.Time{})
		}

		_, err = opt.Save(fieldsCtx)
		if err != nil {
			recordSpanError(fieldsSpan, err)
			fieldsSpan.End()
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		updatedFields++

		fieldIds.Remove(f.ID)
	}

	deletedFields := 0
	if fieldIds.Len() > 0 {
		deletedFields, err = r.db.EntityField.Delete().
			Where(
				entityfield.IDIn(fieldIds.Slice()...),
				entityfield.HasEntityWith(entity.ID(data.ID), entity.HasGroupWith(group.ID(gid))),
			).Exec(fieldsCtx)
		if err != nil {
			recordSpanError(fieldsSpan, err)
			fieldsSpan.End()
			recordSpanError(span, err)
			return EntityOut{}, err
		}
	}
	fieldsSpan.SetAttributes(
		attribute.Int("fields.created.count", createdFields),
		attribute.Int("fields.updated.count", updatedFields),
		attribute.Int("fields.deleted.count", deletedFields),
	)
	fieldsSpan.End()

	r.publishMutationEvent(gid)
	// Fetch the returned record scoped to the caller's group. The update above is
	// group-scoped and a no-op across tenants, so an unscoped GetOne would return
	// another group's entity in the response body. GetOneByGroup returns not-found
	// for a foreign entity, matching the 404 behavior of GET/DELETE.
	out, err := r.GetOneByGroup(ctx, gid, data.ID)
	recordSpanError(span, err)
	return out, err
}

// ErrOptimisticConflict is returned when an atomic updated_at precondition fails.
var ErrOptimisticConflict = errors.New("optimistic concurrency conflict: entity was modified concurrently")

// ClaimEntityUpdate atomically checks that the entity's updated_at matches
// expected (at millisecond precision) and bumps updated_at so concurrent
// callers holding the same precondition cannot both pass.
func (r *EntityRepository) ClaimEntityUpdate(ctx context.Context, gid, id uuid.UUID, expected time.Time) error {
	base := expected.UTC().Truncate(time.Millisecond)
	affected, err := r.db.Entity.Update().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
			entity.UpdatedAtGTE(base),
			entity.UpdatedAtLT(base.Add(time.Millisecond)),
		).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrOptimisticConflict
	}
	return nil
}

// TouchUpdatedAt bumps an entity's updated_at timestamp within the given group
// so incremental sync consumers observe field and attachment mutations.
func (r *EntityRepository) TouchUpdatedAt(ctx context.Context, gid, id uuid.UUID) error {
	_, err := r.db.Entity.Update().
		Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
		SetUpdatedAt(time.Now().UTC()).
		Save(ctx)
	return err
}

func (r *EntityRepository) GetAllZeroImportRef(ctx context.Context, gid uuid.UUID) ([]uuid.UUID, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllZeroImportRef",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	var ids []uuid.UUID

	err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.Or(
				entity.ImportRefEQ(""),
				entity.ImportRefIsNil(),
			),
		).
		Select(entity.FieldID).
		Scan(ctx, &ids)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}

	span.SetAttributes(attribute.Int("entities.count", len(ids)))
	return ids, nil
}

// patchSyncTags reconciles an entity's tag set against want: tags in want
// but not currently attached are added; currently attached tags absent from
// want are removed. want must be non-nil — callers omit the call entirely
// when the patch doesn't touch tags.
func patchSyncTags(ctx context.Context, tx *ent.Tx, gid, id uuid.UUID, want []uuid.UUID) error {
	tagsCtx, tagsSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.tags",
		trace.WithAttributes(attribute.Int("tags.input.count", len(want))))
	defer tagsSpan.End()

	currentTags, err := tx.Entity.Query().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).QueryTag().All(tagsCtx)
	if err != nil {
		recordSpanError(tagsSpan, err)
		return err
	}
	set := newIDSet(currentTags)

	addTags := []uuid.UUID{}
	for _, l := range want {
		if set.Contains(l) {
			set.Remove(l)
		} else {
			addTags = append(addTags, l)
		}
	}

	if len(addTags) > 0 {
		if err := tx.Entity.Update().
			Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
			AddTagIDs(addTags...).
			Exec(tagsCtx); err != nil {
			recordSpanError(tagsSpan, err)
			return err
		}
	}
	if set.Len() > 0 {
		if err := tx.Entity.Update().
			Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
			RemoveTagIDs(set.Slice()...).
			Exec(tagsCtx); err != nil {
			recordSpanError(tagsSpan, err)
			return err
		}
	}
	tagsSpan.SetAttributes(
		attribute.Int("tags.added.count", len(addTags)),
		attribute.Int("tags.removed.count", set.Len()),
	)
	return nil
}

func (r *EntityRepository) Patch(ctx context.Context, gid, id uuid.UUID, data EntityPatch) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Patch",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
			attribute.Bool("patch.import_ref.set", data.ImportRef != nil),
			attribute.Bool("patch.quantity.set", data.Quantity != nil),
			attribute.Bool("patch.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("patch.entity_type_id.set", data.EntityTypeID != uuid.Nil),
			attribute.Bool("patch.tag_ids.set", data.TagIDs != nil),
			attribute.Bool("patch.archived.set", data.Archived != nil),
		))
	defer span.End()

	// See EntityRepository.Create for the rationale on these cross-group
	// reference checks. data.TagIDs == nil means "leave tags alone"; a non-nil
	// (possibly empty) slice means "set tags to this exact list", and only the
	// latter needs validation.
	if err := assertEntityInGroup(ctx, r.db.Entity, gid, data.ParentID); err != nil {
		recordSpanError(span, err)
		return err
	}
	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return err
	}
	if data.TagIDs != nil {
		if err := assertTagsInGroup(ctx, r.db.Tag, gid, data.TagIDs); err != nil {
			recordSpanError(span, err)
			return err
		}
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during entity patch")
			}
		}
	}()

	q := tx.Entity.Update().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		)

	if data.ImportRef != nil {
		q.SetImportRef(*data.ImportRef)
	}

	if data.Quantity != nil {
		if err := validateQuantity("patch entity", *data.Quantity); err != nil {
			recordSpanError(span, err)
			return err
		}

		q.SetQuantity(*data.Quantity)
	}

	switch {
	case data.LocationID != uuid.Nil:
		// Validate against the parent we'll end up with, not the one we were
		// handed — a location-only patch doesn't carry a parent.
		parentID := data.ParentID
		if parentID == uuid.Nil {
			current, err := tx.Entity.Query().
				Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).
				QueryParent().
				OnlyID(ctx)
			if err != nil && !ent.IsNotFound(err) {
				recordSpanError(span, err)
				return err
			}
			if err == nil {
				parentID = current
			}
		}

		resolvedParent, override, err := resolveMove(ctx, tx.Entity, gid, id, parentID, data.LocationID)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		if resolvedParent != uuid.Nil {
			q.SetParentID(resolvedParent)
		}
		if override != uuid.Nil {
			q.SetLocationID(override)
		} else {
			q.ClearLocation()
		}

	case data.ParentID != uuid.Nil:
		if err := assertNoPlacementLoop(ctx, tx.Entity, gid, id, data.ParentID, uuid.Nil); err != nil {
			recordSpanError(span, err)
			return err
		}
		q.SetParentID(data.ParentID)

		// Moving under a location makes any override redundant, and leaving it
		// breaks the invariant the read paths rely on.
		parentIsLocation, err := tx.Entity.Query().
			Where(
				entity.ID(data.ParentID),
				entity.HasGroupWith(group.ID(gid)),
				entity.HasEntityTypeWith(entitytype.IsLocation(true)),
			).
			Exist(ctx)
		if err != nil {
			recordSpanError(span, err)
			return err
		}
		if parentIsLocation {
			q.ClearLocation()
		}
	}

	if data.EntityTypeID != uuid.Nil {
		q.SetEntityTypeID(data.EntityTypeID)
	}

	if data.Archived != nil {
		q.SetArchived(*data.Archived)
	}

	_, execSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.exec")
	err = q.Exec(ctx)
	if err != nil {
		recordSpanError(execSpan, err)
		execSpan.End()
		recordSpanError(span, err)
		return err
	}
	execSpan.End()

	if data.TagIDs != nil {
		if err := patchSyncTags(ctx, tx, gid, id, data.TagIDs); err != nil {
			recordSpanError(span, err)
			return err
		}
	}

	// A parent change deliberately leaves children alone: they stay attached
	// to this entity and follow it through the ancestor chain (#1591).

	_, commitSpan := entityTracer().Start(ctx, "repo.EntityRepository.Patch.commit")
	if err := tx.Commit(); err != nil {
		recordSpanError(commitSpan, err)
		commitSpan.End()
		recordSpanError(span, err)
		return err
	}
	commitSpan.End()
	committed = true

	r.publishMutationEvent(gid)
	return nil
}

func (r *EntityRepository) GetAllCustomFieldValues(ctx context.Context, gid uuid.UUID, name string) ([]string, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllCustomFieldValues",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("field.name", name),
		))
	defer span.End()

	type st struct {
		Value string `json:"text_value"`
	}

	var values []st

	err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
		).
		QueryFields().
		Where(
			entityfield.Name(name),
		).
		Unique(true).
		Select(entityfield.FieldTextValue).
		Scan(ctx, &values)
	if err != nil {
		wrapped := fmt.Errorf("failed to get field values: %w", err)
		recordSpanError(span, wrapped)
		return nil, wrapped
	}

	valueStrings := lo.Map(values, func(f st, _ int) string {
		return f.Value
	})

	span.SetAttributes(attribute.Int("values.count", len(valueStrings)))
	return valueStrings, nil
}

func (r *EntityRepository) GetAllCustomFieldNames(ctx context.Context, gid uuid.UUID) ([]string, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllCustomFieldNames",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	type st struct {
		Name string `json:"name"`
	}

	var fields []st

	err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
		).
		QueryFields().
		Unique(true).
		Order(ent.Asc(entityfield.FieldName)).
		Select(entityfield.FieldName).
		Scan(ctx, &fields)
	if err != nil {
		wrapped := fmt.Errorf("failed to get custom fields: %w", err)
		recordSpanError(span, wrapped)
		return nil, wrapped
	}

	fieldNames := lo.Map(fields, func(f st, _ int) string {
		return f.Name
	})

	span.SetAttributes(attribute.Int("names.count", len(fieldNames)))
	return fieldNames, nil
}

// ZeroOutTimeFields sets all date fields to the beginning of the day.
func (r *EntityRepository) ZeroOutTimeFields(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	q := r.db.Entity.Query().Where(
		entity.HasGroupWith(group.ID(gid)),
		entity.Or(
			entity.PurchaseDateNotNil(),
			entity.PurchaseFromLT("0002-01-01"),
			entity.SoldDateNotNil(),
			entity.SoldToLT("0002-01-01"),
			entity.WarrantyExpiresNotNil(),
			entity.WarrantyDetailsLT("0002-01-01"),
		),
	)

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields.load")
	entities, err := q.All(loadCtx)
	if err != nil {
		wrapped := fmt.Errorf("ZeroOutTimeFields() -> failed to get entities: %w", err)
		recordSpanError(loadSpan, wrapped)
		loadSpan.End()
		recordSpanError(span, wrapped)
		return -1, wrapped
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(entities)))
	loadSpan.End()

	// Normalize in UTC, not in t's own zone. Drivers may return a date-only
	// column in the server's local zone (pgx does), and re-zeroing that value
	// in place would write back the previous calendar day — turning a
	// cosmetic read shift into permanent data loss.
	toDateOnly := func(t time.Time) time.Time {
		return types.DateFromDBTime(t).Time()
	}

	_, updateSpan := entityTracer().Start(ctx, "repo.EntityRepository.ZeroOutTimeFields.update",
		trace.WithAttributes(attribute.Int("entities.count", len(entities))))
	defer func() {
		updateSpan.End()
	}()

	updated := 0

	for _, e := range entities {
		updateQ := r.db.Entity.Update().Where(entity.ID(e.ID))

		if !e.PurchaseDate.IsZero() {
			switch {
			case e.PurchaseDate.Year() < 100:
				updateQ.ClearPurchaseDate()
			default:
				updateQ.SetPurchaseDate(toDateOnly(e.PurchaseDate))
			}
		} else {
			updateQ.ClearPurchaseDate()
		}

		if !e.SoldDate.IsZero() {
			switch {
			case e.SoldDate.Year() < 100:
				updateQ.ClearSoldDate()
			default:
				updateQ.SetSoldDate(toDateOnly(e.SoldDate))
			}
		} else {
			updateQ.ClearSoldDate()
		}

		if !e.WarrantyExpires.IsZero() {
			switch {
			case e.WarrantyExpires.Year() < 100:
				updateQ.ClearWarrantyExpires()
			default:
				updateQ.SetWarrantyExpires(toDateOnly(e.WarrantyExpires))
			}
		} else {
			updateQ.ClearWarrantyExpires()
		}

		_, err = updateQ.Save(ctx)
		if err != nil {
			wrapped := fmt.Errorf("ZeroOutTimeFields() -> failed to update entity: %w", err)
			recordSpanError(updateSpan, wrapped)
			recordSpanError(span, wrapped)
			return updated, wrapped
		}

		updated++
	}

	updateSpan.SetAttributes(attribute.Int("entities.updated.count", updated))
	span.SetAttributes(attribute.Int("entities.updated.count", updated))
	return updated, nil
}

func (r *EntityRepository) SetPrimaryPhotos(ctx context.Context, gid uuid.UUID) (int, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.SetPrimaryPhotos",
		trace.WithAttributes(attribute.String("group.id", gid.String())))
	defer span.End()

	loadCtx, loadSpan := entityTracer().Start(ctx, "repo.EntityRepository.SetPrimaryPhotos.load")
	entityIDs, err := r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.HasAttachmentsWith(
				attachment.TypeEQ(attachment.TypePhoto),
				attachment.Not(
					attachment.And(
						attachment.Primary(true),
						attachment.TypeEQ(attachment.TypePhoto),
					),
				),
			),
		).
		IDs(loadCtx)
	if err != nil {
		recordSpanError(loadSpan, err)
		loadSpan.End()
		recordSpanError(span, err)
		return -1, err
	}
	loadSpan.SetAttributes(attribute.Int("entities.count", len(entityIDs)))
	loadSpan.End()

	updateCtx, updateSpan := entityTracer().Start(ctx, "repo.EntityRepository.SetPrimaryPhotos.update",
		trace.WithAttributes(attribute.Int("entities.count", len(entityIDs))))
	defer updateSpan.End()

	updated := 0
	for _, id := range entityIDs {
		a, err := r.db.Attachment.Query().
			Where(
				attachment.HasEntityWith(entity.ID(id)),
				attachment.TypeEQ(attachment.TypePhoto),
				attachment.Primary(false),
			).
			First(updateCtx)
		if err != nil {
			recordSpanError(updateSpan, err)
			recordSpanError(span, err)
			return updated, err
		}

		_, err = r.db.Attachment.UpdateOne(a).
			SetPrimary(true).
			Save(updateCtx)
		if err != nil {
			recordSpanError(updateSpan, err)
			recordSpanError(span, err)
			return updated, err
		}

		updated++
	}

	updateSpan.SetAttributes(attribute.Int("entities.updated.count", updated))
	span.SetAttributes(attribute.Int("entities.updated.count", updated))
	return updated, nil
}

// Duplicate creates a copy of an entity with configurable options for what data to copy.
func (r *EntityRepository) Duplicate(ctx context.Context, gid, id uuid.UUID, options DuplicateOptions) (EntityOut, error) { //nolint:gocyclo // copies entity, fields, attachments, and maintenance
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.source_id", id.String()),
			attribute.Bool("options.copy_maintenance", options.CopyMaintenance),
			attribute.Bool("options.copy_attachments", options.CopyAttachments),
			attribute.Bool("options.copy_custom_fields", options.CopyCustomFields),
			attribute.String("options.copy_prefix", options.CopyPrefix),
		))
	defer span.End()

	tx, err := r.db.Tx(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	committed := false
	defer func() {
		if !committed {
			if err := tx.Rollback(); err != nil {
				log.Warn().Err(err).Msg("failed to rollback transaction during entity duplication")
			}
		}
	}()

	// Get the original entity with all its data
	originalEntity, err := r.getOneTx(ctx, tx, entity.ID(id), entity.HasGroupWith(group.ID(gid)))
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	nextAssetID, err := r.GetHighestAssetIDTx(ctx, tx, gid)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	nextAssetID++

	if options.CopyPrefix == "" {
		options.CopyPrefix = "Copy of "
	}

	newEntityID := uuid.New()
	span.SetAttributes(
		attribute.String("entity.new_id", newEntityID.String()),
		attribute.Int64("entity.new_asset_id", int64(nextAssetID)),
	)

	entityCtx, entitySpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.entity")
	entityBuilder := tx.Entity.Create().
		SetID(newEntityID).
		SetName(options.CopyPrefix + originalEntity.Name).
		SetDescription(originalEntity.Description).
		SetQuantity(originalEntity.Quantity).
		SetGroupID(gid).
		SetAssetID(int64(nextAssetID)).
		SetSerialNumber(originalEntity.SerialNumber).
		SetModelNumber(originalEntity.ModelNumber).
		SetManufacturer(originalEntity.Manufacturer).
		SetLifetimeWarranty(originalEntity.LifetimeWarranty).
		SetWarrantyDetails(originalEntity.WarrantyDetails).
		SetPurchaseFrom(originalEntity.PurchaseFrom).
		SetPurchasePrice(originalEntity.PurchasePrice).
		SetEstimatedMarketValueJustification(originalEntity.EstimatedMarketValueJustification).
		SetSoldTo(originalEntity.SoldTo).
		SetSoldPrice(originalEntity.SoldPrice).
		SetSoldNotes(originalEntity.SoldNotes).
		SetNotes(originalEntity.Notes).
		SetInsured(originalEntity.Insured).
		SetArchived(originalEntity.Archived).
		SetSyncChildEntityLocations(originalEntity.SyncChildEntityLocations)

	// Skip Set on zero dates so the duplicate's nullable date columns end up
	// NULL rather than the 0001-01-01 sentinel.
	if t := originalEntity.PurchaseDate.Time(); !t.IsZero() {
		entityBuilder.SetPurchaseDate(t)
	}
	if originalEntity.EstimatedMarketValue != nil {
		entityBuilder.SetEstimatedMarketValue(*originalEntity.EstimatedMarketValue)
	}
	if t := originalEntity.EstimatedMarketValueDate.Time(); !t.IsZero() {
		entityBuilder.SetEstimatedMarketValueDate(t)
	}
	if t := originalEntity.SoldDate.Time(); !t.IsZero() {
		entityBuilder.SetSoldDate(t)
	}
	if t := originalEntity.WarrantyExpires.Time(); !t.IsZero() {
		entityBuilder.SetWarrantyExpires(t)
	}

	if originalEntity.Parent != nil {
		entityBuilder.SetParentID(originalEntity.Parent.ID)
	}

	// Read the raw edge, not originalEntity.Location — that one is resolved, so
	// copying it would pin a duplicate that should have kept inheriting.
	srcLocationID, err := tx.Entity.Query().Where(entity.ID(id)).QueryLocation().OnlyID(ctx)
	switch {
	case err == nil:
		entityBuilder.SetLocationID(srcLocationID)
	case !ent.IsNotFound(err):
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	if originalEntity.EntityType != nil {
		entityBuilder.SetEntityTypeID(originalEntity.EntityType.ID)
	}

	// Add tags
	if len(originalEntity.Tags) > 0 {
		tagIDs := lo.Map(originalEntity.Tags, func(tag TagSummary, _ int) uuid.UUID {
			return tag.ID
		})
		entityBuilder.AddTagIDs(tagIDs...)
	}

	_, err = entityBuilder.Save(entityCtx)
	if err != nil {
		recordSpanError(entitySpan, err)
		entitySpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	entitySpan.End()

	// Copy custom fields if requested
	if options.CopyCustomFields {
		fieldsCtx, fieldsSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.fields",
			trace.WithAttributes(attribute.Int("fields.count", len(originalEntity.Fields))))
		copied := 0
		for _, field := range originalEntity.Fields {
			fb := tx.EntityField.Create().
				SetEntityID(newEntityID).
				SetType(entityfield.Type(field.Type)).
				SetName(field.Name).
				SetTextValue(field.TextValue).
				SetNumberValue(field.NumberValue).
				SetBooleanValue(field.BooleanValue)
			if field.TimeValue != nil {
				fb.SetTimeValue(field.TimeValue.Time)
			} else if entityfield.Type(field.Type) == entityfield.TypeTime {
				fb.SetTimeValue(time.Time{})
			}
			_, err = fb.Save(fieldsCtx)
			if err != nil {
				recordSpanError(fieldsSpan, err)
				log.Warn().Err(err).Str("field_name", field.Name).Msg("failed to copy custom field during duplication")
				continue
			}
			copied++
		}
		fieldsSpan.SetAttributes(attribute.Int("fields.copied.count", copied))
		fieldsSpan.End()
	}

	// Copy attachments if requested
	if options.CopyAttachments {
		attCtx, attSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.attachments",
			trace.WithAttributes(attribute.Int("attachments.count", len(originalEntity.Attachments))))
		copied := 0
		for _, att := range originalEntity.Attachments {
			originalAttachment, err := tx.Attachment.Query().
				Where(attachment.ID(att.ID)).
				Only(attCtx)
			if err != nil {
				recordSpanError(attSpan, err)
				log.Warn().Err(err).Str("attachment_id", att.ID.String()).Msg("failed to find attachment during duplication")
				continue
			}

			_, err = tx.Attachment.Create().
				SetEntityID(newEntityID).
				SetType(originalAttachment.Type).
				SetTitle(originalAttachment.Title).
				SetPath(originalAttachment.Path).
				SetMimeType(originalAttachment.MimeType).
				SetPrimary(originalAttachment.Primary).
				Save(attCtx)
			if err != nil {
				recordSpanError(attSpan, err)
				log.Warn().Err(err).Str("original_attachment_id", att.ID.String()).Msg("failed to copy attachment during duplication")
				continue
			}
			copied++
		}
		attSpan.SetAttributes(attribute.Int("attachments.copied.count", copied))
		attSpan.End()
	}

	// Copy maintenance entries if requested
	if options.CopyMaintenance {
		maintCtx, maintSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.maintenance")
		maintenanceEntries, err := tx.MaintenanceEntry.Query().
			Where(maintenanceentry.HasEntityWith(entity.ID(id))).
			All(maintCtx)
		if err != nil {
			recordSpanError(maintSpan, err)
		} else {
			maintSpan.SetAttributes(attribute.Int("maintenance.count", len(maintenanceEntries)))
			copied := 0
			for _, entry := range maintenanceEntries {
				_, err = tx.MaintenanceEntry.Create().
					SetEntityID(newEntityID).
					SetDate(entry.Date).
					SetScheduledDate(entry.ScheduledDate).
					SetName(entry.Name).
					SetDescription(entry.Description).
					SetCost(entry.Cost).
					Save(maintCtx)
				if err != nil {
					recordSpanError(maintSpan, err)
					log.Warn().Err(err).Str("maintenance_entry_id", entry.ID.String()).Msg("failed to copy maintenance entry during duplication")
					continue
				}
				copied++
			}
			maintSpan.SetAttributes(attribute.Int("maintenance.copied.count", copied))
		}
		maintSpan.End()
	}

	_, commitSpan := entityTracer().Start(ctx, "repo.EntityRepository.Duplicate.commit")
	if err := tx.Commit(); err != nil {
		recordSpanError(commitSpan, err)
		commitSpan.End()
		recordSpanError(span, err)
		return EntityOut{}, err
	}
	commitSpan.End()
	committed = true

	r.publishMutationEvent(gid)
	out, err := r.GetOne(ctx, newEntityID)
	recordSpanError(span, err)
	return out, err
}

// ============================================================================
// Container / Location methods (absorbed from LocationRepository)
// ============================================================================

type ContainerQuery struct {
	FilterChildren bool `json:"filterChildren" schema:"filterChildren"`
}

// GetAllContainers returns all container entities (entity_type.is_location = true) with child entity counts.
func (r *EntityRepository) GetAllContainers(ctx context.Context, gid uuid.UUID, filter ContainerQuery) ([]EntityOutCount, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetAllContainers",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("filter.children", filter.FilterChildren),
		))
	defer span.End()

	query := `--sql
		SELECT
			e.id,
			e.name,
			e.description,
			e.created_at,
			e.updated_at,
			(
				SELECT
					SUM(child.quantity)
				FROM
					entities child
				JOIN
					entity_types ct ON ct.id = child.entity_type_entities
				WHERE
					child.entity_children = e.id
					AND child.archived = false
					AND ct.is_location = false
			) as item_count
		FROM
			entities e
		JOIN
			entity_types et ON et.id = e.entity_type_entities
		WHERE
			e.group_entities = $1
			AND et.is_location = true
			{{ FILTER_CHILDREN }}
		ORDER BY
			e.name ASC
`

	if filter.FilterChildren {
		query = strings.Replace(query, "{{ FILTER_CHILDREN }}", "AND e.entity_children IS NULL", 1)
	} else {
		query = strings.Replace(query, "{{ FILTER_CHILDREN }}", "", 1)
	}

	rows, err := r.db.Sql().QueryContext(ctx, query, gid)
	if err != nil {
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	list := []EntityOutCount{}
	for rows.Next() {
		var ct EntityOutCount

		var maybeCount *float64

		err := rows.Scan(&ct.ID, &ct.Name, &ct.Description, &ct.CreatedAt, &ct.UpdatedAt, &maybeCount)
		if err != nil {
			recordSpanError(span, err)
			return nil, err
		}

		if maybeCount != nil {
			ct.ItemCount = *maybeCount
		}

		list = append(list, ct)
	}

	if err := rows.Err(); err != nil {
		recordSpanError(span, err)
		return list, err
	}
	span.SetAttributes(attribute.Int("containers.count", len(list)))
	return list, nil
}

// GetItemCountByGroup returns the summed quantity of non-archived items whose
// effective location is the given entity.
func (r *EntityRepository) GetItemCountByGroup(ctx context.Context, gid, id uuid.UUID) (float64, error) {
	counts, err := r.getChildItemCounts(ctx, gid, []uuid.UUID{id})
	if err != nil {
		return 0, err
	}
	return counts[id], nil
}

// GetContainerByGroup returns a single container entity by ID, verified to belong to a specific group.
func (r *EntityRepository) GetContainerByGroup(ctx context.Context, gid, id uuid.UUID) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.GetContainerByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	out, err := mapEntityOutErr(r.db.Entity.Query().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).
		WithGroup().
		WithParent().
		WithChildren(func(eq *ent.EntityQuery) {
			eq.Order(ent.Asc(entity.FieldName))
		}).
		WithEntityType().
		Only(ctx))
	if err != nil {
		recordSpanError(span, err)
		return out, err
	}
	span.SetAttributes(attribute.Int("entity.children.count", len(out.Children)))
	return out, nil
}

// CreateContainer creates a container entity (with a location-type entity_type).
func (r *EntityRepository) CreateContainer(ctx context.Context, gid uuid.UUID, data EntityCreate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.CreateContainer",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.name", data.Name),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
			attribute.Bool("entity.entity_type_id.set", data.EntityTypeID != uuid.Nil),
		))
	defer span.End()

	if data.ParentID != uuid.Nil {
		validateCtx, validateSpan := entityTracer().Start(ctx, "repo.EntityRepository.CreateContainer.validateParent")
		// HasGroupWith filter scopes the parent lookup to this tenant — without
		// it a caller could reparent under another group's location and surface
		// it back via the "parent not found" branch as an existence oracle.
		parentEntity, err := r.db.Entity.Query().
			Where(entity.ID(data.ParentID), entity.HasGroupWith(group.ID(gid))).
			WithEntityType().
			Only(validateCtx)
		if err != nil {
			wrapped := fmt.Errorf("parent entity not found: %w", err)
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		if parentEntity.Edges.EntityType == nil || !parentEntity.Edges.EntityType.IsLocation {
			wrapped := fmt.Errorf("locations can only have other locations as parents, not items")
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		validateSpan.End()
	}

	if err := assertEntityTypeInGroup(ctx, r.db.EntityType, gid, data.EntityTypeID); err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	q := r.db.Entity.Create().
		SetName(data.Name).
		SetDescription(data.Description).
		SetAssetID(int64(data.AssetID)).
		SetGroupID(gid)

	if data.ParentID != uuid.Nil {
		q.SetParentID(data.ParentID)
	}

	if data.EntityTypeID != uuid.Nil {
		q.SetEntityTypeID(data.EntityTypeID)
	} else {
		// Auto-resolve default "Location" entity type for the group
		etID, err := r.resolveDefaultEntityType(ctx, gid, true)
		if err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
		q.SetEntityTypeID(etID)
	}

	result, err := q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	span.SetAttributes(attribute.String("entity.id", result.ID.String()))
	result.Edges.Group = &ent.Group{ID: gid}
	r.publishMutationEvent(gid)
	return mapEntityOut(result), nil
}

// UpdateContainer updates a container entity.
func (r *EntityRepository) UpdateContainer(ctx context.Context, gid, id uuid.UUID, data EntityUpdate) (EntityOut, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.UpdateContainer",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
			attribute.String("entity.name", data.Name),
			attribute.Bool("entity.parent_id.set", data.ParentID != uuid.Nil),
		))
	defer span.End()

	if data.ParentID != uuid.Nil {
		validateCtx, validateSpan := entityTracer().Start(ctx, "repo.EntityRepository.UpdateContainer.validateParent")
		// Same tenant-scope reasoning as CreateContainer above.
		parentEntity, err := r.db.Entity.Query().
			Where(entity.ID(data.ParentID), entity.HasGroupWith(group.ID(gid))).
			WithEntityType().
			Only(validateCtx)
		if err != nil {
			wrapped := fmt.Errorf("parent entity not found: %w", err)
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		if parentEntity.Edges.EntityType == nil || !parentEntity.Edges.EntityType.IsLocation {
			wrapped := fmt.Errorf("locations can only have other locations as parents, not items")
			recordSpanError(validateSpan, wrapped)
			validateSpan.End()
			recordSpanError(span, wrapped)
			return EntityOut{}, wrapped
		}
		validateSpan.End()

		if err := assertNoPlacementLoop(ctx, r.db.Entity, gid, id, data.ParentID, uuid.Nil); err != nil {
			recordSpanError(span, err)
			return EntityOut{}, err
		}
	}

	q := r.db.Entity.Update().
		Where(
			entity.ID(id),
			entity.HasGroupWith(group.ID(gid)),
		).
		SetName(data.Name).
		SetDescription(data.Description)

	if data.ParentID != uuid.Nil {
		q.SetParentID(data.ParentID)
	} else {
		q.ClearParent()
	}

	_, err := q.Save(ctx)
	if err != nil {
		recordSpanError(span, err)
		return EntityOut{}, err
	}

	r.publishMutationEvent(gid)
	// Scope the returned record to the caller's group (see UpdateByGroup). The update
	// is group-scoped, so an unscoped GetOne would return a foreign group's entity
	// when id belongs to another tenant.
	out, err := r.GetOneByGroup(ctx, gid, id)
	recordSpanError(span, err)
	return out, err
}

// DeleteContainerByGroup deletes a container entity by group.
func (r *EntityRepository) DeleteContainerByGroup(ctx context.Context, gid, id uuid.UUID) error {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.DeleteContainerByGroup",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", id.String()),
		))
	defer span.End()

	_, err := r.db.Entity.Delete().Where(entity.ID(id), entity.HasGroupWith(group.ID(gid))).Exec(ctx)
	if err != nil {
		recordSpanError(span, err)
		return err
	}
	r.publishMutationEvent(gid)
	return nil
}

// ============================================================================
// Tree and Path methods (absorbed from LocationRepository)
// ============================================================================

type TreeItem struct {
	ID       uuid.UUID   `json:"id"`
	Name     string      `json:"name"`
	Type     string      `json:"type"`
	Children []*TreeItem `json:"children"`
}

type FlatTreeItem struct {
	ID       uuid.UUID
	Name     string
	Type     string
	ParentID uuid.UUID
	Level    int
}

type TreeQuery struct {
	WithItems bool `json:"withItems" schema:"withItems"`
}

type EntityPathType string

const (
	EntityPathTypeLocation EntityPathType = "location"
	EntityPathTypeItem     EntityPathType = "item"
)

type EntityPath struct {
	Type EntityPathType `json:"type"`
	ID   uuid.UUID      `json:"id"`
	Name string         `json:"name"`
}

func (r *EntityRepository) PathForEntity(ctx context.Context, gid, entityID uuid.UUID) ([]EntityPath, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.PathForEntity",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.String("entity.id", entityID.String()),
		))
	defer span.End()

	query := `WITH RECURSIVE entity_path AS (
		SELECT id, name, entity_children
		FROM entities
		WHERE id = $1
		AND group_entities = $2

		UNION ALL

		SELECT e.id, e.name, e.entity_children
		FROM entities e
		JOIN entity_path ep ON e.id = ep.entity_children
		WHERE e.group_entities = $2
	  )

	  SELECT id, name
	  FROM entity_path`

	queryCtx, querySpan := entityTracer().Start(ctx, "repo.EntityRepository.PathForEntity.query")
	rows, err := r.db.Sql().QueryContext(queryCtx, query, entityID, gid)
	if err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var path []EntityPath

	for rows.Next() {
		var entry EntityPath
		entry.Type = EntityPathTypeLocation
		if err := rows.Scan(&entry.ID, &entry.Name); err != nil {
			recordSpanError(querySpan, err)
			querySpan.End()
			recordSpanError(span, err)
			return nil, err
		}
		path = append(path, entry)
	}

	if err := rows.Err(); err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	querySpan.SetAttributes(attribute.Int("path.depth", len(path)))
	querySpan.End()

	// Reverse the order so that the root is first
	mutable.Reverse(path)

	span.SetAttributes(attribute.Int("path.depth", len(path)))
	return path, nil
}

func (r *EntityRepository) Tree(ctx context.Context, gid uuid.UUID, tq TreeQuery) ([]TreeItem, error) {
	ctx, span := entityTracer().Start(ctx, "repo.EntityRepository.Tree",
		trace.WithAttributes(
			attribute.String("group.id", gid.String()),
			attribute.Bool("query.with_items", tq.WithItems),
		))
	defer span.End()

	query := `
		WITH recursive entity_tree(id, NAME, parent_id, level, node_type) AS
		(
			SELECT  e.id,
					e.NAME,
					e.entity_children AS parent_id,
					0 AS level,
					CASE WHEN et.is_location THEN 'location' ELSE 'item' END AS node_type
			FROM    entities e
			JOIN    entity_types et ON et.id = e.entity_type_entities
			WHERE   e.entity_children IS NULL
			AND     e.group_entities = $1
			AND     et.is_location = true

			UNION ALL
			SELECT  c.id,
					c.NAME,
					c.entity_children AS parent_id,
					level + 1,
					CASE WHEN ct.is_location THEN 'location' ELSE 'item' END AS node_type
			FROM   entities c
			JOIN   entity_types ct ON ct.id = c.entity_type_entities
			JOIN   entity_tree p
			ON     c.entity_children = p.id
			WHERE  level < 10 -- prevent infinite loop & excessive recursion
			AND    ct.is_location = true
			AND    c.group_entities = $1
		){{ WITH_ITEMS }}

		SELECT   id,
				 NAME,
				 level,
				 parent_id,
				 node_type
		FROM    (
					SELECT  *
					FROM    entity_tree

					{{ WITH_ITEMS_FROM }}

				) tree
		ORDER BY node_type DESC, -- sort locations before items
				 level,
				 lower(NAME),
				 id`

	if tq.WithItems {
		// Items hang off their effective location. The base arm uses the
		// effective-location expression, so overridden children are picked up
		// under the location they're stored in. The recursive arm follows
		// children through their parent column and skips those whose override
		// names a location, since the base arm already placed them.
		//
		// An override is only validated as a location when it is written; if
		// its target later stops being one (its type is changed, or the type's
		// is_location flag is cleared), it is treated as unset, like NULL, and
		// the child stays under its parent instead of dropping out of the tree.
		// The same goes for an override naming another group's location: the
		// base arm only sees this group's locations, so it can't place it there.
		//
		// Both details of the recursive arm are deliberate (#1827). SQLite has no
		// real index on entity_children and relies on an automatic index over
		// (group_entities, entity_children) for this join; joining on the COALESCE
		// expression prevents that and makes the walk quadratic. The override
		// test is wrapped in a CASE so the planner can't pick
		// idx_entities_location to satisfy it, which matches nearly every row
		// and is even slower.
		eff := locationOrParentColumn("e")
		itemQuery := `, item_tree(id, NAME, parent_id, level, node_type) AS
		(
			SELECT  e.id,
					e.NAME,
					` + eff + ` as parent_id,
					0 AS level,
					'item' AS node_type
			FROM    entities e
			JOIN    entity_types et ON et.id = e.entity_type_entities
			WHERE   et.is_location = false
			AND     e.group_entities = $1
			AND     ` + eff + ` IN (SELECT id FROM entity_tree)

			UNION ALL

			SELECT  c.id,
					c.NAME,
					c.entity_children AS parent_id,
					level + 1,
					'item' AS node_type
			FROM    entities c
			JOIN    entity_types ct ON ct.id = c.entity_type_entities
			JOIN    item_tree p
			ON      c.entity_children = p.id
			WHERE   (CASE
						WHEN c.entity_location_entities IS NULL THEN 1
						WHEN EXISTS (
							SELECT  1
							FROM    entities l
							JOIN    entity_types lt ON lt.id = l.entity_type_entities
							WHERE   l.id = c.entity_location_entities
							AND     l.group_entities = $1
							AND     lt.is_location = true
						) THEN 0
						ELSE 1
					END) = 1
			AND     ct.is_location = false
			AND     c.group_entities = $1
			AND     level < 10 -- prevent infinite loop & excessive recursion
		)`

		itemsFrom := `
		UNION ALL
		SELECT  *
		FROM    item_tree`

		query = strings.ReplaceAll(query, "{{ WITH_ITEMS }}", itemQuery)
		query = strings.ReplaceAll(query, "{{ WITH_ITEMS_FROM }}", itemsFrom)
	} else {
		query = strings.ReplaceAll(query, "{{ WITH_ITEMS }}", "")
		query = strings.ReplaceAll(query, "{{ WITH_ITEMS_FROM }}", "")
	}

	queryCtx, querySpan := entityTracer().Start(ctx, "repo.EntityRepository.Tree.query")
	rows, err := r.db.Sql().QueryContext(queryCtx, query, gid)
	if err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var flatItems []FlatTreeItem
	for rows.Next() {
		var item FlatTreeItem
		if err := rows.Scan(&item.ID, &item.Name, &item.Level, &item.ParentID, &item.Type); err != nil {
			recordSpanError(querySpan, err)
			querySpan.End()
			recordSpanError(span, err)
			return nil, err
		}
		flatItems = append(flatItems, item)
	}

	if err := rows.Err(); err != nil {
		recordSpanError(querySpan, err)
		querySpan.End()
		recordSpanError(span, err)
		return nil, err
	}
	querySpan.SetAttributes(attribute.Int("flat_items.count", len(flatItems)))
	querySpan.End()

	_, buildSpan := entityTracer().Start(ctx, "repo.EntityRepository.Tree.build",
		trace.WithAttributes(attribute.Int("flat_items.count", len(flatItems))))
	tree := ConvertEntitiesToTree(flatItems)
	buildSpan.SetAttributes(attribute.Int("tree.roots.count", len(tree)))
	buildSpan.End()

	span.SetAttributes(
		attribute.Int("flat_items.count", len(flatItems)),
		attribute.Int("tree.roots.count", len(tree)),
	)
	return tree, nil
}

func ConvertEntitiesToTree(items []FlatTreeItem) []TreeItem {
	itemMap := make(map[uuid.UUID]*TreeItem, len(items))

	var rootIds []uuid.UUID

	for _, item := range items {
		node := &TreeItem{
			ID:       item.ID,
			Name:     item.Name,
			Type:     item.Type,
			Children: []*TreeItem{},
		}

		itemMap[item.ID] = node
		if item.ParentID != uuid.Nil {
			parent, ok := itemMap[item.ParentID]
			if ok {
				parent.Children = append(parent.Children, node)
			}
		} else {
			rootIds = append(rootIds, item.ID)
		}
	}

	return lo.Map(rootIds, func(id uuid.UUID, _ int) TreeItem {
		return *itemMap[id]
	})
}
