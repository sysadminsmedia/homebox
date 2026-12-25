package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/sysadminsmedia/homebox/backend/internal/core/services"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
)

const (
	testKeyItemID        = "itemId"
	testKeyFilename      = "filename"
	testKeyContentBase64 = "contentBase64"
	testKeyFields        = "fields"
	testFieldWatts       = "Watts"
	testKeyEMV           = "estimatedMarketValue"
	testKeyPurchasePrice = "purchasePrice"
	testKeyEMVDate       = "estimatedMarketValueDate"
	testKeyImportRef     = "importRef"
)

func (o *mcpOwner) callRaw(token, name string, args map[string]any) (int, map[string]any) {
	o.t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	rec := mcpPost(o.r, token, map[string]any{
		keyJSONRPC: "2.0", "id": 1, keyMethod: "tools/call",
		"params": map[string]any{"name": name, "arguments": args},
	})
	var resp map[string]any
	require.NoError(o.t, json.Unmarshal(rec.Body.Bytes(), &resp), rec.Body.String())
	return rec.Code, resp
}

func makeTestPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func makeTestPDF(label string) []byte {
	return []byte("%PDF-1.4\n% " + label + "\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n")
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestMCP_AttachmentsEndToEnd(t *testing.T) {
	o := newMCPOwner(t)

	// Create a second isolated user/group to test cross-tenant authorization.
	ctx := context.Background()
	_, err := o.a.services.User.RegisterUser(ctx, services.UserRegistration{
		Name: "Other", Email: "other@example.com", Password: "correct horse battery staple",
	})
	require.NoError(t, err)
	otherTok, err := o.a.services.User.Login(ctx, "other@example.com", "correct horse battery staple", false)
	require.NoError(t, err)

	var item map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_create", map[string]any{"name": "Camera"})), &item))
	itemID := item["id"].(string)

	pngBytes := makeTestPNG(t, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	pdfBytes := makeTestPDF("receipt-001")

	// Upload photo
	var up1 map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_upload", map[string]any{
		testKeyItemID:        itemID,
		testKeyFilename:      "camera.png",
		"type":               "photo",
		"primary":            true,
		testKeyContentBase64: base64.StdEncoding.EncodeToString(pngBytes),
		"expectedSizeBytes":  len(pngBytes),
		"expectedSha256":     sha256Hex(pngBytes),
	})), &up1))
	assert.Equal(t, false, up1["deduplicated"])
	att1 := up1["attachment"].(map[string]any)
	att1ID := att1["id"].(string)
	assert.Equal(t, "camera.png", att1["title"])
	assert.Equal(t, "photo", att1["type"])
	assert.Equal(t, true, att1["primary"])

	// Retry same upload -> deduplicated!
	var upDup map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_upload", map[string]any{
		testKeyItemID:        itemID,
		testKeyFilename:      "camera-retry.png",
		"type":               "photo",
		testKeyContentBase64: base64.StdEncoding.EncodeToString(pngBytes),
	})), &upDup))
	assert.Equal(t, true, upDup["deduplicated"])
	assert.Equal(t, att1ID, upDup["attachment"].(map[string]any)["id"])

	// Upload PDF receipt
	var upPDF map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_upload", map[string]any{
		testKeyItemID:        itemID,
		testKeyFilename:      "receipt.pdf",
		"type":               "receipt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString(pdfBytes),
	})), &upPDF))
	pdfID := upPDF["attachment"].(map[string]any)["id"].(string)

	// List attachments (2 total: photo + receipt)
	var listRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_list", map[string]any{testKeyItemID: itemID})), &listRes))
	assert.InDelta(t, float64(2), listRes["count"], 0)

	// Get original image as native MCP ImageContent
	code, rawImgResp := o.callRaw(o.token, "attachments_get", map[string]any{"id": att1ID, testKeyItemID: itemID})
	require.Equal(t, 200, code)
	imgContent := rawImgResp["result"].(map[string]any)["content"].([]any)
	require.GreaterOrEqual(t, len(imgContent), 2)
	assert.Equal(t, "image", imgContent[1].(map[string]any)["type"])
	gotImgBytes, err := base64.StdEncoding.DecodeString(imgContent[1].(map[string]any)["data"].(string))
	require.NoError(t, err)
	assert.Equal(t, pngBytes, gotImgBytes)

	// Get original PDF as base64 JSON and verify exact bytes
	var gotPDF map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_get", map[string]any{
		"id":       pdfID,
		"encoding": "base64",
	})), &gotPDF))
	decodedPDF, err := base64.StdEncoding.DecodeString(gotPDF["dataBase64"].(string))
	require.NoError(t, err)
	assert.Equal(t, pdfBytes, decodedPDF)
	assert.Equal(t, sha256Hex(pdfBytes), gotPDF["sha256"])

	// External link: reject non-http(s), accept https
	errText, isErr := o.callAs(o.token, "attachments_add_link", map[string]any{
		testKeyItemID: itemID, "url": "file:///etc/passwd", "title": "Bad",
	})
	assert.True(t, isErr)
	assert.Contains(t, errText, "validation_error")

	o.ok("attachments_add_link", map[string]any{
		testKeyItemID: itemID, "url": "https://example.com/manual.pdf", "title": "Online Manual", "type": "manual",
	})

	// Update metadata partially without losing title
	var updAtt map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_update", map[string]any{
		testKeyItemID: itemID, "id": pdfID, "title": "Store Receipt.pdf",
	})), &updAtt))
	assert.Equal(t, "Store Receipt.pdf", updAtt["attachment"].(map[string]any)["title"])
	assert.Equal(t, "receipt", updAtt["attachment"].(map[string]any)["type"])

	// Replace PDF attachment
	newPDFBytes := makeTestPDF("receipt-002-revised")
	var repRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_replace", map[string]any{
		testKeyItemID:        itemID,
		"id":                 pdfID,
		testKeyContentBase64: base64.StdEncoding.EncodeToString(newPDFBytes),
	})), &repRes))
	newPDFID := repRes["attachment"].(map[string]any)["id"].(string)
	assert.NotEqual(t, pdfID, newPDFID)
	assert.Equal(t, "Store Receipt.pdf", repRes["attachment"].(map[string]any)["title"])

	// Cross-tenant access denied!
	_, isErr = o.callAs(otherTok.Raw, "attachments_list", map[string]any{testKeyItemID: itemID})
	assert.True(t, isErr)
	_, isErr = o.callAs(otherTok.Raw, "attachments_get", map[string]any{"id": att1ID})
	assert.True(t, isErr)
	_, isErr = o.callAs(otherTok.Raw, "attachments_delete", map[string]any{"id": att1ID})
	assert.True(t, isErr)

	// Explicit delete works for owner
	var delRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_delete", map[string]any{"id": newPDFID, testKeyItemID: itemID})), &delRes))
	assert.Equal(t, true, delRes["deleted"])
}

func TestMCP_CustomFieldsTypedAndLeadingZeros(t *testing.T) {
	o := newMCPOwner(t)

	var item map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_create", map[string]any{"name": "Storage Box"})), &item))
	itemID := item["id"].(string)

	// Set text (with leading zeros), number, boolean, and time fields.
	var setRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_custom_fields_set", map[string]any{
		testKeyItemID: itemID,
		testKeyFields: []map[string]any{
			{"name": "Box Code", "type": "text", "textValue": "00042"},
			{"name": testFieldWatts, "type": "number", "numberValue": 65},
			{"name": "Fragile", "type": "boolean", "booleanValue": true},
			{"name": "Inspected At", "type": "time", "timeValue": "2025-05-01T12:00:00Z"},
		},
	})), &setRes))
	updatedAt := setRes["updatedAt"].(string)
	assert.Len(t, setRes[testKeyFields].([]any), 4)

	// Verify round trip preserves leading zeros and time value.
	var listRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_custom_fields_list", map[string]any{testKeyItemID: itemID})), &listRes))
	byName := map[string]map[string]any{}
	for _, raw := range listRes[testKeyFields].([]any) {
		f := raw.(map[string]any)
		byName[f["name"].(string)] = f
	}
	assert.Equal(t, "00042", byName["Box Code"]["value"])
	assert.InDelta(t, float64(65), byName[testFieldWatts]["value"], 0)
	assert.Equal(t, true, byName["Fragile"]["value"])
	assert.Equal(t, "2025-05-01T12:00:00Z", byName["Inspected At"]["value"])

	// Partial update of Watts leaves Box Code, Fragile, and Inspected At intact.
	var partialRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_custom_fields_set", map[string]any{
		testKeyItemID: itemID,
		"ifUpdatedAt": updatedAt,
		testKeyFields: []map[string]any{{"name": testFieldWatts, "numberValue": 100}},
	})), &partialRes))
	assert.Len(t, partialRes[testKeyFields].([]any), 4)

	// Stale ifUpdatedAt returns structured conflict error.
	errText, isErr := o.callAs(o.token, "items_custom_fields_set", map[string]any{
		testKeyItemID: itemID,
		"ifUpdatedAt": "2020-01-01T00:00:00Z",
		testKeyFields: []map[string]any{{"name": testFieldWatts, "numberValue": 120}},
	})
	assert.True(t, isErr)
	assert.Contains(t, errText, "conflict")

	// Clear Box Code AND Inspected At (time field) distinctly from leaving them unchanged.
	o.ok("items_custom_fields_set", map[string]any{
		testKeyItemID: itemID,
		testKeyFields: []map[string]any{
			{"name": "Box Code", "clear": true},
			{"name": "Inspected At", "clear": true},
		},
	})
	var afterClear map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_custom_fields_list", map[string]any{testKeyItemID: itemID})), &afterClear))
	for _, raw := range afterClear[testKeyFields].([]any) {
		f := raw.(map[string]any)
		if f["name"] == "Box Code" {
			assert.Empty(t, f["value"])
			assert.Equal(t, true, f["isEmpty"])
		}
		if f["name"] == "Inspected At" {
			assert.Nil(t, f["value"])
			assert.Equal(t, true, f["isEmpty"])
		}
		if f["name"] == testFieldWatts {
			assert.InDelta(t, float64(100), f["value"], 0)
		}
	}

	// Filter items by empty Box Code and numeric Watts range.
	var qRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{
		"fieldFilters": []map[string]any{
			{"name": "Box Code", "op": "empty"},
			{"name": testFieldWatts, "op": "between", "type": "number", "value": 80, "valueMax": 120},
		},
	})), &qRes))
	assert.InDelta(t, float64(1), qRes["total"], 0)

	// Remove Fragile field only.
	o.ok("items_custom_fields_remove", map[string]any{testKeyItemID: itemID, "names": []string{"Fragile"}})
	var afterRm map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_custom_fields_list", map[string]any{testKeyItemID: itemID})), &afterRm))
	assert.InDelta(t, float64(3), afterRm["count"], 0)
}

func TestMCP_ExportSyncBulkHierarchyValuationLifecycle(t *testing.T) {
	o := newMCPOwner(t)

	// Locations: House -> Office
	var house, office map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_create", map[string]any{"name": "House"})), &house))
	houseID := house["id"].(string)
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_create", map[string]any{"name": "Office", keyParentID: houseID})), &office))
	officeID := office["id"].(string)

	// Cycle prevention on locations_update
	_, isErr := o.callAs(o.token, "locations_update", map[string]any{"id": houseID, keyParentID: officeID})
	assert.True(t, isErr)

	// Tags: Work -> Hardware, Personal
	var workTag, hwTag, personalTag map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("tags_create", map[string]any{"name": "Work"})), &workTag))
	workTagID := workTag["id"].(string)
	require.NoError(t, json.Unmarshal([]byte(o.ok("tags_create", map[string]any{"name": "Hardware", keyParentID: workTagID})), &hwTag))
	hwTagID := hwTag["id"].(string)
	require.NoError(t, json.Unmarshal([]byte(o.ok("tags_create", map[string]any{"name": "Personal"})), &personalTag))
	personalTagID := personalTag["id"].(string)

	// Cycle prevention on tags_update
	_, isErr = o.callAs(o.token, "tags_update", map[string]any{"id": workTagID, keyParentID: hwTagID})
	assert.True(t, isErr)

	// Batch create with idempotency key (importRef)
	var bc1 map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_batch_create", map[string]any{
		"items": []map[string]any{
			{"name": "Laptop", keyParentID: officeID, testKeyPurchasePrice: 1500, testKeyEMV: 900, testKeyEMVDate: time.Now().UTC().Format("2006-01-02"), "tagIds": []string{hwTagID, personalTagID}, testKeyImportRef: "seed-laptop", "serialNumber": "00123ABC"},
			{"name": "Cable Pack", "quantity": 5, keyParentID: officeID, testKeyPurchasePrice: 50, testKeyEMV: 0, testKeyEMVDate: "2020-01-01", "tagIds": []string{hwTagID}, testKeyImportRef: "seed-cables"},
			{"name": "Old Lamp", keyParentID: houseID, testKeyPurchasePrice: 40, "archived": true, testKeyImportRef: "seed-lamp"},
		},
	})), &bc1))
	assert.InDelta(t, float64(3), bc1["succeeded"], 0)

	// Re-run batch create -> already_exists (idempotent!)
	var bc2 map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_batch_create", map[string]any{
		"items": []map[string]any{
			{"name": "Laptop", testKeyImportRef: "seed-laptop"},
		},
	})), &bc2))
	assert.InDelta(t, float64(1), bc2["skipped"], 0)

	results := bc1["results"].([]any)
	laptopID := results[0].(map[string]any)["id"].(string)
	cableID := results[1].(map[string]any)["id"].(string)

	// CSV export includes HB.id, asset ID, custom fields, estimated market value, archived status
	var csvRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_export_csv", nil)), &csvRes))
	csvText := csvRes["csv"].(string)
	assert.Contains(t, csvText, "HB.id")
	assert.Contains(t, csvText, laptopID)
	assert.Contains(t, csvText, "Laptop")

	// Enriched locations_tree & tags_tree (find our House node among default locations)
	var locTree []map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_tree", map[string]any{"includeMetadata": true})), &locTree))
	var houseNode map[string]any
	for _, n := range locTree {
		if n["id"] == houseID {
			houseNode = n
			break
		}
	}
	require.NotNil(t, houseNode, "House node not found in locations_tree")
	assert.InDelta(t, float64(2), houseNode["subtreeCount"], 0)

	var tagTree map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("tags_tree", nil)), &tagTree))
	assert.GreaterOrEqual(t, tagTree["count"].(float64), float64(3))

	// Resolve by barcode preserving leading zeros
	var resolved map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("entities_resolve", map[string]any{"identifier": "00123ABC", "kind": "barcode"})), &resolved))
	assert.Equal(t, "exact", resolved["status"])
	assert.Equal(t, laptopID, resolved["match"].(map[string]any)["id"])

	// Valuation summary: NO double-counting for Laptop (which has 2 tags), excludes archived Old Lamp!
	var valSum map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", map[string]any{
		"excludeArchived":     true,
		"maxValuationAgeDays": 365,
	})), &valSum))
	totals := valSum["totals"].(map[string]any)
	assert.InDelta(t, float64(2), totals["itemCount"], 0)
	assert.InDelta(t, float64(1550), totals["purchaseTotal"], 0)
	assert.InDelta(t, float64(900), totals["marketValueTotal"], 0)
	assert.InDelta(t, float64(1), totals["valuedCount"], 0)
	assert.InDelta(t, float64(1), totals["staleCount"], 0)

	// Split Cable Pack with nonexistent parentId must fail cleanly without leaving a duplicate.
	_, isErr = o.callAs(o.token, "items_split", map[string]any{
		"id":            cableID,
		"splitQuantity": 2,
		keyParentID:     "00000000-0000-0000-0000-000000000099",
	})
	assert.True(t, isErr)

	// Invalid extended create args must fail before inserting a partial item.
	_, isErr = o.callAs(o.token, "items_create", map[string]any{
		"name":           "Should Not Persist",
		"purchaseDate":   "not-a-date",
		testKeyImportRef: "bad-extended-ref",
	})
	assert.True(t, isErr)

	// Split Cable Pack (qty 5 -> 3 + 2); monetary total (50) is allocated proportionally (30 + 20).
	var splitRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_split", map[string]any{
		"id":            cableID,
		"splitQuantity": 2,
		"newName":       "Spare Cables",
	})), &splitRes))
	assert.InDelta(t, float64(3), splitRes["source"].(map[string]any)["quantity"], 0)
	assert.InDelta(t, float64(30), splitRes["source"].(map[string]any)[testKeyPurchasePrice], 0)
	splitID := splitRes["splitRecord"].(map[string]any)["id"].(string)
	assert.InDelta(t, float64(2), splitRes["splitRecord"].(map[string]any)["quantity"], 0)
	assert.InDelta(t, float64(20), splitRes["splitRecord"].(map[string]any)[testKeyPurchasePrice], 0)

	// Attach external link to split item and verify merge with attachmentMode='move' transfers it.
	o.ok("attachments_add_link", map[string]any{
		testKeyItemID: splitID,
		"url":         "https://example.com/cables-spec",
		"title":       "Cable Spec",
		"type":        "manual",
	})

	// Merge Spare Cables back into Cable Pack (delete requires confirmDeleteSource=true)
	_, isErr = o.callAs(o.token, "items_merge", map[string]any{
		"sourceId": splitID, "targetId": cableID, "sourceDisposition": "delete",
	})
	assert.True(t, isErr)

	var mergeRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_merge", map[string]any{
		"sourceId": splitID, "targetId": cableID, "attachmentMode": "move", "sourceDisposition": "delete", "confirmDeleteSource": true,
	})), &mergeRes))
	assert.InDelta(t, float64(5), mergeRes["target"].(map[string]any)["quantity"], 0)
	assert.InDelta(t, float64(50), mergeRes["target"].(map[string]any)[testKeyPurchasePrice], 0)
	assert.InDelta(t, float64(1), mergeRes["copiedAttachments"], 0)

	// Incremental sync includes archived items + snapshot IDs
	var chgRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_changes", map[string]any{"includeArchived": true, "limit": 2})), &chgRes))
	assert.Equal(t, true, chgRes["hasMore"])
	assert.NotEmpty(t, chgRes["nextCursor"])

	var idsRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_ids", nil)), &idsRes))
	assert.GreaterOrEqual(t, idsRes["count"].(float64), float64(5))
}

func TestMCP_RateLimitReturnsStructuredError(t *testing.T) {
	o := newMCPOwner(t, func(c *config.Config) {
		c.MCP.RateLimitEnabled = true
		c.MCP.RateLimitRPM = 60
		c.MCP.RateLimitBurst = 1
	})
	o.ok("currency_list", nil)
	errText, isErr := o.callAs(o.token, "currency_list", nil)
	assert.True(t, isErr)
	assert.Contains(t, errText, "rate_limited")
	assert.Contains(t, errText, "retryAfterSeconds")
}

// TestMCP_FullInventoryAssistantWorkflow exercises the complete acceptance test
// over MCP alone against an isolated fixture database:
// discover new record -> read original photo -> identify & set metadata/custom fields
// -> attach receipt & manual PDFs -> apply tags -> assign location -> set valuation
// -> refresh full dashboard via inventory_query, inventory_export_csv, reporting_valuation_summary.
func TestMCP_FullInventoryAssistantWorkflow(t *testing.T) {
	o := newMCPOwner(t)

	// Seed an unidentified intake item with an original photo.
	var intake map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_create", map[string]any{"name": "Unknown Power Tool"})), &intake))
	itemID := intake["id"].(string)
	origPhoto := makeTestPNG(t, color.RGBA{R: 12, G: 120, B: 200, A: 255})
	o.ok("attachments_upload", map[string]any{
		testKeyItemID:        itemID,
		testKeyFilename:      "intake-photo.png",
		"type":               "photo",
		"primary":            true,
		testKeyContentBase64: base64.StdEncoding.EncodeToString(origPhoto),
	})

	// 1. Discover new items missing manufacturer & valuation.
	var discovered map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{
		"isLocation":    false,
		"missingFields": []string{"manufacturer", testKeyEMV},
	})), &discovered))
	require.InDelta(t, float64(1), discovered["total"], 0)

	// 2. Read original photo bytes.
	var attList map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("attachments_list", map[string]any{testKeyItemID: itemID})), &attList))
	photoID := attList["attachments"].([]any)[0].(map[string]any)["id"].(string)
	code, rawPhotoResp := o.callRaw(o.token, "attachments_get", map[string]any{"id": photoID, "mode": "original"})
	require.Equal(t, 200, code)
	imgBlock := rawPhotoResp["result"].(map[string]any)["content"].([]any)[1].(map[string]any)
	gotBytes, err := base64.StdEncoding.DecodeString(imgBlock["data"].(string))
	require.NoError(t, err)
	assert.Equal(t, origPhoto, gotBytes)

	// 3. Identify & set manufacturer/model/serial/purchase/warranty details & custom fields.
	var loc, tag map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_create", map[string]any{"name": "Workshop"})), &loc))
	require.NoError(t, json.Unmarshal([]byte(o.ok("tags_create", map[string]any{"name": "Tools"})), &tag))

	today := time.Now().UTC().Format("2006-01-02")
	o.ok("items_update", map[string]any{
		"id":                                itemID,
		"name":                              "DeWalt Cordless Drill",
		"manufacturer":                      "DeWalt",
		"modelNumber":                       "DCD777",
		"serialNumber":                      "000987654",
		testKeyPurchasePrice:                199.99,
		"purchaseFrom":                      "Hardware Store",
		"purchaseDate":                      "2024-06-15",
		"warrantyDetails":                   "3-year limited",
		"warrantyExpires":                   "2027-06-15",
		keyParentID:                         loc["id"].(string),
		"tagIds":                            []string{tag["id"].(string)},
		testKeyEMV:                          125.00,
		testKeyEMVDate:                      today,
		"estimatedMarketValueJustification": "Comparable used listings",
	})
	o.ok("items_custom_fields_set", map[string]any{
		testKeyItemID: itemID,
		testKeyFields: []map[string]any{
			{"name": "UPC", "type": "text", "textValue": "00885911456789"},
			{"name": "Voltage", "type": "number", "numberValue": 20},
		},
	})

	// 4. Attach original receipt & manual PDFs.
	receiptPDF := makeTestPDF("dewalt-receipt")
	manualPDF := makeTestPDF("dewalt-manual")
	o.ok("attachments_upload", map[string]any{
		testKeyItemID: itemID, testKeyFilename: "receipt.pdf", "type": "receipt",
		testKeyContentBase64: base64.StdEncoding.EncodeToString(receiptPDF),
	})
	o.ok("attachments_upload", map[string]any{
		testKeyItemID: itemID, testKeyFilename: "manual.pdf", "type": "manual",
		testKeyContentBase64: base64.StdEncoding.EncodeToString(manualPDF),
	})

	// 5. Refresh complete dashboard via query, CSV export, and valuation report.
	var dash map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{"isLocation": false, "view": "summary"})), &dash))
	require.InDelta(t, float64(1), dash["total"], 0)
	row := dash["items"].([]any)[0].(map[string]any)
	assert.Equal(t, "DeWalt Cordless Drill", row["name"])
	assert.InDelta(t, float64(3), row["attachmentCount"], 0)
	assert.InDelta(t, float64(2), row["customFieldCount"], 0)

	var csvOut map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_export_csv", nil)), &csvOut))
	assert.Contains(t, csvOut["csv"].(string), "00885911456789")
	assert.Contains(t, csvOut["csv"].(string), itemID)

	var valOut map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("reporting_valuation_summary", nil)), &valOut))
	assert.InDelta(t, float64(125), valOut["totals"].(map[string]any)["marketValueTotal"], 0)
}

func TestMCPCrossLocationParentExportAndPaths(t *testing.T) {
	o := newMCPOwner(t)

	var binA, binB map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_create", map[string]any{"name": "Bin A"})), &binA))
	require.NoError(t, json.Unmarshal([]byte(o.ok("locations_create", map[string]any{"name": "Bin B"})), &binB))
	binAID := binA["id"].(string)
	binBID := binB["id"].(string)

	var device, adapter map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_create", map[string]any{"name": "Device", keyParentID: binBID})), &device))
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_create", map[string]any{"name": "Power Adapter", keyParentID: binAID})), &adapter))
	deviceID := device["id"].(string)
	adapterID := adapter["id"].(string)

	// Reproduce issue #43: reparent adapter to device while keeping explicit locationId = Bin A.
	o.ok("items_batch_update", map[string]any{
		"updates": []map[string]any{
			{"id": adapterID, keyParentID: deviceID, "locationId": binAID},
		},
	})

	// items_get reports parent = Device and location = Bin A.
	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_get", map[string]any{"id": adapterID})), &got))
	assert.Equal(t, deviceID, got["parent"].(map[string]any)["id"])
	assert.Equal(t, binAID, got["location"].(map[string]any)["id"])
	assert.Equal(t, binAID, got["locationId"])

	// inventory_export_csv({asText: true}) reports HB.location = "Bin A".
	rawCSV := o.ok("inventory_export_csv", map[string]any{"asText": true})
	var csvText string
	if err := json.Unmarshal([]byte(rawCSV), &csvText); err != nil {
		csvText = rawCSV
	}
	records, err := csv.NewReader(bytes.NewBufferString(csvText)).ReadAll()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(records), 2)
	idCol, locCol := -1, -1
	for i, h := range records[0] {
		switch h {
		case "HB.id":
			idCol = i
		case "HB.location":
			locCol = i
		}
	}
	require.GreaterOrEqual(t, idCol, 0)
	require.GreaterOrEqual(t, locCol, 0)
	foundAdapter := false
	for _, r := range records[1:] {
		if r[idCol] == adapterID {
			foundAdapter = true
			assert.Equal(t, "Bin A", r[locCol])
		}
	}
	require.True(t, foundAdapter, "adapter row not found in CSV export")

	// inventory_query agrees on locationId, locationName, and locationPath.
	var qRes map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("inventory_query", map[string]any{"q": "Power Adapter", "view": "summary"})), &qRes))
	qItems := qRes["items"].([]any)
	require.Len(t, qItems, 1)
	qRow := qItems[0].(map[string]any)
	assert.Equal(t, binAID, qRow["locationId"])
	assert.Equal(t, "Bin A", qRow["locationName"])
	assert.Equal(t, "Bin A", qRow["locationPath"])

	// items_get_path preserves the logical parent containment path by default.
	var parentPath []map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_get_path", map[string]any{"id": adapterID})), &parentPath))
	parentNames := make([]string, len(parentPath))
	for i, p := range parentPath {
		parentNames[i] = p["name"].(string)
	}
	assert.Equal(t, []string{"Bin B", "Device", "Power Adapter"}, parentNames)

	// items_get_path with pathType="location" returns the physical location path.
	var locPath []map[string]any
	require.NoError(t, json.Unmarshal([]byte(o.ok("items_get_path", map[string]any{"id": adapterID, "pathType": "location"})), &locPath))
	locNames := make([]string, len(locPath))
	for i, p := range locPath {
		locNames[i] = p["name"].(string)
	}
	assert.Equal(t, []string{"Bin A"}, locNames)
}
