package search

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entity"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

func TestEmbeddingProgressCurrentDocumentAndTenant(t *testing.T) {
	ctx := context.Background()
	db := openMigratedTestDB(t)
	g, et := newTestFixture(t, db)
	other, otherType := newTestFixture(t, db)
	item, err := db.Entity.Create().SetName("Mug").SetGroup(g).SetEntityType(et).Save(ctx)
	require.NoError(t, err)
	_, err = db.Entity.Create().SetName("Other item").SetGroup(other).SetEntityType(otherType).Save(ctx)
	require.NoError(t, err)
	photo, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("photo").SetPath("one").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	second, err := db.Attachment.Create().SetEntity(item).SetType(attachment.TypePhoto).SetTitle("second").SetPath("two").SetMimeType("image/png").Save(ctx)
	require.NoError(t, err)
	prov := &fakeEmbedProvider{name: "fake", model: "test", dims: 2, maxBatch: 4, minScore: .3, vecFor: func(string) []float32 { return []float32{1, 0} }}
	cfg := config.EmbeddingConf{Experimental: true, ImageSearch: true, ImageEndpoint: "http://127.0.0.1:1/embed", ImageModel: "mock", ImageDimensions: 2, ImageCrossModal: true, ImageJoint: true, ImageJointWeight: 1}
	e := newEmbeddingEngineWithProvider(prov, cfg, db, nil, false)
	t.Cleanup(func() { _ = e.Close() })
	before, err := e.Progress(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, 1, before.Text.Total)
	require.Zero(t, before.Text.Indexed)
	require.Equal(t, 2, before.Photos.Total)
	require.Zero(t, before.Photos.Indexed)
	require.Zero(t, prov.docCalls)
	require.NoError(t, e.ReindexGroup(ctx, g.ID))
	rows, err := db.Entity.Query().Where(entity.ID(item.ID)).WithFields().WithTag().WithParent().WithEntityType().WithLocation().All(ctx)
	require.NoError(t, err)
	docs, err := e.experimentalDocs(ctx, g.ID, rows)
	require.NoError(t, err)
	identity := docs[item.ID].rich()
	require.NoError(t, e.persistGrounded(ctx, g.ID, item.ID, photo.ID, e.groundedKey(item.ID, photo.ID, photo.Path, identity), []float32{1, 0}))
	require.NoError(t, e.persistGrounded(ctx, g.ID, item.ID, second.ID, e.groundedKey(item.ID, second.ID, second.Path, identity), nil))
	calls := prov.docCalls
	ready, err := e.Progress(ctx, g.ID)
	require.NoError(t, err)
	require.Equal(t, 1, ready.Text.Indexed)
	require.True(t, ready.Text.Ready)
	require.Equal(t, 1, ready.Photos.Indexed)
	require.Equal(t, 1, ready.Photos.NoSignal)
	require.True(t, ready.Photos.Ready)
	require.Equal(t, calls, prov.docCalls, "polling does not invoke provider")
	require.Zero(t, prov.queryCalls)
	foreign, err := e.Progress(ctx, other.ID)
	require.NoError(t, err)
	require.Equal(t, 1, foreign.Text.Total)
	require.Zero(t, foreign.Text.Indexed)
	require.Zero(t, foreign.Photos.Total)
	_, err = db.Entity.UpdateOneID(item.ID).SetName("Changed mug").Save(ctx)
	require.NoError(t, err)
	stale, err := e.Progress(ctx, g.ID)
	require.NoError(t, err)
	require.Zero(t, stale.Text.Indexed)
	require.Equal(t, 1, stale.Text.Stale)
	require.False(t, stale.Text.Ready)
	require.Zero(t, stale.Photos.Indexed)
	require.Zero(t, stale.Photos.NoSignal)
	require.False(t, stale.Photos.Ready)
}
