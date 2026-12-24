package repo

import (
	"context"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// PublicContact is what a logged-out visitor may learn about a collection.
type PublicContact struct {
	Message string `json:"message"`
	Details string `json:"details"`
}

// PublicContact returns the contact details to show a visitor who followed a
// link to an entity or asset ID; either may be zero. An instance with a single
// collection always answers with it. Otherwise the answer is empty unless the
// link identifies exactly one collection: asset IDs repeat across collections,
// and showing the wrong owner's details would be worse than showing none.
func (r *GroupRepository) PublicContact(ctx context.Context, entityID uuid.UUID, assetID AssetID) (PublicContact, error) {
	groups, err := r.db.Group.Query().Limit(2).All(ctx)
	if err != nil {
		return PublicContact{}, err
	}

	if len(groups) > 1 {
		switch {
		case entityID != uuid.Nil:
			groups, err = r.db.Group.Query().Where(group.HasEntitiesWith(entity.ID(entityID))).Limit(2).All(ctx)
		case assetID > 0:
			groups, err = r.db.Group.Query().Where(group.HasEntitiesWith(entity.AssetID(int64(assetID)))).Limit(2).All(ctx)
		default:
			groups = []*ent.Group{}
		}
		if err != nil {
			return PublicContact{}, err
		}
	}

	if len(groups) != 1 {
		return PublicContact{}, nil
	}

	return PublicContact{Message: groups[0].ContactMessage, Details: groups[0].ContactDetails}, nil
}
