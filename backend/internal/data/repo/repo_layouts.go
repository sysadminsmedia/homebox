package repo

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitylayout"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityplacement"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entitytype"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/group"
)

// Layout sizes are clamped to this range, in layout units.
const (
	MinLayoutSize = 100.0
	MaxLayoutSize = 10000.0
)

var (
	ErrLayoutNotFound  = errors.New("layout not found")
	ErrLayoutExists    = errors.New("location is already a layout")
	ErrNotALocation    = errors.New("entity is not a location")
	ErrNotOnThisLayout = errors.New("entity is not inside the layout's location")
	ErrBadPlacement    = errors.New("placement needs a finite position and a size above zero")
	ErrPictureNotOwned = errors.New("picture is not an attachment of the placed entity")
	ErrDrawingNotOwned = errors.New("drawing is not an attachment of the layout's location")
	ErrEntityNotFound  = errors.New("entity is not in the group")
)

// LayoutRepository reads and writes layouts: a location with a size and a floor
// plan, and the placements of the entities inside it.
type LayoutRepository struct {
	db *ent.Client
}

type (
	LayoutSummary struct {
		// ID is the id of the location that is the layout.
		ID     uuid.UUID `json:"id"`
		Name   string    `json:"name"`
		Width  float64   `json:"width"`
		Height float64   `json:"height"`
	}

	LayoutPlacement struct {
		EntityID uuid.UUID `json:"entityId"`
		Name     string    `json:"name"`
		X        float64   `json:"x"`
		Y        float64   `json:"y"`
		W        float64   `json:"w"`
		H        float64   `json:"h"`
		// Rotate is in degrees, -179 to 180.
		Rotate    float64    `json:"rotate"`
		PictureID *uuid.UUID `json:"pictureId,omitempty" extensions:"x-nullable,x-omitempty"`
	}

	LayoutOut struct {
		LayoutSummary
		DrawingID  *uuid.UUID        `json:"drawingId,omitempty" extensions:"x-nullable,x-omitempty"`
		Placements []LayoutPlacement `json:"placements"`
	}

	// PlacementIn sets where one entity sits. PictureID nil clears the picture.
	PlacementIn struct {
		EntityID  uuid.UUID  `json:"entityId"`
		X         float64    `json:"x"`
		Y         float64    `json:"y"`
		W         float64    `json:"w"`
		H         float64    `json:"h"`
		Rotate    float64    `json:"rotate"`
		PictureID *uuid.UUID `json:"pictureId" extensions:"x-nullable"`
	}

	// LayoutSave is one save: a new size, placements to set, and entities to
	// take off the layout. It is applied as a whole or not at all.
	LayoutSave struct {
		Width      *float64      `json:"width"      extensions:"x-nullable"`
		Height     *float64      `json:"height"     extensions:"x-nullable"`
		Placements []PlacementIn `json:"placements"`
		Remove     []uuid.UUID   `json:"remove"`
	}
)

func clampLayoutSize(v float64) float64 {
	return math.Min(MaxLayoutSize, math.Max(MinLayoutSize, v))
}

// normalizeTurn puts a turn in degrees into -179 to 180.
func normalizeTurn(deg float64) float64 {
	deg = math.Mod(deg, 360)
	if deg > 180 {
		deg -= 360
	}
	if deg <= -180 {
		deg += 360
	}
	return deg
}

func finite(vs ...float64) bool {
	for _, v := range vs {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

func (r *LayoutRepository) layoutQuery(c *ent.Client, gid, locationID uuid.UUID) *ent.EntityLayoutQuery {
	return c.EntityLayout.Query().Where(entitylayout.HasEntityWith(
		entity.ID(locationID),
		entity.HasGroupWith(group.ID(gid)),
	))
}

func (r *LayoutRepository) toOut(ctx context.Context, c *ent.Client, m *ent.EntityLayout) (LayoutOut, error) {
	loc, err := m.QueryEntity().Only(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	out := LayoutOut{
		LayoutSummary: LayoutSummary{ID: loc.ID, Name: loc.Name, Width: m.Width, Height: m.Height},
		Placements:    []LayoutPlacement{},
	}
	if id, err := m.QueryDrawing().OnlyID(ctx); err == nil {
		out.DrawingID = &id
	} else if !ent.IsNotFound(err) {
		return LayoutOut{}, err
	}

	rows, err := c.EntityPlacement.Query().
		Where(entityplacement.HasLayoutWith(entitylayout.ID(m.ID))).
		WithEntity().
		WithPicture().
		All(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	placed := make([]uuid.UUID, 0, len(rows))
	for _, p := range rows {
		if p.Edges.Entity != nil {
			placed = append(placed, p.Edges.Entity.ID)
		}
	}
	inside, err := inTreeMany(ctx, c, placed, loc.ID)
	if err != nil {
		return LayoutOut{}, err
	}
	for _, p := range rows {
		// A rack moved to another location keeps its placement row; it is no longer on this layout.
		if p.Edges.Entity != nil && !inside[p.Edges.Entity.ID] {
			continue
		}
		mp := LayoutPlacement{X: p.X, Y: p.Y, W: p.W, H: p.H, Rotate: p.Rotate}
		if p.Edges.Entity != nil {
			mp.EntityID = p.Edges.Entity.ID
			mp.Name = p.Edges.Entity.Name
		}
		if p.Edges.Picture != nil {
			id := p.Edges.Picture.ID
			mp.PictureID = &id
		}
		out.Placements = append(out.Placements, mp)
	}
	sort.Slice(out.Placements, func(i, j int) bool {
		a, b := out.Placements[i], out.Placements[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.EntityID.String() < b.EntityID.String()
	})
	return out, nil
}

// List returns the group's layouts, by name.
func (r *LayoutRepository) List(ctx context.Context, gid uuid.UUID) ([]LayoutSummary, error) {
	rows, err := r.db.EntityLayout.Query().
		Where(entitylayout.HasEntityWith(entity.HasGroupWith(group.ID(gid)))).
		WithEntity().
		All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LayoutSummary, 0, len(rows))
	for _, m := range rows {
		if m.Edges.Entity == nil {
			continue
		}
		out = append(out, LayoutSummary{ID: m.Edges.Entity.ID, Name: m.Edges.Entity.Name, Width: m.Width, Height: m.Height})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Get returns the layout of a location with its placements.
func (r *LayoutRepository) Get(ctx context.Context, gid, locationID uuid.UUID) (LayoutOut, error) {
	m, err := r.layoutQuery(r.db, gid, locationID).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return LayoutOut{}, ErrLayoutNotFound
		}
		return LayoutOut{}, err
	}
	return r.toOut(ctx, r.db, m)
}

// Create makes a location into a layout. Sizes are clamped to MinLayoutSize and MaxLayoutSize.
func (r *LayoutRepository) Create(ctx context.Context, gid, locationID uuid.UUID, width, height float64) (LayoutOut, error) {
	if !finite(width, height) {
		return LayoutOut{}, ErrBadPlacement
	}
	isLocation, err := r.db.Entity.Query().
		Where(entity.ID(locationID), entity.HasGroupWith(group.ID(gid))).
		Where(entity.HasEntityTypeWith(entitytype.IsLocation(true))).
		Exist(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	if !isLocation {
		return LayoutOut{}, ErrNotALocation
	}
	exists, err := r.layoutQuery(r.db, gid, locationID).Exist(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	if exists {
		return LayoutOut{}, ErrLayoutExists
	}
	m, err := r.db.EntityLayout.Create().
		SetEntityID(locationID).
		SetWidth(clampLayoutSize(width)).
		SetHeight(clampLayoutSize(height)).
		Save(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	return r.toOut(ctx, r.db, m)
}

// Delete turns a layout back into a plain location. Its placements go with it.
func (r *LayoutRepository) Delete(ctx context.Context, gid, locationID uuid.UUID) error {
	n, err := r.db.EntityLayout.Delete().Where(entitylayout.HasEntityWith(
		entity.ID(locationID),
		entity.HasGroupWith(group.ID(gid)),
	)).Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrLayoutNotFound
	}
	return nil
}

// SetDrawing sets the layout's floor plan to an attachment of its location, or
// clears it when attachmentID is nil.
func (r *LayoutRepository) SetDrawing(ctx context.Context, gid, locationID uuid.UUID, attachmentID *uuid.UUID) (LayoutOut, error) {
	m, err := r.layoutQuery(r.db, gid, locationID).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return LayoutOut{}, ErrLayoutNotFound
		}
		return LayoutOut{}, err
	}
	upd := r.db.EntityLayout.UpdateOne(m)
	if attachmentID == nil {
		upd.ClearDrawing()
	} else {
		owned, err := r.db.Attachment.Query().
			Where(attachment.ID(*attachmentID), attachment.HasEntityWith(entity.ID(locationID))).
			Exist(ctx)
		if err != nil {
			return LayoutOut{}, err
		}
		if !owned {
			return LayoutOut{}, ErrDrawingNotOwned
		}
		upd.SetDrawingID(*attachmentID)
	}
	m, err = upd.Save(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	return r.toOut(ctx, r.db, m)
}

// inTree reports whether id is below rootID through the parent chain.
func inTree(ctx context.Context, c *ent.Client, id, rootID uuid.UUID) (bool, error) {
	// A parent chain is shallow; the bound only stops a bad cycle.
	for range 1000 {
		parents, err := c.Entity.Query().Where(entity.ID(id)).QueryParent().IDs(ctx)
		if err != nil {
			return false, err
		}
		if len(parents) == 0 {
			return false, nil
		}
		if parents[0] == rootID {
			return true, nil
		}
		id = parents[0]
	}
	return false, nil
}

// inTreeMany reports, for each id, whether it is below rootID through the parent chain. It reads one level of
// parents for all the ids at once, so the number of queries is the depth, not the number of ids.
func inTreeMany(ctx context.Context, c *ent.Client, ids []uuid.UUID, rootID uuid.UUID) (map[uuid.UUID]bool, error) {
	out := make(map[uuid.UUID]bool, len(ids))
	// cursor is where each id's chain has got to.
	cursor := make(map[uuid.UUID]uuid.UUID, len(ids))
	for _, id := range ids {
		cursor[id] = id
	}
	// A parent chain is shallow; the bound only stops a bad cycle.
	for range 1000 {
		if len(cursor) == 0 {
			break
		}
		at := make([]uuid.UUID, 0, len(cursor))
		seen := map[uuid.UUID]bool{}
		for _, v := range cursor {
			if !seen[v] {
				seen[v] = true
				at = append(at, v)
			}
		}
		rows, err := c.Entity.Query().Where(entity.IDIn(at...)).WithParent().All(ctx)
		if err != nil {
			return nil, err
		}
		parentOf := make(map[uuid.UUID]uuid.UUID, len(rows))
		for _, r := range rows {
			if r.Edges.Parent != nil {
				parentOf[r.ID] = r.Edges.Parent.ID
			}
		}
		for id, pos := range cursor {
			parent, ok := parentOf[pos]
			switch {
			case !ok:
				delete(cursor, id)
			case parent == rootID:
				out[id] = true
				delete(cursor, id)
			default:
				cursor[id] = parent
			}
		}
	}
	return out, nil
}

// SaveLayout applies a whole layout in one transaction: the size, the
// placements and the removals. Any invalid placement rejects all of it.
func (r *LayoutRepository) SaveLayout(ctx context.Context, gid, locationID uuid.UUID, in LayoutSave) (LayoutOut, error) {
	for _, p := range in.Placements {
		if !finite(p.X, p.Y, p.W, p.H, p.Rotate) || p.W <= 0 || p.H <= 0 {
			return LayoutOut{}, fmt.Errorf("%w: %s", ErrBadPlacement, p.EntityID)
		}
	}
	if (in.Width != nil && !finite(*in.Width)) || (in.Height != nil && !finite(*in.Height)) {
		return LayoutOut{}, ErrBadPlacement
	}

	tx, err := r.db.Tx(ctx)
	if err != nil {
		return LayoutOut{}, err
	}
	out, err := r.saveLayoutTx(ctx, tx.Client(), gid, locationID, in)
	if err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return LayoutOut{}, errors.Join(err, rbErr)
		}
		return LayoutOut{}, err
	}
	if err := tx.Commit(); err != nil {
		return LayoutOut{}, err
	}
	return out, nil
}

func (r *LayoutRepository) saveLayoutTx(ctx context.Context, c *ent.Client, gid, locationID uuid.UUID, in LayoutSave) (LayoutOut, error) {
	m, err := r.layoutQuery(c, gid, locationID).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return LayoutOut{}, ErrLayoutNotFound
		}
		return LayoutOut{}, err
	}

	if in.Width != nil || in.Height != nil {
		upd := c.EntityLayout.UpdateOne(m)
		if in.Width != nil {
			upd.SetWidth(clampLayoutSize(*in.Width))
		}
		if in.Height != nil {
			upd.SetHeight(clampLayoutSize(*in.Height))
		}
		if m, err = upd.Save(ctx); err != nil {
			return LayoutOut{}, err
		}
	}

	for _, p := range in.Placements {
		if p.EntityID == locationID {
			return LayoutOut{}, fmt.Errorf("%w: %s", ErrNotOnThisLayout, p.EntityID)
		}
		inGroup, err := c.Entity.Query().
			Where(entity.ID(p.EntityID), entity.HasGroupWith(group.ID(gid))).
			Exist(ctx)
		if err != nil {
			return LayoutOut{}, err
		}
		if !inGroup {
			return LayoutOut{}, fmt.Errorf("%w: %s", ErrEntityNotFound, p.EntityID)
		}
		below, err := inTree(ctx, c, p.EntityID, locationID)
		if err != nil {
			return LayoutOut{}, err
		}
		if !below {
			return LayoutOut{}, fmt.Errorf("%w: %s", ErrNotOnThisLayout, p.EntityID)
		}
		if p.PictureID != nil {
			owned, err := c.Attachment.Query().
				Where(attachment.ID(*p.PictureID), attachment.HasEntityWith(entity.ID(p.EntityID))).
				Exist(ctx)
			if err != nil {
				return LayoutOut{}, err
			}
			if !owned {
				return LayoutOut{}, fmt.Errorf("%w: %s", ErrPictureNotOwned, p.EntityID)
			}
		}

		existing, err := c.EntityPlacement.Query().
			Where(
				entityplacement.HasEntityWith(entity.ID(p.EntityID)),
				entityplacement.HasLayoutWith(entitylayout.ID(m.ID)),
			).
			Only(ctx)
		switch {
		case ent.IsNotFound(err):
			create := c.EntityPlacement.Create().
				SetEntityID(p.EntityID).
				SetLayoutID(m.ID).
				SetX(p.X).SetY(p.Y).SetW(p.W).SetH(p.H).
				SetRotate(normalizeTurn(p.Rotate)).
				SetNillablePictureID(p.PictureID)
			if _, err := create.Save(ctx); err != nil {
				return LayoutOut{}, err
			}
		case err != nil:
			return LayoutOut{}, err
		default:
			upd := c.EntityPlacement.UpdateOne(existing).
				SetX(p.X).SetY(p.Y).SetW(p.W).SetH(p.H).
				SetRotate(normalizeTurn(p.Rotate))
			if p.PictureID != nil {
				upd.SetPictureID(*p.PictureID)
			} else {
				upd.ClearPicture()
			}
			if _, err := upd.Save(ctx); err != nil {
				return LayoutOut{}, err
			}
		}
	}

	if len(in.Remove) > 0 {
		if _, err := c.EntityPlacement.Delete().Where(
			entityplacement.HasLayoutWith(entitylayout.ID(m.ID)),
			entityplacement.HasEntityWith(entity.IDIn(in.Remove...)),
		).Exec(ctx); err != nil {
			return LayoutOut{}, err
		}
	}

	return r.toOut(ctx, c, m)
}
