package repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

var ErrNotAChild = errors.New("entity is not a direct child of the parent")

// SetOrder puts the given children of a parent in the given order: shelves in a
// rack, bins on a shelf. Each child's layout_order becomes its place in ids, so
// children left out of the list keep their value and sort by name among equals.
// All or nothing: every id must be a direct child of the parent, once.
func (r *LayoutRepository) SetOrder(ctx context.Context, gid, parentID uuid.UUID, ids []uuid.UUID) error {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: %s listed twice", ErrNotAChild, id)
		}
		seen[id] = struct{}{}
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return err
	}
	if err := r.setOrderTx(ctx, tx.Client(), gid, parentID, ids); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return errors.Join(err, rbErr)
		}
		return err
	}
	return tx.Commit()
}

func (r *LayoutRepository) setOrderTx(ctx context.Context, c *ent.Client, gid, parentID uuid.UUID, ids []uuid.UUID) error {
	exists, err := c.Entity.Query().Where(entity.ID(parentID), entity.HasGroupWith(group.ID(gid))).Exist(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrEntityNotFound
	}
	if len(ids) == 0 {
		return nil
	}

	n, err := c.Entity.Query().Where(
		entity.IDIn(ids...),
		entity.HasGroupWith(group.ID(gid)),
		entity.HasParentWith(entity.ID(parentID)),
	).Count(ctx)
	if err != nil {
		return err
	}
	if n != len(ids) {
		return ErrNotAChild
	}

	for i, id := range ids {
		if err := c.Entity.UpdateOneID(id).SetLayoutOrder(i).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}
