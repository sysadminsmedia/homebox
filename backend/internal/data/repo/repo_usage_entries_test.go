package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsageEntryRepository_CreateListDelete(t *testing.T) {
	items := useEntities(t, 2)
	item := items[0]
	otherItem := items[1]
	ctx := context.Background()

	before := time.Now().UTC().Add(-time.Second)

	first, err := tRepos.Usage.Create(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)
	require.NotEqual(t, uuid.Nil, first.ID)
	assert.False(t, first.UsedAt.Before(before))
	assert.WithinDuration(t, time.Now().UTC(), first.UsedAt, 5*time.Second)

	second, err := tRepos.Usage.Create(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)
	require.NotEqual(t, first.ID, second.ID)

	// An entry on another item must not appear in this item's history.
	_, err = tRepos.Usage.Create(ctx, tGroup.ID, otherItem.ID)
	require.NoError(t, err)

	entries, err := tRepos.Usage.GetByItemID(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)
	require.Len(t, entries, 2)
	assert.Equal(t, second.ID, entries[0].ID, "history must be newest first")
	assert.Equal(t, first.ID, entries[1].ID)

	// Deleting removes only the selected entry.
	require.NoError(t, tRepos.Usage.Delete(ctx, tGroup.ID, second.ID))

	entries, err = tRepos.Usage.GetByItemID(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, first.ID, entries[0].ID)

	// Deleting again (or with another group's ID) reports not found.
	require.Error(t, tRepos.Usage.Delete(ctx, tGroup.ID, second.ID))
	require.Error(t, tRepos.Usage.Delete(ctx, uuid.New(), first.ID))

	t.Cleanup(func() {
		_ = tRepos.Usage.Delete(ctx, tGroup.ID, first.ID)
	})
}

func TestUsageEntryRepository_GroupScoped(t *testing.T) {
	item := useEntities(t, 1)[0]
	ctx := context.Background()
	otherGroup := uuid.New()

	_, err := tRepos.Usage.Create(ctx, otherGroup, item.ID)
	require.Error(t, err, "creating usage for an item outside the group must fail")

	entry, err := tRepos.Usage.Create(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = tRepos.Usage.Delete(ctx, tGroup.ID, entry.ID)
	})

	entries, err := tRepos.Usage.GetByItemID(ctx, otherGroup, item.ID)
	require.NoError(t, err)
	assert.Empty(t, entries, "another group must not see this item's usage history")
}

func TestUsageEntryRepository_CascadeOnEntityDelete(t *testing.T) {
	item := useEntities(t, 1)[0]
	ctx := context.Background()

	entry, err := tRepos.Usage.Create(ctx, tGroup.ID, item.ID)
	require.NoError(t, err)

	require.NoError(t, tRepos.Entities.Delete(ctx, item.ID))

	require.Error(t, tRepos.Usage.Delete(ctx, tGroup.ID, entry.ID), "usage entries must be deleted with their item")
}
