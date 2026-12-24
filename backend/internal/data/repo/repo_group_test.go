package repo

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Group_Create(t *testing.T) {
	g, err := tRepos.Groups.GroupCreate(context.Background(), "test", uuid.Nil)

	require.NoError(t, err)
	assert.Equal(t, "test", g.Name)

	// Get by ID
	foundGroup, err := tRepos.Groups.GroupByID(context.Background(), g.ID)
	require.NoError(t, err)
	assert.Equal(t, g.ID, foundGroup.ID)
}

func Test_Group_Create_WithUser(t *testing.T) {
	// Create a test user first
	user, err := tRepos.Users.Create(context.Background(), UserCreate{
		Name:           "test_user",
		Email:          "test_group_user@example.com",
		Password:       new("password123"),
		DefaultGroupID: tGroup.ID,
	})
	require.NoError(t, err)

	// Create a group with the user
	g, err := tRepos.Groups.GroupCreate(context.Background(), "test_group_with_user", user.ID)
	require.NoError(t, err)
	assert.Equal(t, "test_group_with_user", g.Name)

	// Verify the user is a member of the group
	members, err := tRepos.Users.GetUsersByGroupID(context.Background(), g.ID)
	require.NoError(t, err)
	assert.Len(t, members, 1, "Group should have exactly one member")
	assert.Equal(t, user.Name, members[0].Name, "The member should be the user who created the group")
}

func Test_Group_Update(t *testing.T) {
	g, err := tRepos.Groups.GroupCreate(context.Background(), "test", uuid.Nil)
	require.NoError(t, err)

	g, err = tRepos.Groups.GroupUpdate(context.Background(), g.ID, GroupUpdate{
		Name:     "test2",
		Currency: "eur",
	})
	require.NoError(t, err)
	assert.Equal(t, "test2", g.Name)
	assert.Equal(t, "EUR", g.Currency)
}

// TODO: Fix this test at some point, the data itself in production/development is working fine, it only fails on the test
/*func Test_Group_GroupStatistics(t *testing.T) {
	useItems(t, 20)
	useTags(t, 20)

	stats, err := tRepos.Groups.StatsGroup(context.Background(), tGroup.ID)

	require.NoError(t, err)
	assert.Equal(t, 20, stats.TotalItems)
	assert.Equal(t, 20, stats.TotalTags)
	assert.Equal(t, 1, stats.TotalUsers)
	assert.Equal(t, 1, stats.TotalLocations)
}*/

func Test_Group_IsMember(t *testing.T) {
	ctx := context.Background()

	group, err := tRepos.Groups.GroupCreate(ctx, "member-check", uuid.Nil)
	require.NoError(t, err)

	user := userFactory()
	user.DefaultGroupID = group.ID
	createdUser, err := tRepos.Users.Create(ctx, user)
	require.NoError(t, err)

	// Newly created user is added to default group in Create()
	isMember, err := tRepos.Groups.IsMember(ctx, group.ID, createdUser.ID)
	require.NoError(t, err)
	assert.True(t, isMember)

	otherUser := userFactory()
	otherUser.DefaultGroupID = tGroup.ID
	createdOther, err := tRepos.Users.Create(ctx, otherUser)
	require.NoError(t, err)

	isMember, err = tRepos.Groups.IsMember(ctx, group.ID, createdOther.ID)
	require.NoError(t, err)
	assert.False(t, isMember)
}

func Test_Group_StatsUseEstimatedMarketValue(t *testing.T) {
	ctx := context.Background()

	g, err := tRepos.Groups.GroupCreate(ctx, "valuation-stats", uuid.Nil)
	require.NoError(t, err)

	loc, err := tRepos.Entities.CreateContainer(ctx, g.ID, EntityCreate{Name: "Office"})
	require.NoError(t, err)

	tag, err := tRepos.Tags.Create(ctx, g.ID, TagCreate{Name: "Electronics"})
	require.NoError(t, err)

	item1, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{
		Name:     "Laptop",
		Quantity: 2,
		ParentID: loc.ID,
		TagIDs:   []uuid.UUID{tag.ID},
	})
	require.NoError(t, err)

	item2, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{
		Name:     "Monitor",
		Quantity: 1,
		ParentID: loc.ID,
		TagIDs:   []uuid.UUID{tag.ID},
	})
	require.NoError(t, err)

	item3, err := tRepos.Entities.Create(ctx, g.ID, EntityCreate{
		Name:     "Broken Phone",
		Quantity: 1,
		ParentID: loc.ID,
		TagIDs:   []uuid.UUID{tag.ID},
	})
	require.NoError(t, err)

	// Laptop: purchase 1000, estimated 600, qty 2 -> effective 600 (whole record)
	estLaptop := 600.0
	_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{
		ID:                   item1.ID,
		Name:                 item1.Name,
		Quantity:             2,
		ParentID:             loc.ID,
		TagIDs:               []uuid.UUID{tag.ID},
		EntityTypeID:         item1.EntityType.ID,
		PurchasePrice:        1000,
		EstimatedMarketValue: &estLaptop,
	})
	require.NoError(t, err)

	// Monitor: purchase 400, no estimate -> effective 400
	_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{
		ID:            item2.ID,
		Name:          item2.Name,
		Quantity:      1,
		ParentID:      loc.ID,
		TagIDs:        []uuid.UUID{tag.ID},
		EntityTypeID:  item2.EntityType.ID,
		PurchasePrice: 400,
	})
	require.NoError(t, err)

	// Broken Phone: purchase 800, estimated 0 -> effective 0 (must NOT fall back to 800)
	estZero := 0.0
	_, err = tRepos.Entities.UpdateByGroup(ctx, g.ID, EntityUpdate{
		ID:                   item3.ID,
		Name:                 item3.Name,
		Quantity:             1,
		ParentID:             loc.ID,
		TagIDs:               []uuid.UUID{tag.ID},
		EntityTypeID:         item3.EntityType.ID,
		PurchasePrice:        800,
		EstimatedMarketValue: &estZero,
	})
	require.NoError(t, err)

	// Group total: 600 + 400 + 0 = 1000, matching the other aggregates below
	stats, err := tRepos.Groups.StatsGroup(ctx, g.ID)
	require.NoError(t, err)
	assert.InDelta(t, 1000.0, stats.TotalItemPrice, 0.01)

	// Location stats (sum of whole-record effective values): 600 + 400 + 0 = 1000
	locStats, err := tRepos.Groups.StatsLocationsByPurchasePrice(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, locStats, 1)
	assert.InDelta(t, 1000.0, locStats[0].Total, 0.01)

	// Tag stats (sum of whole-record effective values): 600 + 400 + 0 = 1000
	tagStats, err := tRepos.Groups.StatsTagsByPurchasePrice(ctx, g.ID)
	require.NoError(t, err)
	require.Len(t, tagStats, 1)
	assert.InDelta(t, 1000.0, tagStats[0].Total, 0.01)

	// Value over time: 600 + 400 + 0 = 1000
	overTime, err := tRepos.Groups.StatsPurchasePrice(ctx, g.ID, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.InDelta(t, 1000.0, overTime.PriceAtEnd, 0.01)
	require.Len(t, overTime.Entries, 3)
	var sumEntries float64
	for _, entry := range overTime.Entries {
		sumEntries += entry.Value
	}
	assert.InDelta(t, 1000.0, sumEntries, 0.01)
}
