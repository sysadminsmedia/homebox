package repo

import (
	"context"
	"database/sql"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// attachmentTxFixture uses an on-disk WAL database because the shared in-memory
// one locks differently. other is a second writer.
type attachmentTxFixture struct {
	repo     *AttachmentRepo
	client   *ent.Client
	other    *sql.DB
	entityID uuid.UUID
}

func newAttachmentTxFixture(t *testing.T) attachmentTxFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()

	dsn := filepath.Join(dir, "homebox.db") + "?_pragma=busy_timeout=50&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite"
	client, err := ent.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Schema.Create(ctx))

	other, err := sql.Open("sqlite3", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { _ = other.Close() })

	grp, err := client.Group.Create().SetName("group").Save(ctx)
	require.NoError(t, err)
	typ, err := client.EntityType.Create().SetName("item").SetGroup(grp).Save(ctx)
	require.NoError(t, err)
	ety, err := client.Entity.Create().SetName("entity").SetGroup(grp).SetEntityTypeID(typ.ID).Save(ctx)
	require.NoError(t, err)

	return attachmentTxFixture{
		repo: &AttachmentRepo{
			db:      client,
			storage: config.Storage{ConnString: "file://" + dir + "?no_tmp_dir=true"},
		},
		client:   client,
		other:    other,
		entityID: ety.ID,
	}
}

type hookReader struct {
	io.Reader
	hook func()
}

func (r *hookReader) Read(p []byte) (int, error) {
	if r.hook != nil {
		r.hook()
		r.hook = nil
	}
	return r.Reader.Read(p)
}

var attachmentTxCases = []struct {
	name    string
	typ     attachment.Type
	primary bool
}{
	{name: "document", typ: attachment.TypeManual},
	{name: "photo", typ: attachment.TypePhoto},
	{name: "primary photo", typ: attachment.TypePhoto, primary: true},
}

func TestAttachmentRepo_Create_ReturnsErrorWhenWriteFails(t *testing.T) {
	for _, tt := range attachmentTxCases {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f := newAttachmentTxFixture(t)

			conn, err := f.other.Conn(ctx)
			require.NoError(t, err)
			defer func() { _ = conn.Close() }()
			_, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE")
			require.NoError(t, err)

			got, err := f.repo.Create(ctx, f.entityID, ItemCreateAttachment{Title: "a.txt", Content: strings.NewReader("content")}, tt.typ, tt.primary)
			require.ErrorContains(t, err, "database is locked")
			assert.Nil(t, got)

			_, err = conn.ExecContext(ctx, "ROLLBACK")
			require.NoError(t, err)

			n, err := f.client.Attachment.Query().Count(ctx)
			require.NoError(t, err)
			assert.Zero(t, n)
		})
	}
}

func TestAttachmentRepo_Create_OtherWriterCommitsDuringUpload(t *testing.T) {
	for _, tt := range attachmentTxCases {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			f := newAttachmentTxFixture(t)

			content := &hookReader{Reader: strings.NewReader("content"), hook: func() {
				_, err := f.other.ExecContext(ctx, "UPDATE groups SET name = 'renamed'")
				require.NoError(t, err)
			}}

			got, err := f.repo.Create(ctx, f.entityID, ItemCreateAttachment{Title: "a.txt", Content: content}, tt.typ, tt.primary)
			require.NoError(t, err)

			saved, err := f.client.Attachment.Get(ctx, got.ID)
			require.NoError(t, err)
			assert.Equal(t, tt.typ == attachment.TypePhoto, saved.Primary)
		})
	}
}

func TestAttachmentRepo_Create_PrimaryPhoto(t *testing.T) {
	ctx := context.Background()
	f := newAttachmentTxFixture(t)

	create := func(typ attachment.Type, primary bool) *ent.Attachment {
		t.Helper()
		got, err := f.repo.Create(ctx, f.entityID, ItemCreateAttachment{Title: "a.txt", Content: strings.NewReader(uuid.NewString())}, typ, primary)
		require.NoError(t, err)
		return got
	}
	assertPrimary := func(want *ent.Attachment) {
		t.Helper()
		id, err := f.client.Attachment.Query().Where(attachment.Primary(true)).OnlyID(ctx)
		require.NoError(t, err)
		assert.Equal(t, want.ID, id)
	}

	assert.False(t, create(attachment.TypeManual, false).Primary)

	first := create(attachment.TypePhoto, false)
	assert.True(t, first.Primary, "the first photo becomes primary")
	assertPrimary(first)

	assert.False(t, create(attachment.TypePhoto, false).Primary)
	assertPrimary(first)

	third := create(attachment.TypePhoto, true)
	assert.True(t, third.Primary)
	assertPrimary(third)
}

func TestAttachmentRepo_CreateThumbnail_ReturnsError(t *testing.T) {
	ctx := context.Background()
	f := newAttachmentTxFixture(t)

	// only a PNG signature, so it can't be decoded
	broken, err := f.repo.Create(ctx, f.entityID, ItemCreateAttachment{Title: "a.png", Content: strings.NewReader("\x89PNG\r\n\x1a\n")}, attachment.TypePhoto, false)
	require.NoError(t, err)

	gid, err := f.client.Group.Query().OnlyID(ctx)
	require.NoError(t, err)

	require.Error(t, f.repo.CreateThumbnail(ctx, gid, broken.ID, broken.Title, broken.Path), "undecodable image")
	require.Error(t, f.repo.CreateThumbnail(ctx, gid, broken.ID, broken.Title, "missing"), "missing file")
}
