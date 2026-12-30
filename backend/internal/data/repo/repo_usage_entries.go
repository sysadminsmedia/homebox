package repo

import (
	"context"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usageentry"
)

// UsageEntryRepository stores usage events for items. An entry represents one
// time an item was used, together with the timestamp of that usage.
type UsageEntryRepository struct {
	db *ent.Client
}

type UsageEntry struct {
	ID     uuid.UUID `json:"id"`
	UsedAt time.Time `json:"usedAt"`
}

var (
	mapUsageEntryErr  = mapTErrFunc(mapUsageEntry)
	mapEachUsageEntry = mapTEachFunc(mapUsageEntry)
)

func mapUsageEntry(entry *ent.UsageEntry) UsageEntry {
	return UsageEntry{
		ID:     entry.ID,
		UsedAt: entry.UsedAt,
	}
}

// Create records a usage event for an item at the current time. The item must
// belong to the caller's group.
func (r *UsageEntryRepository) Create(ctx context.Context, gid, itemID uuid.UUID) (UsageEntry, error) {
	owned, err := r.db.Entity.Query().
		Where(entity.ID(itemID), entity.HasGroupWith(group.ID(gid))).
		Exist(ctx)
	if err != nil {
		return UsageEntry{}, err
	}
	if !owned {
		return UsageEntry{}, &ent.NotFoundError{}
	}

	entry, err := r.db.UsageEntry.Create().
		SetEntityID(itemID).
		SetUsedAt(time.Now().UTC()).
		Save(ctx)

	return mapUsageEntryErr(entry, err)
}

// GetByItemID returns the usage history for an item, newest first.
func (r *UsageEntryRepository) GetByItemID(ctx context.Context, gid, itemID uuid.UUID) ([]UsageEntry, error) {
	entries, err := r.db.UsageEntry.Query().
		Where(
			usageentry.EntityID(itemID),
			usageentry.HasEntityWith(
				entity.HasGroupWith(group.IDEQ(gid)),
			),
		).
		Order(usageentry.ByUsedAt(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		return []UsageEntry{}, err
	}

	return mapEachUsageEntry(entries), nil
}

// Delete removes a usage entry scoped to the caller's group.
func (r *UsageEntryRepository) Delete(ctx context.Context, gid, id uuid.UUID) error {
	deleted, err := r.db.UsageEntry.Delete().Where(
		usageentry.ID(id),
		usageentry.HasEntityWith(entity.HasGroupWith(group.ID(gid))),
	).Exec(ctx)
	if err != nil {
		return err
	}
	if deleted == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}
