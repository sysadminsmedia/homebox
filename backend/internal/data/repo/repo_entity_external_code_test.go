package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

// uniqueCode returns a code that no other test uses, so tests sharing the
// package-level group don't collide on the unique index.
func uniqueCode(prefix string) string {
	return prefix + "-" + uuid.NewString()
}

func createWithCode(t *testing.T, gid uuid.UUID, code string) EntityOut {
	t.Helper()
	et, err := tRepos.EntityTypes.GetDefault(context.Background(), gid, false)
	require.NoError(t, err)

	e, err := tRepos.Entities.Create(context.Background(), gid, EntityCreate{
		Name:         fk.Str(10),
		EntityTypeID: et.ID,
		ExternalCode: code,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(context.Background(), e.ID) })
	return e
}

func requireConflict(t *testing.T, err error) {
	t.Helper()
	require.Error(t, err)
	assert.True(t, IsExternalCodeConflict(err), "expected external code conflict, got %v", err)

	var reqErr *validate.RequestError
	require.ErrorAs(t, err, &reqErr, "conflict must be a RequestError so the API answers 409")
	assert.Equal(t, http.StatusConflict, reqErr.Status)
}

func TestNormalizeExternalCode(t *testing.T) {
	const want = "ABC-123"
	cases := map[string]string{
		want:                           want,
		"  ABC-123  ":                  want,
		"ABC-123\r\n":                  want, // hardware scanner suffix
		"\tABC\x00-123":                want,
		"https://acme.example/a/1?x=y": "https://acme.example/a/1?x=y",
		"MixedCase":                    "MixedCase", // codes are case-sensitive
		"   ":                          "",
	}
	for in, expected := range cases {
		assert.Equal(t, expected, NormalizeExternalCode(in), "input %q", in)
	}
}

func TestExternalCode_CreateAndLookup(t *testing.T) {
	ctx := context.Background()
	code := uniqueCode("https://acme.example/asset/42?ref=qr")

	// Trailing CR/LF is what many USB scanners send; it must not be stored.
	e := createWithCode(t, tGroup.ID, code+"\r\n")
	assert.Equal(t, code, e.ExternalCode)

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, e.ID, got.ID)

	// The lookup normalizes too.
	got, err = tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, "  "+code+"\n")
	require.NoError(t, err)
	assert.Equal(t, e.ID, got.ID)

	// Exact match only: a prefix or different case is not the same code.
	_, err = tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code[:len(code)-1])
	assert.True(t, ent.IsNotFound(err))
	_, err = tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, strings.ToUpper(code))
	assert.True(t, ent.IsNotFound(err))

	_, err = tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, "")
	assert.True(t, ent.IsNotFound(err), "an empty code never matches")
}

func TestExternalCode_EmptyIsNullAndNotUnique(t *testing.T) {
	ctx := context.Background()
	a := createWithCode(t, tGroup.ID, "")
	b := createWithCode(t, tGroup.ID, "   ")
	assert.Empty(t, a.ExternalCode)
	assert.Empty(t, b.ExternalCode)

	raw, err := tClient.Entity.Get(ctx, b.ID)
	require.NoError(t, err)
	assert.Nil(t, raw.ExternalCode, "an empty code must be stored as NULL")
}

func TestExternalCode_TooLong(t *testing.T) {
	et := useItemEntityType(t)
	_, err := tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         fk.Str(10),
		EntityTypeID: et.ID,
		ExternalCode: strings.Repeat("x", ExternalCodeMaxLen+1),
	})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))

	// 200 characters but 400 bytes: rejected cleanly, not as a database error.
	_, err = tRepos.Entities.Create(context.Background(), tGroup.ID, EntityCreate{
		Name:         fk.Str(10),
		EntityTypeID: et.ID,
		ExternalCode: strings.Repeat("ä", 200),
	})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err), "got %v", err)
}

func TestExternalCode_UniquePerGroup(t *testing.T) {
	ctx := context.Background()
	code := uniqueCode("TAG")
	first := createWithCode(t, tGroup.ID, code)

	et := useItemEntityType(t)
	_, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{
		Name:         fk.Str(10),
		EntityTypeID: et.ID,
		ExternalCode: code,
	})
	requireConflict(t, err)

	// The same code is fine in another collection, and lookups stay scoped.
	other, err := tRepos.Groups.GroupCreate(ctx, "external-code-other-group", uuid.Nil)
	require.NoError(t, err)
	otherEntity := createWithCode(t, other.ID, code)

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, first.ID, got.ID)

	got, err = tRepos.Entities.GetOneByExternalCode(ctx, other.ID, code)
	require.NoError(t, err)
	assert.Equal(t, otherEntity.ID, got.ID)
}

func TestExternalCode_UniqueIndexBacksThePreCheck(t *testing.T) {
	// Write around the repository's pre-check, as a concurrent request would,
	// and make sure the database still refuses and the error is mapped.
	ctx := context.Background()
	code := uniqueCode("RACE")
	e := createWithCode(t, tGroup.ID, code)

	et := useItemEntityType(t)
	_, err := tClient.Entity.Create().
		SetName("racer").
		SetGroupID(tGroup.ID).
		SetEntityTypeID(et.ID).
		SetExternalCode(code).
		Save(ctx)
	require.Error(t, err)
	requireConflict(t, mapExternalCodeConstraintErr(err, &code))

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, e.ID, got.ID)
}

func TestExternalCode_Update(t *testing.T) {
	ctx := context.Background()
	code := uniqueCode("UPD")
	e := createWithCode(t, tGroup.ID, code)

	update := func(ec *string) (EntityOut, error) {
		return tRepos.Entities.UpdateByGroup(ctx, tGroup.ID, EntityUpdate{
			ID:           e.ID,
			Name:         e.Name,
			Quantity:     1,
			EntityTypeID: e.EntityType.ID,
			ExternalCode: ec,
		})
	}

	// Omitted keeps the code: older API clients send full PUTs without it.
	out, err := update(nil)
	require.NoError(t, err)
	assert.Equal(t, code, out.ExternalCode)

	// Re-saving the entity's own code is not a conflict.
	out, err = update(&code)
	require.NoError(t, err)
	assert.Equal(t, code, out.ExternalCode)

	// Another entity's code is.
	taken := uniqueCode("TAKEN")
	createWithCode(t, tGroup.ID, taken)
	_, err = update(&taken)
	requireConflict(t, err)

	// Replace.
	replacement := uniqueCode("NEW")
	out, err = update(&replacement)
	require.NoError(t, err)
	assert.Equal(t, replacement, out.ExternalCode)

	_, err = tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	assert.True(t, ent.IsNotFound(err), "the old code must be released")

	// "" removes.
	empty := ""
	out, err = update(&empty)
	require.NoError(t, err)
	assert.Empty(t, out.ExternalCode)
}

func TestExternalCode_Patch(t *testing.T) {
	ctx := context.Background()
	e := createWithCode(t, tGroup.ID, "")

	code := uniqueCode("PATCH")
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ExternalCode: &code}))

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, e.ID, got.ID)

	// A patch that doesn't mention the code leaves it alone.
	qty := 3.0
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, Quantity: &qty}))
	got, err = tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Equal(t, code, got.ExternalCode)

	other := createWithCode(t, tGroup.ID, "")
	requireConflict(t, tRepos.Entities.Patch(ctx, tGroup.ID, other.ID, EntityPatch{ID: other.ID, ExternalCode: &code}))

	empty := ""
	require.NoError(t, tRepos.Entities.Patch(ctx, tGroup.ID, e.ID, EntityPatch{ID: e.ID, ExternalCode: &empty}))
	got, err = tRepos.Entities.GetOneByGroup(ctx, tGroup.ID, e.ID)
	require.NoError(t, err)
	assert.Empty(t, got.ExternalCode)
}

func TestExternalCode_DuplicateDoesNotCopy(t *testing.T) {
	ctx := context.Background()
	code := uniqueCode("DUP")
	e := createWithCode(t, tGroup.ID, code)

	dup, err := tRepos.Entities.Duplicate(ctx, tGroup.ID, e.ID, DuplicateOptions{CopyPrefix: "Copy of "})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(ctx, dup.ID) })

	assert.Empty(t, dup.ExternalCode, "a code identifies one physical thing; copies must not inherit it")

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, e.ID, got.ID)
}

func TestExternalCode_Location(t *testing.T) {
	ctx := context.Background()
	locET := useContainerEntityType(t)
	code := uniqueCode("SHELF")

	loc, err := tRepos.Entities.Create(ctx, tGroup.ID, EntityCreate{
		Name:         "Shelf with a tag",
		EntityTypeID: locET.ID,
		ExternalCode: code,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(ctx, loc.ID) })

	got, err := tRepos.Entities.GetOneByExternalCode(ctx, tGroup.ID, code)
	require.NoError(t, err)
	assert.Equal(t, loc.ID, got.ID)
	require.NotNil(t, got.EntityType)
	assert.True(t, got.EntityType.IsLocation)
}

func TestExternalCode_Searchable(t *testing.T) {
	ctx := context.Background()
	grp, err := tRepos.Groups.GroupCreate(ctx, "search-codes-"+fk.Str(6), uuid.Nil)
	require.NoError(t, err)
	code := uniqueCode("SRCH")
	e := createWithCode(t, grp.ID, code)
	search := func() []EntitySummary {
		res, err := tRepos.Entities.QueryByGroup(ctx, grp.ID, EntityQuery{Search: code, Page: 1, PageSize: 10})
		require.NoError(t, err)
		return res.Items
	}
	setEnabled := func(on bool) {
		_, err := tRepos.Groups.GroupUpdate(ctx, grp.ID, GroupUpdate{Name: grp.Name, Currency: "usd", ExternalCodesEnabled: &on})
		require.NoError(t, err)
	}

	// Feature off (the default): search behaves as without external codes.
	assert.Empty(t, search(), "a stored code doesn't match while the feature is off")

	setEnabled(true)
	items := search()
	require.Len(t, items, 1)
	assert.Equal(t, e.ID, items[0].ID)
	assert.Equal(t, code, items[0].ExternalCode)

	setEnabled(false)
	assert.Empty(t, search(), "turning the feature off hides codes from search again")
}

func TestExternalCode_FromTemplate(t *testing.T) {
	ctx := context.Background()
	et := useItemEntityType(t)
	code := uniqueCode("TPL")

	out, err := tRepos.Entities.CreateFromTemplate(ctx, tGroup.ID, EntityCreateFromTemplate{
		Name:         fk.Str(10),
		Quantity:     1,
		EntityTypeID: et.ID,
		ExternalCode: code,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tRepos.Entities.Delete(ctx, out.ID) })
	assert.Equal(t, code, out.ExternalCode)

	_, err = tRepos.Entities.CreateFromTemplate(ctx, tGroup.ID, EntityCreateFromTemplate{
		Name:         fk.Str(10),
		Quantity:     1,
		EntityTypeID: et.ID,
		ExternalCode: code,
	})
	requireConflict(t, err)
}

func TestGroup_ExternalCodesEnabled(t *testing.T) {
	ctx := context.Background()
	g, err := tRepos.Groups.GroupCreate(ctx, "external-code-setting", uuid.Nil)
	require.NoError(t, err)
	assert.False(t, g.ExternalCodesEnabled, "the feature is opt-in")

	on := true
	g, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{Name: g.Name, Currency: "eur", ExternalCodesEnabled: &on})
	require.NoError(t, err)
	assert.True(t, g.ExternalCodesEnabled)

	// Clients that don't know the setting must not switch it off.
	g, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{Name: "renamed", Currency: "eur"})
	require.NoError(t, err)
	assert.True(t, g.ExternalCodesEnabled)

	off := false
	g, err = tRepos.Groups.GroupUpdate(ctx, g.ID, GroupUpdate{Name: g.Name, Currency: "eur", ExternalCodesEnabled: &off})
	require.NoError(t, err)
	assert.False(t, g.ExternalCodesEnabled)
}

type externalCodeFixtures struct {
	Links    []string `json:"links"`
	NotLinks []string `json:"notLinks"`
	// Engines disagree on these; a code that any browser opens is a link.
	LinksInSomeBrowsers []string    `json:"linksInSomeBrowsers"`
	Normalize           [][2]string `json:"normalize"`
}

// The same file is used by the frontend tests, so both sides agree.
func loadExternalCodeFixtures(t *testing.T) externalCodeFixtures {
	t.Helper()
	raw, err := os.ReadFile("testdata/homebox_links.json")
	require.NoError(t, err)
	var f externalCodeFixtures
	require.NoError(t, json.Unmarshal(raw, &f))
	return f
}

func TestLooksLikeHomeboxLink(t *testing.T) {
	f := loadExternalCodeFixtures(t)
	for _, code := range f.Links {
		assert.True(t, LooksLikeHomeboxLink(code), "%q", code)
	}
	for _, code := range f.NotLinks {
		assert.False(t, LooksLikeHomeboxLink(code), "%q", code)
	}
	require.NotEmpty(t, f.LinksInSomeBrowsers)
	for _, code := range f.LinksInSomeBrowsers {
		assert.True(t, LooksLikeHomeboxLink(code), "%q", code)
	}
}

func TestNormalizeExternalCode_SharedFixtures(t *testing.T) {
	for _, c := range loadExternalCodeFixtures(t).Normalize {
		assert.Equal(t, c[1], NormalizeExternalCode(c[0]), "%q", c[0])
	}
}

func TestExternalCodeOwners_Batches(t *testing.T) {
	ctx := context.Background()
	gid := tGroup.ID
	et, err := tRepos.EntityTypes.GetDefault(ctx, gid, false)
	require.NoError(t, err)

	old := externalCodeOwnersBatchSize
	externalCodeOwnersBatchSize = 2
	t.Cleanup(func() { externalCodeOwnersBatchSize = old })

	codes := []string{}
	for i := 0; i < 5; i++ {
		code := fmt.Sprintf("BATCH-%s-%d", uuid.NewString()[:8], i)
		_, err := tRepos.Entities.Create(ctx, gid, EntityCreate{Name: code, EntityTypeID: et.ID, ExternalCode: code})
		require.NoError(t, err)
		codes = append(codes, code)
	}
	owners, err := tRepos.Entities.ExternalCodeOwners(ctx, gid, append(codes, "BATCH-UNUSED"))
	require.NoError(t, err)
	assert.Len(t, owners, 5)
	for _, c := range codes {
		assert.Contains(t, owners, c)
	}
}

func TestExternalCode_RejectsHomeboxLinks(t *testing.T) {
	ctx := context.Background()
	gid := tGroup.ID
	et, err := tRepos.EntityTypes.GetDefault(ctx, gid, false)
	require.NoError(t, err)

	_, err = tRepos.Entities.Create(ctx, gid, EntityCreate{
		Name:         "with own label",
		EntityTypeID: et.ID,
		ExternalCode: "https://hb.example/a/000-001",
	})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
	assert.Contains(t, err.Error(), "Homebox link")

	e, err := tRepos.Entities.Create(ctx, gid, EntityCreate{Name: "plain", EntityTypeID: et.ID})
	require.NoError(t, err)
	code := "https://hb.example/item/" + e.ID.String()
	err = tRepos.Entities.Patch(ctx, gid, e.ID, EntityPatch{ID: e.ID, ExternalCode: &code})
	require.Error(t, err)
	assert.True(t, validate.IsFieldError(err))
}
