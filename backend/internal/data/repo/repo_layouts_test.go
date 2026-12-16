package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type layoutFixture struct {
	locationFixture
	layoutOut LayoutOut
	rack      EntityOut
}

// newLayoutFixture makes a group with the Attic as a layout and "Rack A" inside it.
func newLayoutFixture(t *testing.T, name string) layoutFixture {
	t.Helper()
	ctx := context.Background()
	fx := newLocationFixture(t, name)

	m, err := tRepos.Layouts.Create(ctx, fx.gid, fx.attic.ID, 800, 500)
	require.NoError(t, err)

	rack, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{
		Name:         "Rack A",
		EntityTypeID: fx.attic.EntityType.ID,
		ParentID:     fx.attic.ID,
	})
	require.NoError(t, err)
	return layoutFixture{locationFixture: fx, layoutOut: m, rack: rack}
}

func box(id uuid.UUID) PlacementIn {
	return PlacementIn{EntityID: id, X: 10, Y: 20, W: 100, H: 50}
}

func TestLayouts_CreateClampsAndNeedsALocation(t *testing.T) {
	ctx := context.Background()
	fx := newLocationFixture(t, "layouts-create")

	m, err := tRepos.Layouts.Create(ctx, fx.gid, fx.attic.ID, 50, 99999)
	require.NoError(t, err)
	assert.InDelta(t, MinLayoutSize, m.Width, 1e-9)
	assert.InDelta(t, MaxLayoutSize, m.Height, 1e-9)
	assert.Equal(t, "Attic", m.Name)
	assert.Empty(t, m.Placements)

	_, err = tRepos.Layouts.Create(ctx, fx.gid, fx.attic.ID, 800, 500)
	require.ErrorIs(t, err, ErrLayoutExists)

	item, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{Name: "Drill", EntityTypeID: fx.itemType})
	require.NoError(t, err)
	_, err = tRepos.Layouts.Create(ctx, fx.gid, item.ID, 800, 500)
	require.ErrorIs(t, err, ErrNotALocation)

	other := newLocationFixture(t, "layouts-create-other")
	_, err = tRepos.Layouts.Create(ctx, other.gid, fx.basement.ID, 800, 500)
	require.ErrorIs(t, err, ErrNotALocation, "a location of another group is not found")
}

func TestLayouts_SaveLayoutPlacesTurnsAndRemoves(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-save")

	in := box(fx.rack.ID)
	in.Rotate = 270
	w := 1200.0
	out, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Width: &w, Placements: []PlacementIn{in}})
	require.NoError(t, err)
	assert.InDelta(t, 1200.0, out.Width, 1e-9)
	assert.InDelta(t, 500.0, out.Height, 1e-9)
	require.Len(t, out.Placements, 1)
	assert.Equal(t, LayoutPlacement{EntityID: fx.rack.ID, Name: "Rack A", X: 10, Y: 20, W: 100, H: 50, Rotate: -90}, out.Placements[0])

	// Placing it again moves it instead of adding a second row.
	in.X = 99
	out, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{in}})
	require.NoError(t, err)
	require.Len(t, out.Placements, 1)
	assert.InDelta(t, 99.0, out.Placements[0].X, 1e-9)

	out, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Remove: []uuid.UUID{fx.rack.ID}})
	require.NoError(t, err)
	assert.Empty(t, out.Placements)
}

func TestLayouts_OnlyEntitiesInsideTheMapAreAccepted(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-tree")

	// Basement is a location, but not inside the Attic.
	_, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(fx.basement.ID)}})
	require.ErrorIs(t, err, ErrNotOnThisLayout)

	// The layout's own location is not placed on itself.
	_, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(fx.attic.ID)}})
	require.ErrorIs(t, err, ErrNotOnThisLayout)

	// A bin two levels down is inside the layout.
	shelf, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{Name: "Shelf", EntityTypeID: fx.attic.EntityType.ID, ParentID: fx.rack.ID})
	require.NoError(t, err)
	bin, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{Name: "Bin", EntityTypeID: fx.itemType, ParentID: shelf.ID})
	require.NoError(t, err)
	out, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(bin.ID)}})
	require.NoError(t, err)
	assert.Len(t, out.Placements, 1)

	// An entity of another group is refused.
	other := newLayoutFixture(t, "layouts-tree-other")
	_, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(other.rack.ID)}})
	require.Error(t, err)
	_, err = tRepos.Layouts.SaveLayout(ctx, other.gid, fx.attic.ID, LayoutSave{})
	require.ErrorIs(t, err, ErrLayoutNotFound, "a layout of another group is not found")
}

func TestLayouts_ABadPlacementRejectsTheWholeSave(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-atomic")

	good := box(fx.rack.ID)
	bad := box(fx.rack.ID)
	bad.W = 0
	w := 2000.0
	_, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Width: &w, Placements: []PlacementIn{good, bad}})
	require.ErrorIs(t, err, ErrBadPlacement)

	// A bin outside the tree fails after the size and the first placement were written.
	_, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Width: &w, Placements: []PlacementIn{good, box(fx.basement.ID)}})
	require.ErrorIs(t, err, ErrNotOnThisLayout)

	out, err := tRepos.Layouts.Get(ctx, fx.gid, fx.attic.ID)
	require.NoError(t, err)
	assert.InDelta(t, 800.0, out.Width, 1e-9, "the size did not change")
	assert.Empty(t, out.Placements, "no placement was kept")
}

func TestLayouts_PictureAndDrawingMustBelongToTheirEntity(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-pictures")

	rackPic, err := tClient.Attachment.Create().SetEntityID(fx.rack.ID).SetTitle("Layout picture").Save(ctx)
	require.NoError(t, err)
	atticDrawing, err := tClient.Attachment.Create().SetEntityID(fx.attic.ID).SetTitle("plan.svg").Save(ctx)
	require.NoError(t, err)

	in := box(fx.rack.ID)
	in.PictureID = &rackPic.ID
	out, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{in}})
	require.NoError(t, err)
	require.NotNil(t, out.Placements[0].PictureID)
	assert.Equal(t, rackPic.ID, *out.Placements[0].PictureID)

	// The rack's picture can't be used by the attic's drawing, nor the drawing by the rack.
	_, err = tRepos.Layouts.SetDrawing(ctx, fx.gid, fx.attic.ID, &rackPic.ID)
	require.ErrorIs(t, err, ErrDrawingNotOwned)
	wrong := box(fx.rack.ID)
	wrong.PictureID = &atticDrawing.ID
	_, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{wrong}})
	require.ErrorIs(t, err, ErrPictureNotOwned)

	out, err = tRepos.Layouts.SetDrawing(ctx, fx.gid, fx.attic.ID, &atticDrawing.ID)
	require.NoError(t, err)
	require.NotNil(t, out.DrawingID)
	assert.Equal(t, atticDrawing.ID, *out.DrawingID)

	// Saving without a picture clears it; clearing the drawing works too.
	out, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(fx.rack.ID)}})
	require.NoError(t, err)
	assert.Nil(t, out.Placements[0].PictureID)
	out, err = tRepos.Layouts.SetDrawing(ctx, fx.gid, fx.attic.ID, nil)
	require.NoError(t, err)
	assert.Nil(t, out.DrawingID)
}

func TestLayouts_ListAndDelete(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-list")

	list, err := tRepos.Layouts.List(ctx, fx.gid)
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, fx.attic.ID, list[0].ID)

	other, err := tRepos.Layouts.List(ctx, newLocationFixture(t, "layouts-list-empty").gid)
	require.NoError(t, err)
	assert.Empty(t, other)

	require.NoError(t, tRepos.Layouts.Delete(ctx, fx.gid, fx.attic.ID))
	require.ErrorIs(t, tRepos.Layouts.Delete(ctx, fx.gid, fx.attic.ID), ErrLayoutNotFound)
	_, err = tRepos.Layouts.Get(ctx, fx.gid, fx.attic.ID)
	require.ErrorIs(t, err, ErrLayoutNotFound)
}

func TestLayouts_NormalizeTurn(t *testing.T) {
	for in, want := range map[float64]float64{0: 0, 90: 90, 180: 180, -180: 180, 181: -179, 270: -90, -270: 90, 360: 0, 720 + 45: 45} {
		assert.InDelta(t, want, normalizeTurn(in), 1e-9, "turn %v", in)
	}
}

func TestLayouts_ARackMovedOutIsNoLongerOnTheLayout(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-moved-out")

	out, err := tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Placements: []PlacementIn{box(fx.rack.ID)}})
	require.NoError(t, err)
	require.Len(t, out.Placements, 1)

	require.NoError(t, tClient.Entity.UpdateOneID(fx.rack.ID).SetParentID(fx.basement.ID).Exec(ctx))

	got, err := tRepos.Layouts.Get(ctx, fx.gid, fx.attic.ID)
	require.NoError(t, err)
	assert.Empty(t, got.Placements, "the moved rack is not returned, so a save of the rest is not rejected")

	w := 900.0
	_, err = tRepos.Layouts.SaveLayout(ctx, fx.gid, fx.attic.ID, LayoutSave{Width: &w})
	require.NoError(t, err)
}
