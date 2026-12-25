package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportCreateReservesOneGroupSlot(t *testing.T) {
	ctx := context.Background()
	firstGroup, err := tRepos.Groups.GroupCreate(ctx, "export-slot-a-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)
	secondGroup, err := tRepos.Groups.GroupCreate(ctx, "export-slot-b-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	first, err := tRepos.Exports.Create(ctx, firstGroup.ID)
	require.NoError(t, err)
	assert.Equal(t, collectionExportID(firstGroup.ID), first.ID)

	_, err = tRepos.Exports.Create(ctx, firstGroup.ID)
	require.ErrorIs(t, err, ErrExportAlreadyExists)

	other, err := tRepos.Exports.Create(ctx, secondGroup.ID)
	require.NoError(t, err)
	assert.Equal(t, collectionExportID(secondGroup.ID), other.ID)

	deleted, err := tRepos.Exports.Delete(ctx, firstGroup.ID, first.ID)
	require.NoError(t, err)
	require.Equal(t, 1, deleted)

	replacement, err := tRepos.Exports.Create(ctx, firstGroup.ID)
	require.NoError(t, err)
	assert.Equal(t, first.ID, replacement.ID)
}

func TestExportCreateHonorsPreexistingRandomID(t *testing.T) {
	ctx := context.Background()
	group, err := tRepos.Groups.GroupCreate(ctx, "export-slot-legacy-"+fk.Str(4), uuid.Nil)
	require.NoError(t, err)

	legacyID := group.ID
	legacyID[0] ^= 0xff
	legacy, err := tClient.Export.Create().SetID(legacyID).SetGroupID(group.ID).Save(ctx)
	require.NoError(t, err)
	require.Equal(t, legacyID, legacy.ID)

	_, err = tRepos.Exports.Create(ctx, group.ID)
	require.ErrorIs(t, err, ErrExportAlreadyExists)
}
