package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLayouts_SetOrderPutsChildrenInOrder(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-order")

	var shelves []uuid.UUID
	for _, name := range []string{"Alpha", "Bravo", "Charlie"} {
		s, err := tRepos.Entities.Create(ctx, fx.gid, EntityCreate{
			Name:         name,
			EntityTypeID: fx.attic.EntityType.ID,
			ParentID:     fx.rack.ID,
		})
		require.NoError(t, err)
		shelves = append(shelves, s.ID)
	}

	names := func() []string {
		out, err := tRepos.Entities.GetOneByGroup(ctx, fx.gid, fx.rack.ID)
		require.NoError(t, err)
		got := make([]string, 0, len(out.Children))
		for _, c := range out.Children {
			got = append(got, c.Name)
		}
		return got
	}
	assert.Equal(t, []string{"Alpha", "Bravo", "Charlie"}, names(), "by name until someone orders them")

	require.NoError(t, tRepos.Layouts.SetOrder(ctx, fx.gid, fx.rack.ID, []uuid.UUID{shelves[2], shelves[0], shelves[1]}))
	assert.Equal(t, []string{"Charlie", "Alpha", "Bravo"}, names())

	require.NoError(t, tRepos.Layouts.SetOrder(ctx, fx.gid, fx.rack.ID, []uuid.UUID{shelves[1], shelves[2], shelves[0]}))
	assert.Equal(t, []string{"Bravo", "Charlie", "Alpha"}, names())
}

func TestLayouts_SetOrderRefusesStrangers(t *testing.T) {
	ctx := context.Background()
	fx := newLayoutFixture(t, "layouts-order-refuse")

	err := tRepos.Layouts.SetOrder(ctx, fx.gid, fx.rack.ID, []uuid.UUID{fx.attic.ID})
	require.ErrorIs(t, err, ErrNotAChild, "the parent's own parent is not its child")

	err = tRepos.Layouts.SetOrder(ctx, fx.gid, fx.rack.ID, []uuid.UUID{uuid.New()})
	require.ErrorIs(t, err, ErrNotAChild)

	err = tRepos.Layouts.SetOrder(ctx, fx.gid, uuid.New(), nil)
	require.ErrorIs(t, err, ErrEntityNotFound)

	other := newLocationFixture(t, "layouts-order-other")
	err = tRepos.Layouts.SetOrder(ctx, other.gid, fx.rack.ID, nil)
	require.ErrorIs(t, err, ErrEntityNotFound, "another group cannot order this parent")
}
