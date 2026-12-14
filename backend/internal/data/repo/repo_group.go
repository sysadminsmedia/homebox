package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"github.com/samber/lo"
	"github.com/sysadminsmedia/homebox/backend/internal/core/permissions"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/groupinvitationtoken"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/role"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/tag"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/user"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/usergroup"
)

type GroupRepository struct {
	db               *ent.Client
	groupMapper      MapFunc[*ent.Group, Group]
	invitationMapper MapFunc[*ent.GroupInvitationToken, GroupInvitation]
	attachments      *AttachmentRepo
}

func NewGroupRepository(db *ent.Client, attachments *AttachmentRepo) *GroupRepository {
	gmap := func(g *ent.Group) Group {
		out := Group{
			ID:        g.ID,
			Name:      g.Name,
			CreatedAt: g.CreatedAt,
			UpdatedAt: g.UpdatedAt,
			Currency:  strings.ToUpper(g.Currency),
		}
		if g.LabelBaseURL != nil {
			out.LabelBaseURL = *g.LabelBaseURL
		}
		return out
	}

	imap := func(i *ent.GroupInvitationToken) GroupInvitation {
		out := GroupInvitation{
			ID:        i.ID,
			ExpiresAt: i.ExpiresAt,
			Uses:      i.Uses,
			Group:     gmap(i.Edges.Group),
		}
		if i.Edges.Role != nil {
			rs := mapRoleSummary(i.Edges.Role)
			out.Role = &rs
		}
		return out
	}

	return &GroupRepository{
		db:               db,
		groupMapper:      gmap,
		invitationMapper: imap,
		attachments:      attachments,
	}
}

type (
	Group struct {
		ID        uuid.UUID `json:"id,omitempty"`
		Name      string    `json:"name,omitempty"`
		CreatedAt time.Time `json:"createdAt,omitempty"`
		UpdatedAt time.Time `json:"updatedAt,omitempty"`
		Currency  string    `json:"currency,omitempty"`
		// LabelBaseURL is the base of links encoded in QR labels ("" = server default).
		LabelBaseURL string `json:"labelBaseUrl"`
		// Permissions are the acting user's collection permissions; only set
		// by endpoints that resolve them.
		Permissions []string `json:"permissions,omitempty"`
	}

	GroupUpdate struct {
		Name     string `json:"name"`
		Currency string `json:"currency"`
		// LabelBaseURL, when present, replaces the collection's QR label base URL.
		LabelBaseURL *string `json:"labelBaseUrl,omitempty" extensions:"x-nullable"`
	}

	GroupInvitationCreate struct {
		Token     []byte     `json:"-"`
		ExpiresAt time.Time  `json:"expiresAt"`
		Uses      int        `json:"uses"`
		RoleID    *uuid.UUID `json:"-"`
	}

	GroupInvitation struct {
		ID        uuid.UUID    `json:"id"`
		ExpiresAt time.Time    `json:"expiresAt"`
		Uses      int          `json:"uses"`
		Group     Group        `json:"group"`
		Role      *RoleSummary `json:"role,omitempty"`
	}

	GroupStatistics struct {
		TotalUsers        int     `json:"totalUsers"`
		TotalItems        int     `json:"totalItems"`
		TotalLocations    int     `json:"totalLocations"`
		TotalTags         int     `json:"totalTags"`
		TotalItemPrice    float64 `json:"totalItemPrice"`
		TotalWithWarranty int     `json:"totalWithWarranty"`
	}

	ValueOverTimeEntry struct {
		Date  time.Time `json:"date"`
		Value float64   `json:"value"`
		Name  string    `json:"name"`
	}

	ValueOverTime struct {
		PriceAtStart float64              `json:"valueAtStart"`
		PriceAtEnd   float64              `json:"valueAtEnd"`
		Start        time.Time            `json:"start"`
		End          time.Time            `json:"end"`
		Entries      []ValueOverTimeEntry `json:"entries"`
	}

	TotalsByOrganizer struct {
		ID    uuid.UUID `json:"id"`
		Name  string    `json:"name"`
		Total float64   `json:"total"`
	}
)

func (r *GroupRepository) GetAllGroups(ctx context.Context, userID uuid.UUID) ([]Group, error) {
	q := r.db.Group.Query()
	if userID != uuid.Nil {
		q.Where(group.HasUsersWith(user.ID(userID)))
	}
	return r.groupMapper.MapEachErr(q.All(ctx))
}

// GroupsByIDs returns the given groups ordered by name.
func (r *GroupRepository) GroupsByIDs(ctx context.Context, ids []uuid.UUID) ([]Group, error) {
	if len(ids) == 0 {
		return []Group{}, nil
	}
	return r.groupMapper.MapEachErr(r.db.Group.Query().
		Where(group.IDIn(ids...)).
		Order(ent.Asc(group.FieldName)).
		All(ctx))
}

func (r *GroupRepository) StatsLocationsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	var v []TotalsByOrganizer

	// Query entities that are containers (is_location=true) and sum purchase prices of their children
	q := `
		SELECT parent.id, parent.name,
			COALESCE(SUM(child.purchase_price), 0) AS total
		FROM entities parent
		JOIN entity_types et ON et.id = parent.entity_type_entities
		LEFT JOIN entities child ON child.entity_children = parent.id
			AND child.entity_type_entities IN (SELECT id FROM entity_types WHERE is_location = false)
		WHERE parent.group_entities = $1 AND et.is_location = true
		GROUP BY parent.id, parent.name
		HAVING COALESCE(SUM(child.purchase_price), 0) > 0
	`

	rows, err := r.db.Sql().QueryContext(ctx, q, gid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var item TotalsByOrganizer
		if err := rows.Scan(&item.ID, &item.Name, &item.Total); err != nil {
			return nil, err
		}
		v = append(v, item)
	}

	return v, rows.Err()
}

func (r *GroupRepository) StatsTagsByPurchasePrice(ctx context.Context, gid uuid.UUID) ([]TotalsByOrganizer, error) {
	var v []TotalsByOrganizer

	err := r.db.Tag.Query().
		Where(
			tag.HasGroupWith(group.ID(gid)),
		).
		GroupBy(tag.FieldID, tag.FieldName).
		Aggregate(func(sq *sql.Selector) string {
			entityTable := sql.Table(entity.Table)

			jt := sql.Table(tag.EntitiesTable)

			sq.Join(jt).On(sq.C(tag.FieldID), jt.C(tag.EntitiesPrimaryKey[0]))
			sq.Join(entityTable).On(jt.C(tag.EntitiesPrimaryKey[1]), entityTable.C(entity.FieldID))

			return sql.As(sql.Sum(entityTable.C(entity.FieldPurchasePrice)), "total")
		}).
		Scan(ctx, &v)
	if err != nil {
		return nil, err
	}

	return v, err
}

func (r *GroupRepository) StatsPurchasePrice(ctx context.Context, gid uuid.UUID, start, end time.Time) (*ValueOverTime, error) {
	// Get the Totals for the Start and End of the Given Time Period
	q := `
	SELECT
		SUM(CASE WHEN e.created_at < $1 THEN e.purchase_price ELSE 0 END) AS price_at_start,
		SUM(CASE WHEN e.created_at < $2 THEN e.purchase_price ELSE 0 END) AS price_at_end
	FROM entities e
	JOIN entity_types et ON et.id = e.entity_type_entities
	WHERE e.group_entities = $3 AND e.archived = false AND et.is_location = false
`
	stats := ValueOverTime{
		Start: start,
		End:   end,
	}

	var maybeStart *float64
	var maybeEnd *float64

	row := r.db.Sql().QueryRowContext(ctx, q, sqliteDateFormat(start), sqliteDateFormat(end), gid)
	err := row.Scan(&maybeStart, &maybeEnd)
	if err != nil {
		return nil, err
	}

	stats.PriceAtStart = orDefault(maybeStart, 0)
	stats.PriceAtEnd = orDefault(maybeEnd, 0)

	type itemPriceEntry struct {
		Name          string    `json:"name"`
		CreatedAt     time.Time `json:"created_at"`
		PurchasePrice float64   `json:"purchase_price"`
	}

	var v []itemPriceEntry

	// Get Created Date and Price of all entities between start and end
	err = r.db.Entity.Query().
		Where(
			entity.HasGroupWith(group.ID(gid)),
			entity.CreatedAtGTE(start),
			entity.CreatedAtLTE(end),
			entity.Archived(false),
			entity.HasEntityTypeWith(entitytype.IsLocation(false)),
		).
		Select(
			entity.FieldName,
			entity.FieldCreatedAt,
			entity.FieldPurchasePrice,
		).
		Scan(ctx, &v)

	if err != nil {
		return nil, err
	}

	stats.Entries = lo.Map(v, func(vv itemPriceEntry, _ int) ValueOverTimeEntry {
		return ValueOverTimeEntry{
			Date:  vv.CreatedAt,
			Value: vv.PurchasePrice,
		}
	})

	return &stats, nil
}

func (r *GroupRepository) StatsGroup(ctx context.Context, gid uuid.UUID) (GroupStatistics, error) {
	q := `
		SELECT
            (SELECT COUNT(*) FROM user_groups WHERE group_id = $2) AS total_users,
            (SELECT COUNT(*) FROM entities e JOIN entity_types et ON et.id = e.entity_type_entities WHERE e.group_entities = $2 AND e.archived = false AND et.is_location = false) AS total_items,
            (SELECT COUNT(*) FROM entities e JOIN entity_types et ON et.id = e.entity_type_entities WHERE e.group_entities = $2 AND et.is_location = true) AS total_locations,
            (SELECT COUNT(*) FROM tags WHERE group_tags = $2) AS total_tags,
            (SELECT SUM(e.purchase_price*e.quantity) FROM entities e JOIN entity_types et ON et.id = e.entity_type_entities WHERE e.group_entities = $2 AND e.archived = false AND et.is_location = false) AS total_item_price,
            (SELECT COUNT(*)
                FROM entities e
                JOIN entity_types et ON et.id = e.entity_type_entities
                    WHERE e.group_entities = $2
                    AND e.archived = false
                    AND et.is_location = false
                    AND (e.lifetime_warranty = true OR e.warranty_expires > $1)
                ) AS total_with_warranty;
`
	var stats GroupStatistics
	row := r.db.Sql().QueryRowContext(ctx, q, sqliteDateFormat(time.Now()), gid)

	var maybeTotalItemPrice *float64
	var maybeTotalWithWarranty *int

	err := row.Scan(&stats.TotalUsers, &stats.TotalItems, &stats.TotalLocations, &stats.TotalTags, &maybeTotalItemPrice, &maybeTotalWithWarranty)
	if err != nil {
		return GroupStatistics{}, err
	}

	stats.TotalItemPrice = orDefault(maybeTotalItemPrice, 0)
	stats.TotalWithWarranty = orDefault(maybeTotalWithWarranty, 0)

	return stats, nil
}

func (r *GroupRepository) GroupCreate(ctx context.Context, name string, userID uuid.UUID) (Group, error) {
	if userID == uuid.Nil {
		return r.groupMapper.MapErr(r.db.Group.Create().SetName(name).Save(ctx))
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return Group{}, err
	}

	g, err := tx.Group.Create().SetName(name).Save(ctx)
	if err != nil {
		_ = tx.Rollback()
		return Group{}, err
	}

	// The user creating a group is its owner and manages it with the
	// built-in Manager role. This is the only place a fresh owner membership
	// comes from outside registration.
	if _, err := tx.UserGroup.Create().
		SetUserID(userID).
		SetGroupID(g.ID).
		SetRole(usergroup.RoleOwner).
		SetRoleID(permissions.RoleIDManager).
		Save(ctx); err != nil {
		_ = tx.Rollback()
		return Group{}, err
	}

	if err := tx.Commit(); err != nil {
		return Group{}, err
	}
	return r.groupMapper.Map(g), nil
}

func (r *GroupRepository) GroupUpdate(ctx context.Context, id uuid.UUID, data GroupUpdate) (Group, error) {
	q := r.db.Group.UpdateOneID(id).
		SetName(data.Name).
		SetCurrency(strings.ToLower(data.Currency))
	if data.LabelBaseURL != nil {
		if v := strings.TrimSpace(*data.LabelBaseURL); v != "" {
			q = q.SetLabelBaseURL(strings.TrimRight(v, "/"))
		} else {
			q = q.ClearLabelBaseURL()
		}
	}
	entity, err := q.Save(ctx)

	return r.groupMapper.MapErr(entity, err)
}

func (r *GroupRepository) GroupByID(ctx context.Context, id uuid.UUID) (Group, error) {
	return r.groupMapper.MapErr(r.db.Group.Get(ctx, id))
}

// GroupDelete deletes the group and everything in it. It returns the IDs of any
// personal collections created for members who had no other membership.
func (r *GroupRepository) GroupDelete(ctx context.Context, id uuid.UUID) ([]uuid.UUID, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return nil, err
	}

	itm, err := tx.Entity.Query().
		Where(entity.HasGroupWith(group.ID(id))).
		WithAttachments().
		All(ctx)
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	// Keep attachment row operations on the same transaction.
	attachments := *r.attachments
	attachments.db = tx.Client()

	// Delete all attachments (and their files) before deleting the entities.
	for _, it := range itm {
		for _, att := range it.Edges.Attachments {
			if err := attachments.Delete(ctx, id, att.ID); err != nil {
				log.Err(err).Str("attachment_id", att.ID.String()).Msg("failed to delete attachment during group deletion")
				// Continue with other attachments even if one fails.
			}
		}
	}

	// Delete all entities from the database
	if _, err := tx.Entity.Delete().
		Where(entity.HasGroupWith(group.ID(id))).
		Exec(ctx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	// Delete any associated notifiers
	if _, err := tx.Notifier.Delete().
		Where(notifier.HasGroupWith(group.ID(id))).
		Exec(ctx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	// Move every member's default group off this one before it goes away.
	// Otherwise the FK's ON DELETE SET NULL blanks default_group_id, and a
	// member whose only collection this was is left with no tenant at all.
	members, err := tx.UserGroup.Query().
		Where(usergroup.GroupID(id)).
		All(ctx)
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	created, err := reassignDefaultGroups(ctx, tx, id, lo.Map(members, func(m *ent.UserGroup, _ int) uuid.UUID {
		return m.UserID
	}))
	if err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	// Delete the group
	if err := tx.Group.DeleteOneID(id).Exec(ctx); err != nil {
		if rerr := tx.Rollback(); rerr != nil {
			log.Error().Err(rerr).Msg("failed to rollback transaction")
		}
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

func (r *GroupRepository) InvitationGet(ctx context.Context, token []byte) (GroupInvitation, error) {
	return r.invitationMapper.MapErr(r.db.GroupInvitationToken.Query().
		Where(groupinvitationtoken.Token(token)).
		WithGroup().
		WithRole().
		Only(ctx))
}

func (r *GroupRepository) InvitationGetAll(ctx context.Context, groupID uuid.UUID) ([]GroupInvitation, error) {
	invitations, err := r.db.GroupInvitationToken.Query().
		Where(groupinvitationtoken.HasGroupWith(group.ID(groupID))).
		WithGroup().
		WithRole().
		All(ctx)
	if err != nil {
		return nil, err
	}

	return r.invitationMapper.MapEach(invitations), nil
}

func (r *GroupRepository) InvitationCreate(ctx context.Context, groupID uuid.UUID, invite GroupInvitationCreate) (GroupInvitation, error) {
	entity, err := r.db.GroupInvitationToken.Create().
		SetGroupID(groupID).
		SetToken(invite.Token).
		SetExpiresAt(invite.ExpiresAt).
		SetUses(invite.Uses).
		SetNillableRoleID(invite.RoleID).
		Save(ctx)
	if err != nil {
		return GroupInvitation{}, err
	}

	return r.InvitationGet(ctx, entity.Token)
}

func (r *GroupRepository) InvitationUpdate(ctx context.Context, id uuid.UUID, uses int) error {
	_, err := r.db.GroupInvitationToken.UpdateOneID(id).SetUses(uses).Save(ctx)
	return err
}

func (r *GroupRepository) InvitationDelete(ctx context.Context, groupID uuid.UUID, id uuid.UUID) error {
	n, err := r.db.GroupInvitationToken.Delete().
		Where(
			groupinvitationtoken.ID(id),
			groupinvitationtoken.HasGroupWith(group.ID(groupID)),
		).
		Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return &ent.NotFoundError{}
	}
	return nil
}

// InvitationPurge removes all expired invitations or those that have been used up.
// It returns the number of deleted invitations.
func (r *GroupRepository) InvitationPurge(ctx context.Context) (amount int, err error) {
	q := r.db.GroupInvitationToken.Delete()
	q.Where(groupinvitationtoken.Or(
		groupinvitationtoken.ExpiresAtLT(time.Now()),
		groupinvitationtoken.UsesLTE(0),
	))

	return q.Exec(ctx)
}

func (r *GroupRepository) IsMember(ctx context.Context, groupID, userID uuid.UUID) (bool, error) {
	return r.db.Group.Query().
		Where(group.ID(groupID), group.HasUsersWith(user.ID(userID))).
		Exist(ctx)
}

// IsOwnerOf reports whether userID has role=owner on groupID. This is the
// authoritative per-group ownership check and the only one authorization
// code should consult — there is intentionally no global owner flag.
func (r *GroupRepository) IsOwnerOf(ctx context.Context, userID, groupID uuid.UUID) (bool, error) {
	return r.db.UserGroup.Query().
		Where(
			usergroup.UserID(userID),
			usergroup.GroupID(groupID),
			usergroup.RoleEQ(usergroup.RoleOwner),
		).
		Exist(ctx)
}

// RemoveMember removes userID from groupID and, in the same transaction, moves
// the user's default group off groupID. A user left with no memberships gets a
// fresh personal collection: with zero groups every tenant-scoped route —
// including logout and self-deletion — rejects them, and only database surgery
// could restore the account. It returns the IDs of any collections it created
// so the caller can seed them.
func (r *GroupRepository) RemoveMember(ctx context.Context, groupID, userID uuid.UUID) ([]uuid.UUID, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return nil, err
	}

	n, err := tx.UserGroup.Delete().
		Where(usergroup.UserID(userID), usergroup.GroupID(groupID)).
		Exec(ctx)
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	if n == 0 {
		_ = tx.Rollback()
		return nil, &ent.NotFoundError{}
	}

	created, err := reassignDefaultGroups(ctx, tx, groupID, []uuid.UUID{userID})
	if err != nil {
		_ = tx.Rollback()
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return created, nil
}

// reassignDefaultGroups is run after userIDs have lost (or are about to lose)
// their membership in leavingGroupID. Each user whose default group is
// leavingGroupID, or unset, is pointed at another group they still belong to;
// a user with no other membership is given a new collection they own if they
// hold the global collections.create permission; otherwise their default
// collection is cleared and they wait for an invitation. Accounts without a
// collection can still use every account route. It returns the created group IDs.
func reassignDefaultGroups(ctx context.Context, tx *ent.Tx, leavingGroupID uuid.UUID, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	var created []uuid.UUID

	for _, uid := range userIDs {
		u, err := tx.User.Get(ctx, uid)
		if err != nil {
			return nil, err
		}

		remaining, err := tx.UserGroup.Query().
			Where(usergroup.UserID(uid), usergroup.GroupIDNEQ(leavingGroupID)).
			All(ctx)
		if err != nil {
			return nil, err
		}

		if len(remaining) == 0 {
			canCreate, err := userHasGlobalPermission(ctx, tx.Client(), uid, permissions.CollectionsCreate)
			if err != nil {
				return nil, err
			}
			if !canCreate {
				if err := tx.User.UpdateOneID(uid).ClearDefaultGroupID().Exec(ctx); err != nil {
					return nil, err
				}
				continue
			}
			g, err := tx.Group.Create().SetName(fmt.Sprintf("%s's Home", u.Name)).Save(ctx)
			if err != nil {
				return nil, err
			}
			if _, err := tx.UserGroup.Create().
				SetUserID(uid).
				SetGroupID(g.ID).
				SetRole(usergroup.RoleOwner).
				SetRoleID(permissions.RoleIDManager).
				Save(ctx); err != nil {
				return nil, err
			}
			if err := tx.User.UpdateOneID(uid).SetDefaultGroupID(g.ID).Exec(ctx); err != nil {
				return nil, err
			}
			created = append(created, g.ID)
			continue
		}

		if u.DefaultGroupID == nil || *u.DefaultGroupID == leavingGroupID {
			if err := tx.User.UpdateOneID(uid).SetDefaultGroupID(remaining[0].GroupID).Exec(ctx); err != nil {
				return nil, err
			}
		}
	}

	return created, nil
}

func (r *GroupRepository) InvitationDecrement(ctx context.Context, id uuid.UUID) error {
	n, err := r.db.GroupInvitationToken.Update().
		Where(
			groupinvitationtoken.ID(id),
			groupinvitationtoken.UsesGT(0),
		).
		AddUses(-1).
		Save(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("invitation used up")
	}
	return nil
}

// InvitationRefund returns a use claimed with InvitationDecrement, for when the
// registration it was reserved for fails afterwards.
func (r *GroupRepository) InvitationRefund(ctx context.Context, id uuid.UUID) error {
	return r.db.GroupInvitationToken.UpdateOneID(id).AddUses(1).Exec(ctx)
}

func (r *GroupRepository) InvitationAccept(ctx context.Context, token []byte, userID uuid.UUID) (Group, error) {
	tx, err := r.db.Tx(ctx)
	if err != nil {
		return Group{}, err
	}

	// 1. Get invitation
	invitation, err := tx.GroupInvitationToken.Query().
		Where(groupinvitationtoken.Token(token)).
		WithGroup().
		Only(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}

	// 2. Checks
	if invitation.ExpiresAt.Before(time.Now()) {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, fmt.Errorf("invitation expired")
	}
	if invitation.Uses <= 0 {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, fmt.Errorf("invitation used up")
	}

	// 3. Check membership
	isMember, err := tx.Group.Query().
		Where(group.ID(invitation.Edges.Group.ID), group.HasUsersWith(user.ID(userID))).
		Exist(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}
	if isMember {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, fmt.Errorf("user already a member of this group")
	}

	// 4. Add member with the invitation's role (default: the built-in User role).
	roleID := permissions.RoleIDUser
	if invitation.RoleID != nil {
		roleID = *invitation.RoleID
	}
	legacy := usergroup.RoleUser
	if ro, err := tx.Role.Get(ctx, roleID); err == nil && permissions.CanManageCollection(permissions.FromStrings(ro.Permissions)) {
		legacy = usergroup.RoleOwner
	}
	if _, err := tx.UserGroup.Create().
		SetUserID(userID).
		SetGroupID(invitation.Edges.Group.ID).
		SetRole(legacy).
		SetRoleID(roleID).
		Save(ctx); err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}

	// 5. Decrement uses atomically
	n, err := tx.GroupInvitationToken.Update().
		Where(
			groupinvitationtoken.ID(invitation.ID),
			groupinvitationtoken.UsesGT(0),
		).
		AddUses(-1).
		Save(ctx)
	if err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}
	if n == 0 {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, fmt.Errorf("invitation used up")
	}

	// 6. A user without a collection lands in the one they just joined.
	if _, err := tx.User.Update().
		Where(user.ID(userID), user.DefaultGroupIDIsNil()).
		SetDefaultGroupID(invitation.Edges.Group.ID).
		Save(ctx); err != nil {
		if err := tx.Rollback(); err != nil {
			log.Warn().Err(err).Msg("failed to rollback transaction")
		}
		return Group{}, err
	}

	if err := tx.Commit(); err != nil {
		return Group{}, err
	}

	return r.groupMapper.Map(invitation.Edges.Group), nil
}

// userHasGlobalPermission reports whether an enabled user holds p through one
// of their global roles.
func userHasGlobalPermission(ctx context.Context, c *ent.Client, uid uuid.UUID, p permissions.Permission) (bool, error) {
	roles, err := c.Role.Query().
		Where(role.HasUsersWith(user.ID(uid), user.Disabled(false))).
		All(ctx)
	if err != nil {
		return false, err
	}
	for _, ro := range roles {
		if permissions.FromStrings(ro.Permissions).Has(p) {
			return true, nil
		}
	}
	return false, nil
}
