package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/notifier"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func newNotifier(t *testing.T, ctx Context, name string) repo.NotifierOut {
	t.Helper()
	n, err := tRepos.Notifiers.Create(ctx, ctx.GID, ctx.UID, repo.NotifierCreate{
		Name:     name,
		URL:      "generic://example.com",
		IsActive: true,
	})
	require.NoError(t, err)
	return n
}

func TestGroupService_RemoveMember_DeletesTheirNotifiers(t *testing.T) {
	f := newOwnershipFixture(t)

	ownerNotifier := newNotifier(t, f.ownerCtx, "owner")
	memberNotifier := newNotifier(t, f.memberCtx, "member")

	// A notifier the member has in a different collection is none of the owner's business.
	other, err := tRepos.Groups.GroupCreate(f.ownerCtx, fk.Str(10), f.memberCtx.UID)
	require.NoError(t, err)
	elsewhere := newNotifier(t, Context{Context: f.memberCtx.Context, GID: other.ID, UID: f.memberCtx.UID}, "elsewhere")

	require.NoError(t, tSvc.Group.RemoveMember(f.ownerCtx, f.memberCtx.UID))

	active, err := tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, f.group.ID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, ownerNotifier.ID, active[0].ID)

	exists, err := tClient.Notifier.Query().Where(notifier.ID(memberNotifier.ID)).Exist(f.ownerCtx)
	require.NoError(t, err)
	assert.False(t, exists, "the removed member's notifier must be gone")

	active, err = tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, other.ID)
	require.NoError(t, err)
	require.Len(t, active, 1)
	assert.Equal(t, elsewhere.ID, active[0].ID)
}

// Rows orphaned by a removal that predates the cleanup above are still in
// existing databases.
func TestNotifiers_OrphanedByEarlierRemovalAreInert(t *testing.T) {
	f := newOwnershipFixture(t)

	require.NoError(t, tSvc.Group.RemoveMember(f.ownerCtx, f.memberCtx.UID))
	orphan := newNotifier(t, f.memberCtx, "orphan")

	active, err := tRepos.Notifiers.GetActiveByGroup(f.ownerCtx, f.group.ID)
	require.NoError(t, err)
	assert.Empty(t, active, "a former member must not receive the group's notifications")

	url := "generic://attacker.example"
	_, err = tRepos.Notifiers.Update(f.memberCtx, f.memberCtx.UID, orphan.ID, repo.NotifierUpdate{
		Name: "orphan", IsActive: true, URL: &url,
	})
	require.Error(t, err)
	assert.True(t, ent.IsNotFound(err), "a former member must not repoint the notifier, got %v", err)
}
