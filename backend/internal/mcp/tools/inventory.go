package tools

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type syncCursor struct {
	UpdatedAt string `json:"u"`
	ID        string `json:"id"`
	Offset    int    `json:"o,omitempty"`
}

func encodeCursor(c syncCursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string) (syncCursor, error) {
	var c syncCursor
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return c, NewStructuredError(errCodeValidation, "invalid cursor")
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, NewStructuredError(errCodeValidation, "invalid cursor payload")
	}
	return c, nil
}

// claimIfUpdatedAt atomically enforces ifUpdatedAt in the database when set.
func claimIfUpdatedAt(ctx context.Context, env *Env, gid, id uuid.UUID, args map[string]any, actual time.Time) error {
	raw, ok := getString(args, keyIfUpdatedAt)
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	expected, err := parseFlexibleTime(strings.TrimSpace(raw))
	if err != nil {
		return NewStructuredError(errCodeValidation, fmt.Sprintf("ifUpdatedAt: %s", err.Error()))
	}
	if err := checkIfUpdatedAt(args, actual); err != nil {
		return err
	}
	if err := env.Repos.Entities.ClaimEntityUpdate(ctx, gid, id, expected); err != nil {
		if errors.Is(err, repo.ErrOptimisticConflict) {
			return NewStructuredError(errCodeConflict, err.Error())
		}
		return err
	}
	return nil
}

// checkIfUpdatedAt enforces an optional optimistic concurrency precondition.
func checkIfUpdatedAt(args map[string]any, actual time.Time) error {
	raw, ok := getString(args, keyIfUpdatedAt)
	if !ok || strings.TrimSpace(raw) == "" {
		return nil
	}
	expected, err := parseFlexibleTime(strings.TrimSpace(raw))
	if err != nil {
		return NewStructuredError(errCodeValidation, fmt.Sprintf("ifUpdatedAt: %s", err.Error()))
	}
	// Compare at millisecond precision to avoid false conflicts across SQLite/JSON serialization.
	if !actual.UTC().Truncate(time.Millisecond).Equal(expected.UTC().Truncate(time.Millisecond)) {
		return NewStructuredError(
			errCodeConflict,
			fmt.Sprintf("optimistic concurrency conflict: expected updatedAt %s, current is %s", expected.UTC().Format(time.RFC3339Nano), actual.UTC().Format(time.RFC3339Nano)),
			map[string]any{
				"expectedUpdatedAt": expected.UTC().Format(time.RFC3339Nano),
				"currentUpdatedAt":  actual.UTC().Format(time.RFC3339Nano),
			},
		)
	}
	return nil
}

func descendantTagSet(tags []repo.TagSummary, roots []uuid.UUID, includeDescendants bool) map[uuid.UUID]bool {
	out := make(map[uuid.UUID]bool, len(roots))
	for _, r := range roots {
		out[r] = true
	}
	if !includeDescendants || len(roots) == 0 {
		return out
	}
	childrenByParent := map[uuid.UUID][]uuid.UUID{}
	for _, t := range tags {
		if t.ParentID != uuid.Nil {
			childrenByParent[t.ParentID] = append(childrenByParent[t.ParentID], t.ID)
		}
	}
	queue := append([]uuid.UUID(nil), roots...)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, ch := range childrenByParent[cur] {
			if !out[ch] {
				out[ch] = true
				queue = append(queue, ch)
			}
		}
	}
	return out
}

func hasPhoto(e repo.EntityOut) bool {
	if e.ImageID != nil && *e.ImageID != uuid.Nil {
		return true
	}
	for _, a := range e.Attachments {
		if a.Type == "photo" {
			return true
		}
	}
	return false
}

func isMissingField(e repo.EntityOut, byID map[uuid.UUID]repo.EntityOut, field string) bool {
	key := strings.TrimSpace(field)
	if strings.HasPrefix(key, "field:") {
		fname := strings.TrimPrefix(key, "field:")
		for _, f := range e.Fields {
			if strings.EqualFold(f.Name, fname) {
				return toCustomFieldView(f).IsEmpty
			}
		}
		return true
	}
	switch strings.ToLower(key) {
	case "photo", "image":
		return !hasPhoto(e)
	case "estimatedmarketvalue", "marketvalue":
		return e.EstimatedMarketValue == nil
	case "estimatedmarketvaluedate":
		return e.EstimatedMarketValueDate.Time().IsZero()
	case "estimatedmarketvaluejustification":
		return strings.TrimSpace(e.EstimatedMarketValueJustification) == ""
	case keyManufacturer:
		return strings.TrimSpace(e.Manufacturer) == ""
	case "modelnumber", "model":
		return strings.TrimSpace(e.ModelNumber) == ""
	case "serialnumber", "serial":
		return strings.TrimSpace(e.SerialNumber) == ""
	case "purchasedate":
		return e.PurchaseDate.Time().IsZero()
	case "purchaseprice":
		return e.PurchasePrice == 0
	case "purchasefrom":
		return strings.TrimSpace(e.PurchaseFrom) == ""
	case "location":
		return effectiveLocation(byID, e) == nil
	case "tags":
		return len(e.Tags) == 0
	case keyNotes:
		return strings.TrimSpace(e.Notes) == ""
	case "warrantyexpires":
		return !e.LifetimeWarranty && e.WarrantyExpires.Time().IsZero()
	case "description":
		return strings.TrimSpace(e.Description) == ""
	default:
		return false
	}
}

func classifyValuation(e repo.EntityOut, staleBefore time.Time) string {
	if e.EstimatedMarketValue == nil {
		return "missing"
	}
	if !staleBefore.IsZero() {
		vd := e.EstimatedMarketValueDate.Time()
		if vd.IsZero() || vd.Before(staleBefore) {
			return "stale"
		}
	}
	if *e.EstimatedMarketValue == 0 {
		return "zero"
	}
	return "present"
}

func buildEntityPathString(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) string {
	var parts []string
	seen := map[uuid.UUID]bool{e.ID: true}
	cur := e
	for cur.Parent != nil && !seen[cur.Parent.ID] {
		parent, ok := byID[cur.Parent.ID]
		if !ok {
			break
		}
		parts = append(parts, parent.Name)
		seen[parent.ID] = true
		cur = parent
	}
	slices.Reverse(parts)
	return strings.Join(parts, " / ")
}

func buildLocationPathString(byID map[uuid.UUID]repo.EntityOut, e repo.EntityOut) string {
	loc := effectiveLocation(byID, e)
	if loc == nil {
		return ""
	}
	prefix := buildEntityPathString(byID, *loc)
	if prefix != "" {
		return prefix + " / " + loc.Name
	}
	return loc.Name
}

func formatEntityView(e repo.EntityOut, byID map[uuid.UUID]repo.EntityOut, view string, selectFields []string) map[string]any {
	var base map[string]any
	if view == "full" {
		raw, _ := json.Marshal(e)
		_ = json.Unmarshal(raw, &base)
		base["locationPath"] = buildLocationPathString(byID, e)
		fields := make([]customFieldView, 0, len(e.Fields))
		for _, f := range e.Fields {
			fields = append(fields, toCustomFieldView(f))
		}
		base["fields"] = fields
	} else {
		locID, locName := resolveEffectiveLocation(e, byID)
		tagIDs := make([]string, 0, len(e.Tags))
		tagNames := make([]string, 0, len(e.Tags))
		for _, t := range e.Tags {
			tagIDs = append(tagIDs, t.ID.String())
			tagNames = append(tagNames, t.Name)
		}
		var emvDate any
		if !e.EstimatedMarketValueDate.Time().IsZero() {
			emvDate = e.EstimatedMarketValueDate.String()
		}
		base = map[string]any{
			"id":                        e.ID.String(),
			"assetId":                   e.AssetID.String(),
			"name":                      e.Name,
			keyIsLocation:               isLocationEntity(e),
			keyQuantity:                 e.Quantity,
			keyArchived:                 e.Archived,
			keyInsured:                  e.Insured,
			keyPurchasePrice:            e.PurchasePrice,
			keyEstimatedMarketValue:     e.EstimatedMarketValue,
			keyEstimatedMarketValueDate: emvDate,
			"locationName":              locName,
			"locationPath":              buildLocationPathString(byID, e),
			"tagIds":                    tagIDs,
			"tagNames":                  tagNames,
			"hasPhoto":                  hasPhoto(e),
			"attachmentCount":           len(e.Attachments),
			"customFieldCount":          len(e.Fields),
			keyUpdatedAt:                e.UpdatedAt.UTC().Format(time.RFC3339Nano),
			"createdAt":                 e.CreatedAt.UTC().Format(time.RFC3339Nano),
		}
		if locID != uuid.Nil {
			base[keyLocationID] = locID.String()
		}
		if e.Parent != nil {
			base["parentId"] = e.Parent.ID.String()
		}
		if e.EntityType != nil {
			base[keyEntityTypeID] = e.EntityType.ID.String()
			base["entityTypeName"] = e.EntityType.Name
		}
		if e.Manufacturer != "" {
			base[keyManufacturer] = e.Manufacturer
		}
		if e.ModelNumber != "" {
			base["modelNumber"] = e.ModelNumber
		}
		if e.SerialNumber != "" {
			base[keySerialNumber] = e.SerialNumber
		}
	}

	if len(selectFields) > 0 {
		filtered := make(map[string]any, len(selectFields))
		for _, k := range selectFields {
			if v, ok := base[k]; ok {
				filtered[k] = v
			}
		}
		return filtered
	}
	return base
}

func inventoryTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "inventory_export_csv",
			Description: "Export the full inventory CSV including stable entity IDs (HB.id), asset IDs, quantities, tags, location paths, purchase and estimated market values, archived status, and typed custom fields.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"asText": propBool("When true, return raw CSV text instead of a JSON wrapper object"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				hbURL := strings.TrimRight(env.Config.WebURL, "/")
				if hbURL == "" {
					hbURL = strings.TrimRight(originFrom(ctx), "/")
				}
				rows, err := env.Services.Entities.ExportCSV(ctx, sc.GID, hbURL)
				if err != nil {
					return nil, err
				}
				var buf bytes.Buffer
				w := csv.NewWriter(&buf)
				if err := w.WriteAll(rows); err != nil {
					return nil, err
				}
				csvStr := buf.String()
				if asText, _ := getBool(args, "asText"); asText {
					return csvStr, nil
				}
				rowCount := 0
				colCount := 0
				if len(rows) > 0 {
					colCount = len(rows[0])
					rowCount = len(rows) - 1
				}
				return map[string]any{
					"format":      "csv",
					"rowCount":    rowCount,
					"columnCount": colCount,
					"csv":         csvStr,
				}, nil
			},
		},
		{
			Name:        "inventory_query",
			Description: "Query inventory as machine-readable paginated JSON with configurable view/field selection, stable ordering with ID tie-breaker, descendant location/tag filtering, custom field filters, valuation status, and missing-field filters.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"q":                          propStr("Optional text search; use #assetId for exact lookup"),
				"searchMode":                 propEnum("Text matching policy; relevance uses experimental embedding ranking, lexical preserves literal substring matching (current experimental mode defaults to relevance)", "lexical", "relevance"),
				keyIsLocation:                propBool("Filter by locations (true) or items (false); omit for both"),
				"parentIds":                  propStrArray("Filter by location/parent UUIDs", 0),
				"includeDescendantLocations": propBool("Include entities under descendant locations of parentIds (default true)"),
				keyTagIDs:                    propStrArray("Filter by tag UUIDs", 0),
				"includeDescendantTags":      propBool("Include descendant tags of tagIds (default true)"),
				"matchAllTags":               propBool("Require all specified tagIds (AND)"),
				"negateTags":                 propBool("Exclude specified tagIds"),
				"entityTypeIds":              propStrArray("Filter by entity type UUIDs", 0),
				keyIncludeArchived:           propBool("Include archived records (default false)"),
				"archivedOnly":               propBool("Return only archived records"),
				"onlyWithoutPhoto":           propBool("Only entities without a photo"),
				"onlyWithPhoto":              propBool("Only entities with a photo"),
				"updatedAfter":               propStr("RFC3339 or YYYY-MM-DD lower bound on updatedAt (inclusive)"),
				"updatedBefore":              propStr("RFC3339 or YYYY-MM-DD upper bound on updatedAt (inclusive)"),
				"missingFields":              propStrArray("Filter to items missing all listed fields (e.g. photo, estimatedMarketValue, manufacturer, serialNumber, location, tags, or field:<name>)", 0),
				"valuationStatus":            propEnum("Filter by estimatedMarketValue state (note: whole-record value, not per-unit)", "missing", "zero", "present", "stale"),
				"staleBefore":                propStr("YYYY-MM-DD cutoff date for valuationStatus=stale"),
				"maxValuationAgeDays":        propInt("Alternative to staleBefore: number of days before today", intPtr(1), nil),
				"fieldFilters": map[string]any{
					"type": schemaTypeArray,
					keyItems: map[string]any{
						"type": schemaTypeObject,
						schemaKeyProperties: map[string]any{
							"name":     propStr("Custom field name"),
							"op":       propEnum("Operator", "eq", "neq", "contains", "missing", "empty", "present", "gt", "gte", "lt", "lte", "between"),
							"type":     propEnum("Optional type hint", "text", fieldTypeNumber, fieldTypeBoolean, "time"),
							"value":    map[string]any{"description": "Comparison value (preserves leading zeros for strings)"},
							"valueMax": map[string]any{"description": "Upper bound for op=between"},
						},
						"required": []string{"name"},
					},
				},
				"view":           propEnum("Response detail level: summary (default, lightweight) or full", "summary", "full"),
				"selectFields":   propStrArray("Optional whitelist of keys to include per returned record", 0),
				"sortBy":         propEnum("Sort field (id is always used as deterministic tie-breaker)", keyUpdatedAt, "createdAt", "name", "assetId", keyPurchasePrice, keyEstimatedMarketValue, "id", "relevance"),
				"orderDirection": propEnum("Sort direction", "asc", "desc"),
				"page":           propInt("Page number (1-based)", intPtr(1), nil),
				"pageSize":       propInt("Records per page (default 50, max 500)", intPtr(1), intPtr(500)),
				"cursor":         propStr("Optional opaque continuation cursor returned by a previous call"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				fieldFilters, err := parseFieldFilters(args)
				if err != nil {
					return nil, err
				}
				parentIDs, err := parseUUIDSlice(args, "parentIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				tagIDs, err := parseUUIDSlice(args, keyTagIDs)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				etIDs, err := parseUUIDSlice(args, "entityTypeIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				updatedAfter, err := timeArg(args, "updatedAfter", time.Time{})
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				updatedBefore, err := timeArg(args, "updatedBefore", time.Time{})
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				staleBefore, err := timeArg(args, "staleBefore", time.Time{})
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				if staleBefore.IsZero() {
					if days, ok := getInt(args, "maxValuationAgeDays"); ok && days > 0 {
						staleBefore = time.Now().UTC().AddDate(0, 0, -days)
					}
				}

				includeDescLoc := true
				if b, ok := getBool(args, "includeDescendantLocations"); ok {
					includeDescLoc = b
				}
				includeDescTag := true
				if b, ok := getBool(args, "includeDescendantTags"); ok {
					includeDescTag = b
				}
				matchAllTags, _ := getBool(args, "matchAllTags")
				negateTags, _ := getBool(args, "negateTags")
				includeArchived, _ := getBool(args, keyIncludeArchived)
				archivedOnly, _ := getBool(args, "archivedOnly")
				onlyWithoutPhoto, _ := getBool(args, "onlyWithoutPhoto")
				onlyWithPhoto, _ := getBool(args, "onlyWithPhoto")
				isLocPtr := getBoolPtr(args, keyIsLocation)
				searchQ, _ := getString(args, "q")
				searchLower := strings.ToLower(strings.TrimSpace(searchQ))
				searchMode, _ := getString(args, "searchMode")
				relevance := searchMode == "relevance" || (searchMode == "" && env.Repos.Entities.RobustSearchEnabled())
				assetID, assetLookup := repo.AssetID(0), false
				if strings.HasPrefix(searchLower, "#") {
					assetID, assetLookup = repo.ParseAssetID(strings.TrimPrefix(searchLower, "#"))
					assetLookup = assetLookup && !assetID.Nil()
				}
				if assetLookup || searchLower == "" {
					relevance = false
				}
				missingFields := getStringSlice(args, "missingFields")
				valStatus, _ := getString(args, "valuationStatus")
				view, _ := getString(args, "view")
				if view == "" {
					view = "summary"
				}
				selectFields := getStringSlice(args, "selectFields")

				sortBy, _ := getString(args, "sortBy")
				if sortBy == "" {
					sortBy = "name"
					if relevance {
						sortBy = "relevance"
					}
				}
				if sortBy == "relevance" && !relevance {
					if assetLookup {
						sortBy = "name"
					} else {
						return nil, NewStructuredError(errCodeValidation, "relevance sort requires a nonempty relevance query")
					}
				}
				orderDir, _ := getString(args, "orderDirection")
				if orderDir == "" {
					orderDir = "asc"
				}
				desc := orderDir == "desc"

				pageSize := 50
				if ps, ok := getInt(args, "pageSize"); ok && ps > 0 {
					pageSize = min(ps, 500)
				}
				page := 1
				if p, ok := getInt(args, "page"); ok && p > 0 {
					page = p
				}
				offset := (page - 1) * pageSize
				if cur, ok := getString(args, "cursor"); ok && strings.TrimSpace(cur) != "" {
					parsed, err := decodeCursor(cur)
					if err != nil {
						return nil, err
					}
					offset = max(0, parsed.Offset)
					page = (offset / pageSize) + 1
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)

				var expandedTagSet map[uuid.UUID]bool
				var perTagSets []map[uuid.UUID]bool
				if len(tagIDs) > 0 {
					allTags, tErr := env.Repos.Tags.GetAll(ctx, sc.GID)
					if tErr != nil {
						return nil, tErr
					}
					expandedTagSet = descendantTagSet(allTags, tagIDs, includeDescTag)
					if matchAllTags {
						perTagSets = make([]map[uuid.UUID]bool, 0, len(tagIDs))
						for _, reqTag := range tagIDs {
							perTagSets = append(perTagSets, descendantTagSet(allTags, []uuid.UUID{reqTag}, includeDescTag))
						}
					}
				}
				etSet := make(map[uuid.UUID]bool, len(etIDs))
				for _, id := range etIDs {
					etSet[id] = true
				}
				parentSet := make(map[uuid.UUID]bool, len(parentIDs))
				for _, id := range parentIDs {
					parentSet[id] = true
				}

				matched := make([]repo.EntityOut, 0)
				for _, e := range entities {
					if isLocPtr != nil && isLocationEntity(e) != *isLocPtr {
						continue
					}
					if archivedOnly {
						if !e.Archived {
							continue
						}
					} else if !includeArchived && e.Archived {
						continue
					}
					if len(etSet) > 0 && (e.EntityType == nil || !etSet[e.EntityType.ID]) {
						continue
					}
					if len(parentIDs) > 0 {
						hit := false
						switch {
						case includeDescLoc:
							for _, pid := range parentIDs {
								if isUnder(byID, e, pid) {
									hit = true
									break
								}
							}
						case relevance:
							if loc := effectiveLocation(byID, e); loc != nil && parentSet[loc.ID] {
								hit = true
							}
						case e.Parent != nil && parentSet[e.Parent.ID]:
							hit = true
						}
						if !hit {
							continue
						}
					}
					if len(tagIDs) > 0 {
						if matchAllTags {
							allHit := true
							for _, reqSet := range perTagSets {
								if !slices.ContainsFunc(e.Tags, func(t repo.TagSummary) bool { return reqSet[t.ID] }) {
									allHit = false
									break
								}
							}
							if !negateTags && !allHit {
								continue
							}
							if negateTags && allHit {
								continue
							}
						} else {
							anyHit := slices.ContainsFunc(e.Tags, func(t repo.TagSummary) bool { return expandedTagSet[t.ID] })
							if !negateTags && !anyHit {
								continue
							}
							if negateTags && anyHit {
								continue
							}
						}
					}
					if onlyWithoutPhoto && hasPhoto(e) {
						continue
					}
					if onlyWithPhoto && !hasPhoto(e) {
						continue
					}
					if !updatedAfter.IsZero() && e.UpdatedAt.Before(updatedAfter) {
						continue
					}
					if !updatedBefore.IsZero() && e.UpdatedAt.After(updatedBefore) {
						continue
					}
					if len(missingFields) > 0 {
						okMissing := true
						for _, mf := range missingFields {
							if !isMissingField(e, byID, mf) {
								okMissing = false
								break
							}
						}
						if !okMissing {
							continue
						}
					}
					if valStatus != "" {
						st := classifyValuation(e, staleBefore)
						if st != valStatus {
							continue
						}
					}
					if len(fieldFilters) > 0 {
						okFields := true
						for _, ff := range fieldFilters {
							if !matchesFieldFilter(e, ff) {
								okFields = false
								break
							}
						}
						if !okFields {
							continue
						}
					}
					if assetLookup && e.AssetID != assetID {
						continue
					}
					if searchLower != "" && !relevance && !assetLookup {
						haystack := strings.ToLower(strings.Join([]string{
							e.Name, e.Description, e.Notes, e.Manufacturer, e.ModelNumber, e.SerialNumber, e.AssetID.String(),
						}, " "))
						found := strings.Contains(haystack, searchLower)
						if !found {
							for _, f := range e.Fields {
								if strings.Contains(strings.ToLower(fieldAsString(f)), searchLower) {
									found = true
									break
								}
							}
						}
						if !found {
							continue
						}
					}
					matched = append(matched, e)
				}

				rank := map[uuid.UUID]int{}
				if relevance {
					ids := make([]uuid.UUID, 0, len(matched))
					for _, e := range matched {
						ids = append(ids, e.ID)
					}
					ranked, err := env.Repos.Entities.RankInventoryCandidates(ctx, sc.GID, searchQ, ids)
					if err != nil {
						return nil, err
					}
					for j, id := range ranked {
						rank[id] = j
					}
					matched = slices.DeleteFunc(matched, func(e repo.EntityOut) bool { _, ok := rank[e.ID]; return !ok })
				}
				slices.SortFunc(matched, func(a, b repo.EntityOut) int {
					var c int
					switch sortBy {
					case "relevance":
						c = cmp.Compare(rank[a.ID], rank[b.ID])
					case keyUpdatedAt:
						c = a.UpdatedAt.Compare(b.UpdatedAt)
					case "createdAt":
						c = a.CreatedAt.Compare(b.CreatedAt)
					case "assetId":
						c = cmp.Compare(a.AssetID, b.AssetID)
					case keyPurchasePrice:
						c = cmp.Compare(a.PurchasePrice, b.PurchasePrice)
					case keyEstimatedMarketValue:
						av := -1.0
						bv := -1.0
						if a.EstimatedMarketValue != nil {
							av = *a.EstimatedMarketValue
						}
						if b.EstimatedMarketValue != nil {
							bv = *b.EstimatedMarketValue
						}
						c = cmp.Compare(av, bv)
					case "id":
						c = cmp.Compare(a.ID.String(), b.ID.String())
					default:
						c = cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
					}
					if c == 0 {
						c = cmp.Compare(a.ID.String(), b.ID.String())
					}
					if desc {
						return -c
					}
					return c
				})

				total := len(matched)
				start := min(offset, total)
				end := min(start+pageSize, total)
				slice := matched[start:end]

				items := make([]map[string]any, 0, len(slice))
				for _, e := range slice {
					items = append(items, formatEntityView(e, byID, view, selectFields))
				}
				hasMore := end < total
				var nextCursor string
				if hasMore {
					nextCursor = encodeCursor(syncCursor{Offset: end})
				}
				return map[string]any{
					keyItems:             items,
					keyTotal:             total,
					"page":               page,
					"pageSize":           pageSize,
					"hasMore":            hasMore,
					"nextCursor":         nextCursor,
					"valuationSemantics": "whole_record",
				}, nil
			},
		},
		{
			Name:        "inventory_changes",
			Description: "Incremental sync feed ordered by (updatedAt ASC, id ASC). Includes archived records. Because Homebox uses hard deletes, pair with inventory_ids to detect deleted records.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"updatedAfter":     propStr("RFC3339 or YYYY-MM-DD lower bound timestamp"),
				"afterId":          propSafeID("Optional tie-breaker UUID paired with updatedAfter"),
				"cursor":           propStr("Opaque cursor returned by a previous inventory_changes call"),
				"limit":            propInt("Max changes to return (default 100, max 500)", intPtr(1), intPtr(500)),
				keyIncludeArchived: propBool("Include archived records (default true)"),
				"view":             propEnum("Record detail level: summary (default) or full", "summary", "full"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				var afterTime time.Time
				var afterID string
				if cur, ok := getString(args, "cursor"); ok && strings.TrimSpace(cur) != "" {
					parsed, err := decodeCursor(cur)
					if err != nil {
						return nil, err
					}
					if parsed.UpdatedAt != "" {
						afterTime, err = parseFlexibleTime(parsed.UpdatedAt)
						if err != nil {
							return nil, NewStructuredError(errCodeValidation, "invalid cursor updatedAt")
						}
					}
					afterID = parsed.ID
				} else {
					afterTime, err = timeArg(args, "updatedAfter", time.Time{})
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					afterID, _ = getString(args, "afterId")
				}
				limit := 100
				if l, ok := getInt(args, "limit"); ok && l > 0 {
					limit = min(l, 500)
				}
				includeArchived := true
				if b, ok := getBool(args, keyIncludeArchived); ok {
					includeArchived = b
				}
				view, _ := getString(args, "view")
				if view == "" {
					view = "summary"
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)

				filtered := make([]repo.EntityOut, 0, len(entities))
				for _, e := range entities {
					if !includeArchived && e.Archived {
						continue
					}
					if !afterTime.IsZero() {
						et := e.UpdatedAt.UTC()
						at := afterTime.UTC()
						if et.Before(at) {
							continue
						}
						if et.Equal(at) && (afterID == "" || e.ID.String() <= afterID) {
							continue
						}
					}
					filtered = append(filtered, e)
				}
				slices.SortFunc(filtered, func(a, b repo.EntityOut) int {
					if c := a.UpdatedAt.UTC().Compare(b.UpdatedAt.UTC()); c != 0 {
						return c
					}
					return cmp.Compare(a.ID.String(), b.ID.String())
				})

				hasMore := len(filtered) > limit
				if hasMore {
					filtered = filtered[:limit]
				}
				changes := make([]map[string]any, 0, len(filtered))
				for _, e := range filtered {
					changes = append(changes, formatEntityView(e, byID, view, nil))
				}
				var nextCursor string
				var watermark map[string]any
				if len(filtered) > 0 {
					last := filtered[len(filtered)-1]
					wm := syncCursor{
						UpdatedAt: last.UpdatedAt.UTC().Format(time.RFC3339Nano),
						ID:        last.ID.String(),
					}
					watermark = map[string]any{keyUpdatedAt: wm.UpdatedAt, "id": wm.ID}
					if hasMore {
						nextCursor = encodeCursor(wm)
					}
				}
				return map[string]any{
					"changes":         changes,
					keyCount:          len(changes),
					"hasMore":         hasMore,
					"nextCursor":      nextCursor,
					"watermark":       watermark,
					"deletedTracking": "snapshot_diff",
					"note":            "Use inventory_ids to reconcile hard-deleted records.",
				}, nil
			},
		},
		{
			Name:        "inventory_ids",
			Description: "Return a lightweight snapshot of all entity IDs, updatedAt timestamps, archived flags, and isLocation flags in the current group for detecting hard-deleted records.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyIsLocation: propBool("Optional filter for locations (true) or items (false)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				isLocPtr := getBoolPtr(args, keyIsLocation)
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				type idRow struct {
					ID         string `json:"id"`
					UpdatedAt  string `json:"updatedAt"`
					Archived   bool   `json:"archived"`
					IsLocation bool   `json:"isLocation"`
				}
				rows := make([]idRow, 0, len(entities))
				for _, e := range entities {
					if isLocPtr != nil && isLocationEntity(e) != *isLocPtr {
						continue
					}
					rows = append(rows, idRow{
						ID:         e.ID.String(),
						UpdatedAt:  e.UpdatedAt.UTC().Format(time.RFC3339Nano),
						Archived:   e.Archived,
						IsLocation: isLocationEntity(e),
					})
				}
				slices.SortFunc(rows, func(a, b idRow) int {
					return cmp.Compare(a.ID, b.ID)
				})
				return map[string]any{
					keyCount:   len(rows),
					"entities": rows,
				}, nil
			},
		},
	}
}
