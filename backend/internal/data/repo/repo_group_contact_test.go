package repo

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
)

// contactFixture creates a collection with contact details and one item
// carrying assetID.
func contactFixture(t *testing.T, name string, assetID AssetID) (Group, EntityOut) {
	t.Helper()
	ctx := context.Background()

	g, err := tRepos.Groups.GroupCreate(ctx, name, uuid.Nil)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = tRepos.Groups.GroupDelete(ctx, g.ID) })

	g, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{
		Name:           name,
		Currency:       "usd",
		ContactMessage: new("message " + name),
		ContactDetails: new("details " + name),
	})
	require.NoError(t, err)

	et, err := tRepos.EntityTypes.Create(ctx, g.ID, EntityTypeCreate{Name: "Item"})
	require.NoError(t, err)

	item, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{
		Name:         name,
		EntityTypeID: et.ID,
		AssetID:      assetID,
	})
	require.NoError(t, err)

	return g, item
}

func Test_Group_Update_Contact(t *testing.T) {
	ctx := context.Background()
	g, _ := contactFixture(t, "contact-update", 0)

	assert.Equal(t, "message contact-update", g.ContactMessage)
	assert.Equal(t, "details contact-update", g.ContactDetails)

	// An update that omits the contact fields leaves them alone.
	g, err := tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{Name: "renamed", Currency: "usd"})
	require.NoError(t, err)
	assert.Equal(t, "message contact-update", g.ContactMessage)
	assert.Equal(t, "details contact-update", g.ContactDetails)

	// Blank values clear them.
	g, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{
		Name: "renamed", Currency: "usd", ContactMessage: new("  \n "), ContactDetails: new(""),
	})
	require.NoError(t, err)
	assert.Empty(t, g.ContactMessage)
	assert.Empty(t, g.ContactDetails)
}

func Test_Group_PublicContact(t *testing.T) {
	ctx := context.Background()
	const onlyA, shared, onlyB = AssetID(910001), AssetID(910002), AssetID(910003)

	a, itemA := contactFixture(t, "contact-a", onlyA)
	b, itemB := contactFixture(t, "contact-b", onlyB)
	_, _ = contactFixture(t, "contact-c", shared)
	_, _ = contactFixture(t, "contact-d", shared)

	want := func(g Group) PublicContact {
		return PublicContact{Message: g.ContactMessage, Details: g.ContactDetails}
	}

	tests := []struct {
		name     string
		entityID uuid.UUID
		assetID  AssetID
		want     PublicContact
	}{
		{name: "entity id", entityID: itemA.ID, want: want(a)},
		{name: "other entity id", entityID: itemB.ID, want: want(b)},
		{name: "unique asset id", assetID: onlyA, want: want(a)},
		{name: "asset id in two collections", assetID: shared},
		{name: "unknown entity", entityID: uuid.New()},
		{name: "unknown asset id", assetID: 999999},
		{name: "no target with several collections"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tRepos.Groups.PublicContact(ctx, tt.entityID, tt.assetID)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

// With one collection on the instance there is no doubt whose contact details
// apply, so no ID is needed.
func Test_Group_PublicContact_SingleCollection(t *testing.T) {
	ctx := context.Background()

	client, err := ent.Open("sqlite3", "file:ent-contact?mode=memory&cache=shared&_fk=1&_time_format=sqlite")
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))

	repo := NewGroupRepository(client, nil)

	got, err := repo.PublicContact(ctx, uuid.Nil, 0)
	require.NoError(t, err)
	assert.Equal(t, PublicContact{}, got, "no collections")

	g, err := repo.GroupCreate(ctx, "only", uuid.Nil)
	require.NoError(t, err)
	_, err = repo.GroupUpdate(ctx, g.ID, GroupUpdate{Name: "only", Currency: "usd", ContactDetails: new("call me")})
	require.NoError(t, err)

	got, err = repo.PublicContact(ctx, uuid.Nil, 0)
	require.NoError(t, err)
	assert.Equal(t, PublicContact{Details: "call me"}, got)

	got, err = repo.PublicContact(ctx, uuid.New(), 12)
	require.NoError(t, err)
	assert.Equal(t, PublicContact{Details: "call me"}, got)
}
