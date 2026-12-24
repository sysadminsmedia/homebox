package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/attachment"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/data/types"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

// mcpOwner is a registered group owner calling tools through the MCP endpoint.
type mcpOwner struct {
	t        *testing.T
	a        *app
	r        *chi.Mux
	token    string
	uid, gid uuid.UUID
}

func newMCPOwner(t *testing.T, tune ...func(*config.Config)) *mcpOwner {
	t.Helper()
	ctx := context.Background()
	a, r, _, _ := newMCPTestRouter(t, append([]func(*config.Config){func(c *config.Config) {
		c.Options.AllowRegistration = true
	}}, tune...)...)
	const email, password = "owner@example.com", "correct horse battery staple"
	usr, err := a.services.User.RegisterUser(ctx, services.UserRegistration{Name: "Owner", Email: email, Password: password})
	require.NoError(t, err)
	tokens, err := a.services.User.Login(ctx, email, password, false)
	require.NoError(t, err)
	return &mcpOwner{t: t, a: a, r: r, token: tokens.Raw, uid: usr.ID, gid: usr.DefaultGroupID}
}

func (o *mcpOwner) callAs(token, name string, args map[string]any) (string, bool) {
	o.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	rec := mcpPost(o.r, token, map[string]any{
		keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	require.Equal(o.t, 200, rec.Code, rec.Body.String())
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	text := ""
	if len(out.Result.Content) > 0 {
		text = out.Result.Content[0].Text
	}
	return text, out.Result.IsError
}

// ok calls a tool that must succeed and returns its JSON output.
func (o *mcpOwner) ok(name string, args map[string]any) string {
	o.t.Helper()
	text, isErr := o.callAs(o.token, name, args)
	require.False(o.t, isErr, "%s: %s", name, text)
	return text
}

// fails calls a tool that must be refused with an error containing want.
func (o *mcpOwner) fails(name string, args map[string]any, want string) {
	o.t.Helper()
	text, isErr := o.callAs(o.token, name, args)
	require.True(o.t, isErr, "%s should fail: %s", name, text)
	require.Contains(o.t, text, want, name)
}

// create calls a tool and returns the ID of what it created.
func (o *mcpOwner) create(name string, args map[string]any) uuid.UUID {
	o.t.Helper()
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	require.NoError(o.t, json.Unmarshal([]byte(o.ok(name, args)), &out))
	require.NotEqual(o.t, uuid.Nil, out.ID)
	return out.ID
}

func (o *mcpOwner) location(name string, parent uuid.UUID) uuid.UUID {
	args := map[string]any{"name": name}
	if parent != uuid.Nil {
		args[keyParentID] = parent
	}
	return o.create("locations_create", args)
}

func (o *mcpOwner) item(name string, parent uuid.UUID) uuid.UUID {
	return o.create("items_create", map[string]any{"name": name, keyParentID: parent})
}

func (o *mcpOwner) entity(id uuid.UUID) repo.EntityOut {
	o.t.Helper()
	out, err := o.a.repos.Entities.GetOneByGroup(context.Background(), o.gid, id)
	require.NoError(o.t, err)
	return out
}

func parentOf(e repo.EntityOut) uuid.UUID {
	if e.Parent == nil {
		return uuid.Nil
	}
	return e.Parent.ID
}

func locationOf(e repo.EntityOut) uuid.UUID {
	if e.Location == nil {
		return uuid.Nil
	}
	return e.Location.ID
}

// member invites and registers a second user into the owner's group.
func (o *mcpOwner) member(email string) (uuid.UUID, string) {
	o.t.Helper()
	var inv struct {
		Token string `json:"token"`
	}
	require.NoError(o.t, json.Unmarshal([]byte(o.ok("group_invitations_create", nil)), &inv))
	const password = "another long password"
	id := o.create("users_register", map[string]any{"name": "Member", keyEmail: email, keyPassword: password, "token": inv.Token})
	tokens, err := o.a.services.User.Login(context.Background(), email, password, false)
	require.NoError(o.t, err)
	return id, tokens.Raw
}

func TestMCPToolsValidateArguments(t *testing.T) {
	o := newMCPOwner(t)

	o.fails("qrcode_generate", map[string]any{"data": "x", "size": 2000000000}, "size")
	o.fails("qrcode_generate", map[string]any{}, "data")
	o.fails("qrcode_generate", map[string]any{"data": 5}, "data")
	o.fails("items_get", map[string]any{"id": "../etc/passwd"}, "pattern")

	// Lenient forms some clients send.
	o.ok("qrcode_generate", map[string]any{"data": "x", "size": nil})
	o.ok("qrcode_generate", map[string]any{"data": "x", "size": json.RawMessage("256.0")})
}

func TestMCPPartialUpdatesKeepOtherFields(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)

	t.Run("locations", func(t *testing.T) {
		o.t = t
		parent := o.location("House", uuid.Nil)
		child := o.create("locations_create", map[string]any{"name": "Attic", "description": "up", keyParentID: parent})

		o.ok("locations_update", map[string]any{"id": child, "description": "dusty"})
		got := o.entity(child)
		assert.Equal(t, "Attic", got.Name)
		assert.Equal(t, "dusty", got.Description)
		assert.Equal(t, parent, parentOf(got))

		o.ok("locations_update", map[string]any{"id": child, "name": "Loft"})
		got = o.entity(child)
		assert.Equal(t, "dusty", got.Description)
		assert.Equal(t, parent, parentOf(got))

		o.ok("locations_update", map[string]any{"id": child, keyParentID: nil})
		assert.Equal(t, uuid.Nil, parentOf(o.entity(child)))

		item := o.item("Lamp", parent)
		o.fails("locations_update", map[string]any{"id": item, "name": "Nope"}, "not a location")
		assert.Equal(t, "Lamp", o.entity(item).Name)
	})

	t.Run("entity types", func(t *testing.T) {
		o.t = t
		tmpl, err := o.a.repos.EntityTemplates.Create(ctx, o.gid, repo.EntityTemplateCreate{Name: "tmpl"})
		require.NoError(t, err)
		id := o.create("entity_types_create", map[string]any{"name": "Shelf", "isLocation": true, "icon": "box", "defaultTemplateId": tmpl.ID})
		find := func() repo.EntityTypeSummary {
			all, err := o.a.repos.EntityTypes.GetAll(ctx, o.gid)
			require.NoError(t, err)
			for _, et := range all {
				if et.ID == id {
					return et
				}
			}
			t.Fatal("entity type missing")
			return repo.EntityTypeSummary{}
		}

		o.ok("entity_types_update", map[string]any{"id": id, "name": "Rack"})
		got := find()
		assert.Equal(t, "Rack", got.Name)
		assert.True(t, got.IsLocation)
		assert.Equal(t, "box", got.Icon)
		require.NotNil(t, got.DefaultTemplateID)
		assert.Equal(t, tmpl.ID, *got.DefaultTemplateID)

		o.ok("entity_types_update", map[string]any{"id": id, "defaultTemplateId": nil})
		got = find()
		assert.Nil(t, got.DefaultTemplateID)
		assert.Equal(t, "Rack", got.Name)
	})

	t.Run("notifiers", func(t *testing.T) {
		o.t = t
		const url = "discord://token@123456"
		id := o.create("notifiers_create", map[string]any{"name": "n", "url": url, "isActive": true})
		o.ok("notifiers_update", map[string]any{"id": id, "name": "renamed"})

		all, err := o.a.repos.Notifiers.GetByUser(ctx, o.uid, o.gid)
		require.NoError(t, err)
		require.Len(t, all, 1)
		assert.Equal(t, "renamed", all[0].Name)
		assert.Equal(t, url, all[0].URL)
		assert.True(t, all[0].IsActive)
	})

	t.Run("tags", func(t *testing.T) {
		o.t = t
		parent := o.create("tags_create", map[string]any{"name": "p"})
		child := o.create("tags_create", map[string]any{"name": "c", "description": "d", keyParentID: parent})

		o.ok("tags_update", map[string]any{"id": child, "color": "#ff0000"})
		got, err := o.a.repos.Tags.GetOneByGroup(ctx, o.gid, child)
		require.NoError(t, err)
		assert.Equal(t, "c", got.Name)
		assert.Equal(t, "d", got.Description)
		assert.Equal(t, parent, got.ParentID)

		o.ok("tags_update", map[string]any{"id": child, keyParentID: nil})
		got, err = o.a.repos.Tags.GetOneByGroup(ctx, o.gid, child)
		require.NoError(t, err)
		assert.Equal(t, uuid.Nil, got.ParentID)
	})
}

func TestMCPItemsUpdateLocations(t *testing.T) {
	o := newMCPOwner(t)
	garage := o.location("Garage", uuid.Nil)
	shed := o.location("Shed", uuid.Nil)
	box := o.item("Box", garage)
	bag := o.item("Bag", garage)

	inherits := o.item("Inherits", box)
	o.ok("items_update", map[string]any{"id": inherits, "name": "Renamed"})
	assert.Nil(t, o.entity(inherits).LocationID, "an inherited location must not be pinned")

	pinned := o.create("items_create", map[string]any{"name": "Pinned", keyParentID: box, keyLocationID: shed})
	o.ok("items_update", map[string]any{"id": pinned, "name": "Still pinned"})
	o.ok("items_update", map[string]any{"id": pinned, keyParentID: box})
	assert.Equal(t, shed, locationOf(o.entity(pinned)))

	o.ok("items_update", map[string]any{"id": pinned, keyParentID: bag})
	assert.Nil(t, o.entity(pinned).LocationID, "moving drops the old override")
	assert.Equal(t, garage, locationOf(o.entity(pinned)))

	// Inside an item, a location alone is an override.
	o.ok("items_update", map[string]any{"id": inherits, keyLocationID: shed})
	assert.Equal(t, box, parentOf(o.entity(inherits)))
	assert.Equal(t, shed, locationOf(o.entity(inherits)))

	// Directly in a location, a location alone moves the item.
	o.ok("items_update", map[string]any{"id": box, keyLocationID: shed})
	assert.Equal(t, shed, parentOf(o.entity(box)))
	assert.Equal(t, shed, locationOf(o.entity(box)))
}

func TestMCPItemsUpdateKeepsDetails(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	garage := o.location("Garage", uuid.Nil)
	id := o.item("Drill", garage)
	tag := o.create("tags_create", map[string]any{"name": "tools"})

	_, err := o.a.repos.Entities.UpdateByGroup(ctx, o.gid, repo.EntityUpdate{
		ID: id, Name: "Drill", Quantity: 1, ParentID: garage, TagIDs: []uuid.UUID{tag},
		AssetID:         repo.AssetID(42),
		SoldDate:        types.DateFromString("2025-02-03"),
		SoldTo:          "someone",
		SoldPrice:       5,
		WarrantyExpires: types.DateFromString("2030-01-01"),
		WarrantyDetails: "two years",
		Fields:          []repo.EntityFieldData{{Type: "text", Name: "colour", TextValue: "red"}},
	})
	require.NoError(t, err)

	o.ok("items_update", map[string]any{"id": id, "description": "cordless"})

	got := o.entity(id)
	assert.Equal(t, "cordless", got.Description)
	assert.Equal(t, repo.AssetID(42), got.AssetID)
	require.Len(t, got.Tags, 1)
	assert.Equal(t, tag, got.Tags[0].ID)
	assert.Equal(t, "2025-02-03", got.SoldDate.String())
	assert.Equal(t, "someone", got.SoldTo)
	assert.InDelta(t, 5, got.SoldPrice, 0.001)
	assert.Equal(t, "2030-01-01", got.WarrantyExpires.String())
	assert.Equal(t, "two years", got.WarrantyDetails)
	require.Len(t, got.Fields, 1)
	assert.Equal(t, "colour", got.Fields[0].Name)
	assert.Equal(t, "red", got.Fields[0].TextValue)
}

func TestMCPItemsUpdateMarketValue(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("Drill", o.location("Garage", uuid.Nil))

	o.ok("items_update", map[string]any{
		"id": id, "estimatedMarketValue": 40, "estimatedMarketValueDate": "2026-05-01",
		"estimatedMarketValueJustification": "recent sales",
	})
	// An update that does not mention the value leaves it alone.
	o.ok("items_update", map[string]any{"id": id, "insured": true})
	got := o.entity(id)
	require.NotNil(t, got.EstimatedMarketValue)
	assert.InDelta(t, 40, *got.EstimatedMarketValue, 0.001)
	assert.Equal(t, "2026-05-01", got.EstimatedMarketValueDate.String())
	assert.Equal(t, "recent sales", got.EstimatedMarketValueJustification)

	o.ok("items_update", map[string]any{"id": id, "estimatedMarketValue": nil, "estimatedMarketValueDate": ""})
	got = o.entity(id)
	assert.Nil(t, got.EstimatedMarketValue)
	assert.True(t, got.EstimatedMarketValueDate.Time().IsZero())
	assert.Equal(t, "recent sales", got.EstimatedMarketValueJustification)
}

func TestMCPToolsMatchRESTSafeguards(t *testing.T) {
	t.Run("demo mode", func(t *testing.T) {
		o := newMCPOwner(t, func(c *config.Config) { c.Demo = true })
		o.fails("users_self_delete", nil, "demo")
		o.fails("users_change_password", map[string]any{"current": "correct horse battery staple", "new": "brand new password"}, "demo")
	})

	t.Run("local login disabled", func(t *testing.T) {
		o := newMCPOwner(t, func(c *config.Config) { c.Options.AllowLocalLogin = false })
		o.fails("users_register", map[string]any{"name": "n", keyEmail: "n@example.com", keyPassword: "another long password", "token": "x"}, "local login")
	})

	t.Run("registration rate limit", func(t *testing.T) {
		o := newMCPOwner(t)
		o.a.conf.Auth.RateLimit.Enabled = true
		o.a.registerLimiter = newSimpleRateLimiter(1, time.Minute, false)
		args := map[string]any{"name": "n", keyEmail: "n@example.com", keyPassword: "another long password", "token": "bogus"}
		_, _ = o.callAs(o.token, "users_register", args)
		o.fails("users_register", args, "rate limit")
	})

	t.Run("registration disabled", func(t *testing.T) {
		o := newMCPOwner(t, func(c *config.Config) { c.Options.AllowRegistration = false })
		o.fails("users_register", map[string]any{"name": "n", keyEmail: "n@example.com", keyPassword: "another long password", "token": ""}, "disabled")
		// An invitation still lets someone join, as it does over REST.
		o.member("invited@example.com")
	})

	t.Run("invitation lifetime", func(t *testing.T) {
		o := newMCPOwner(t)
		var out struct {
			Invitation struct {
				ExpiresAt time.Time `json:"expiresAt"`
			} `json:"invitation"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("group_invitations_create", nil)), &out))
		assert.WithinDuration(t, time.Now().Add(24*time.Hour), out.Invitation.ExpiresAt, time.Minute)
	})

	t.Run("location asset IDs", func(t *testing.T) {
		o := newMCPOwner(t)
		first := o.entity(o.location("Garage", uuid.Nil))
		second := o.entity(o.location("Shelf", first.ID))
		assert.False(t, first.AssetID.Nil())
		assert.Equal(t, first.AssetID+1, second.AssetID)
		assert.Equal(t, second.AssetID+1, o.entity(o.item("Drill", second.ID)).AssetID)
	})

	t.Run("placement loops", func(t *testing.T) {
		const want = "inside itself"
		o := newMCPOwner(t)
		house := o.location("House", uuid.Nil)
		room := o.location("Room", house)
		box := o.item("Box", room)
		pouch := o.item("Pouch", box)

		o.fails("locations_update", map[string]any{"id": house, keyParentID: room}, want)
		o.fails("locations_update", map[string]any{"id": house, keyParentID: house}, want)
		o.fails("items_update", map[string]any{"id": box, keyParentID: pouch}, want)
		o.fails("items_patch", map[string]any{"id": box, keyParentID: pouch}, want)
		assert.Equal(t, room, parentOf(o.entity(box)))
		assert.Equal(t, uuid.Nil, parentOf(o.entity(house)))
	})

	t.Run("members and groups", func(t *testing.T) {
		o := newMCPOwner(t)
		o.fails("group_member_remove", map[string]any{"userId": o.uid}, "yourself")
		o.fails("group_delete", nil, "only")
		o.fails("group_update", map[string]any{"currency": "zzz"}, "currency")
		o.fails("group_invitations_create", map[string]any{"uses": 101}, "uses")
		o.fails("group_invitations_create", map[string]any{"expiresAt": "next week"}, "expiresAt")

		memberID, _ := o.member("member@example.com")
		o.ok("group_member_remove", map[string]any{"userId": memberID})
		// The owner is now the last member.
		o.fails("group_member_remove", map[string]any{"userId": uuid.New()}, "last member")
	})

	t.Run("notifiers", func(t *testing.T) {
		o := newMCPOwner(t, func(c *config.Config) { c.Notifier.BlockLocalhost = true })
		const blocked = "generic://http://127.0.0.1:9/hook"
		o.fails("notifiers_create", map[string]any{"name": "n", "url": blocked}, "localhost")
		id := o.create("notifiers_create", map[string]any{"name": "n", "url": "discord://token@123456"})
		o.fails("notifiers_update", map[string]any{"id": id, "url": blocked}, "localhost")
		o.fails("notifiers_test", map[string]any{"url": blocked}, "localhost")

		o.a.notifierTestLimiter = newSimpleRateLimiter(1, time.Minute, false)
		_, _ = o.callAs(o.token, "notifiers_test", map[string]any{"url": blocked})
		o.fails("notifiers_test", map[string]any{"url": blocked}, "rate limit")
	})

	t.Run("field limits", func(t *testing.T) {
		o := newMCPOwner(t)
		long := strings.Repeat("x", 300)
		o.fails("items_create", map[string]any{"name": long}, "Name")
		o.fails("locations_create", map[string]any{"name": long}, "Name")
		o.fails("tags_create", map[string]any{"name": long}, "Name")
	})
}

func TestMCPMaintenanceCost(t *testing.T) {
	o := newMCPOwner(t)
	id := o.item("Mower", o.location("Shed", uuid.Nil))

	o.ok("items_maintenance_create", map[string]any{"id": id, "name": "Blade", "cost": 12.5, "scheduledDate": "2026-01-02"})
	entries, err := o.a.repos.MaintEntry.GetMaintenanceByItemID(context.Background(), o.gid, id, repo.MaintenanceFilters{})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.InDelta(t, 12.5, entries[0].Cost, 0.001)

	o.fails("items_maintenance_create", map[string]any{"id": id, "name": "Undated"}, "Date")
	o.fails("items_maintenance_create", map[string]any{"id": id, "name": "Bad", "scheduledDate": "soon"}, "invalid date")
}

func TestMCPReportingAndDates(t *testing.T) {
	o := newMCPOwner(t)
	garage := o.location("Garage", uuid.Nil)
	box := o.item("Box", garage)
	nested := o.item("Nested", box)

	o.ok("items_update", map[string]any{"id": nested, "purchasePrice": 10, "purchaseTime": "2025-03-04"})
	assert.Equal(t, "2025-03-04", o.entity(nested).PurchaseDate.String())
	o.fails("items_update", map[string]any{"id": nested, "purchaseDate": "last spring"}, "invalid date")

	type bucket struct {
		Label string  `json:"label"`
		Total float64 `json:"total"`
	}
	var summary struct {
		Matched    int      `json:"matched"`
		ByLocation []bucket `json:"byLocation"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_spend_summary", map[string]any{
		"locationIds": []any{garage}, "startDate": "2025-01-01",
	})), &summary))
	assert.Equal(t, 1, summary.Matched)
	assert.Equal(t, []bucket{{Label: "Garage", Total: 10}}, summary.ByLocation)

	o.fails("reporting_spend_summary", map[string]any{"startDate": "yesterday"}, "startDate")
	o.fails("group_statistics_purchase_price", map[string]any{"end": "tomorrow"}, "end")

	var stats struct {
		Start time.Time `json:"start"`
		End   time.Time `json:"end"`
	}
	require.NoError(t, json.Unmarshal([]byte(o.ok("group_statistics_purchase_price", nil)), &stats))
	assert.WithinDuration(t, time.Now().AddDate(0, -1, 0), stats.Start, time.Minute)
	assert.WithinDuration(t, time.Now(), stats.End, time.Minute)
}

func TestMCPLocationsDelete(t *testing.T) {
	ctx := context.Background()
	o := newMCPOwner(t)
	garage := o.location("Garage", uuid.Nil)
	item := o.item("Box", garage)

	o.fails("locations_delete", map[string]any{"id": item}, "not a location")
	o.entity(item)

	shed := o.location("Shed", uuid.Nil)
	att, err := o.a.repos.Attachments.Create(ctx, shed, repo.ItemCreateAttachment{
		Title: "plan.txt", Content: strings.NewReader("plan " + uuid.NewString()),
	}, attachment.TypeAttachment, false)
	require.NoError(t, err)
	file := filepath.Join(os.TempDir(), att.Path)
	require.FileExists(t, file)

	o.ok("locations_delete", map[string]any{"id": shed})
	assert.NoFileExists(t, file)
}

func TestMCPTagSubtree(t *testing.T) {
	o := newMCPOwner(t, func(c *config.Config) { c.MCP.MaxBulkActionItems = 2 })
	root := o.location("House", uuid.Nil)
	room := o.location("Room", root)
	box := o.item("A box", root)
	o.item("B nested", box)
	o.item("C in room", room)
	o.item("Elsewhere", o.location("Other", uuid.Nil))
	tag := o.create("tags_create", map[string]any{"name": "t"})

	o.fails("actions_tag_subtree", map[string]any{keyLocationID: box, "tagId": tag}, "not a location")
	o.fails("actions_tag_subtree", map[string]any{keyLocationID: uuid.New(), "tagId": tag}, "not a location")

	run := func() (tagged []string, truncated bool, total int) {
		var out struct {
			Truncated    bool `json:"truncated"`
			TotalMatched int  `json:"totalMatched"`
			Results      []struct {
				Name   string `json:"name"`
				Status string `json:"status"`
			} `json:"results"`
		}
		require.NoError(t, json.Unmarshal([]byte(o.ok("actions_tag_subtree", map[string]any{keyLocationID: root, "tagId": tag})), &out))
		for _, r := range out.Results {
			if r.Status == "tagged" {
				tagged = append(tagged, r.Name)
			}
		}
		return tagged, out.Truncated, out.TotalMatched
	}

	first, truncated, total := run()
	assert.Equal(t, []string{"A box", "B nested"}, first)
	assert.True(t, truncated)
	assert.Equal(t, 3, total)

	second, _, _ := run()
	assert.Equal(t, []string{"C in room"}, second)
}

func TestMCPItemsListDescription(t *testing.T) {
	o := newMCPOwner(t)
	rec := mcpPost(o.r, o.token, mcpListTools)
	var out struct {
		Result struct {
			Tools []struct{ Name, Description string }
		}
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	for _, tool := range out.Result.Tools {
		if tool.Name == "items_list" {
			assert.Contains(t, tool.Description, "Returns items only", fmt.Sprint(tool))
			return
		}
	}
	t.Fatal("items_list not listed")
}
