package tools

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type spendFilter struct {
	start     time.Time
	end       time.Time
	locFilter map[string]bool
	tagFilter map[string]bool
}

func parseSpendFilter(args map[string]any) (spendFilter, error) {
	var f spendFilter
	start, err := timeArg(args, "startDate", time.Time{})
	if err != nil {
		return f, err
	}
	end, err := timeArg(args, "endDate", time.Time{})
	if err != nil {
		return f, err
	}
	f.start = start
	f.end = end
	locIDs, err := parseUUIDSlice(args, "locationIds")
	if err != nil {
		return f, err
	}
	tagIDs, err := parseUUIDSlice(args, keyTagIDs)
	if err != nil {
		return f, err
	}
	f.locFilter = make(map[string]bool, len(locIDs))
	for _, id := range locIDs {
		f.locFilter[id.String()] = true
	}
	f.tagFilter = make(map[string]bool, len(tagIDs))
	for _, id := range tagIDs {
		f.tagFilter[id.String()] = true
	}
	return f, nil
}

// resolveEffectiveLocation delegates to placement.go's effectiveLocation helper.
func resolveEffectiveLocation(ent repo.EntityOut, byID map[uuid.UUID]repo.EntityOut) (uuid.UUID, string) {
	loc := effectiveLocation(byID, ent)
	if loc == nil {
		return uuid.Nil, labelNone
	}
	return loc.ID, loc.Name
}

func matchesSpendFilter(e repo.EntityOut, locID uuid.UUID, f spendFilter) bool {
	if e.EntityType != nil && e.EntityType.IsLocation {
		return false
	}
	if len(f.locFilter) > 0 && (locID == uuid.Nil || !f.locFilter[locID.String()]) {
		return false
	}
	if len(f.tagFilter) > 0 {
		found := false
		for _, t := range e.Tags {
			if f.tagFilter[t.ID.String()] {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	pt := e.PurchaseDate.Time()
	if !f.start.IsZero() && (pt.IsZero() || pt.Before(f.start)) {
		return false
	}
	if !f.end.IsZero() && (pt.IsZero() || pt.After(f.end)) {
		return false
	}
	return true
}

func reportingTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "reporting_bill_of_materials",
			Description: "Generate a CSV bill of materials for the current group.",
			Write:       false,
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				data, err := env.Services.Entities.ExportBillOfMaterialsCSV(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				return string(data), nil
			},
		},
		{
			Name:        "reporting_spend_summary",
			Description: "Summarize purchase spend by vendor, location, tag, and month.",
			Write:       false,
			UI:          &ToolUIMeta{ResourceURI: "ui://homebox/spend-dashboard.html"},
			InputSchema: schemaObj(map[string]any{
				"startDate":   propStr("Optional YYYY-MM-DD start date"),
				"endDate":     propStr("Optional YYYY-MM-DD end date"),
				"locationIds": propStrArray("Optional location UUID filters", 0),
				keyTagIDs:     propStrArray("Optional tag UUID filters", 0),
				"topN":        propInt("Max buckets per category (default 20)", intPtr(1), intPtr(100)),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				topN := 20
				if n, ok := getInt(args, "topN"); ok && n > 0 {
					topN = n
				}
				filter, err := parseSpendFilter(args)
				if err != nil {
					return nil, err
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)

				type bucket struct {
					Key   string  `json:"key"`
					Label string  `json:"label"`
					Total float64 `json:"total"`
					Count int     `json:"count"`
				}
				add := func(m map[string]*bucket, key, label string, amt float64) {
					if b, ok := m[key]; ok {
						b.Total += amt
						b.Count++
						return
					}
					m[key] = &bucket{Key: key, Label: label, Total: amt, Count: 1}
				}
				top := func(m map[string]*bucket) []bucket {
					list := make([]bucket, 0, len(m))
					for _, b := range m {
						b.Total = math.Round(b.Total*100) / 100
						list = append(list, *b)
					}
					sort.Slice(list, func(i, j int) bool { return list[i].Total > list[j].Total })
					if len(list) > topN {
						list = list[:topN]
					}
					return list
				}
				chronologicalMonths := func(m map[string]*bucket) []bucket {
					if len(m) == 0 {
						return []bucket{}
					}
					keys := make([]string, 0, len(m))
					for k := range m {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					first, err1 := time.Parse("2006-01", keys[0])
					last, err2 := time.Parse("2006-01", keys[len(keys)-1])
					if err1 == nil && err2 == nil {
						// Fill empty months when the span is reasonable (<= 120 months).
						months := (last.Year()-first.Year())*12 + int(last.Month()-first.Month()) + 1
						if months > 0 && months <= 120 {
							list := make([]bucket, 0, months)
							for cur := first; !cur.After(last); cur = cur.AddDate(0, 1, 0) {
								mk := cur.Format("2006-01")
								if b, ok := m[mk]; ok {
									cp := *b
									cp.Total = math.Round(cp.Total*100) / 100
									list = append(list, cp)
								} else {
									list = append(list, bucket{Key: mk, Label: mk, Total: 0, Count: 0})
								}
							}
							return list
						}
					}
					list := make([]bucket, 0, len(keys))
					for _, k := range keys {
						cp := *m[k]
						cp.Total = math.Round(cp.Total*100) / 100
						list = append(list, cp)
					}
					return list
				}

				byVendor := map[string]*bucket{}
				byLocation := map[string]*bucket{}
				byTag := map[string]*bucket{}
				byMonth := map[string]*bucket{}
				var total float64
				var matched int

				for _, e := range entities {
					locID, locLabel := resolveEffectiveLocation(e, byID)
					if !matchesSpendFilter(e, locID, filter) {
						continue
					}
					matched++
					amt := e.PurchasePrice
					total += amt

					vendor := e.PurchaseFrom
					if vendor == "" {
						vendor = "(unspecified)"
					}
					add(byVendor, vendor, vendor, amt)

					locKey := labelNone
					if locID != uuid.Nil {
						locKey = locID.String()
					}
					add(byLocation, locKey, locLabel, amt)

					for _, t := range e.Tags {
						add(byTag, t.ID.String(), t.Name, amt)
					}

					pt := e.PurchaseDate.Time()
					if !pt.IsZero() {
						mk := pt.Format("2006-01")
						add(byMonth, mk, mk, amt)
					}
				}

				return map[string]any{
					"scanned":    len(entities),
					"matched":    matched,
					"totalSpend": math.Round(total*100) / 100,
					"byVendor":   top(byVendor),
					"byLocation": top(byLocation),
					"byTag":      top(byTag),
					"byMonth":    chronologicalMonths(byMonth),
				}, nil
			},
		},
		{
			Name:        "reporting_spend_items",
			Description: "List items contributing to a reporting_spend_summary bucket using the exact same filters (MCP App only).",
			Write:       false,
			UI:          &ToolUIMeta{Visibility: []string{"app"}},
			InputSchema: schemaObj(map[string]any{
				"dimension":   propStr("Bucket dimension: location, vendor, tag, or month"),
				"key":         propStr("Bucket key returned by reporting_spend_summary"),
				"startDate":   propStr("Optional YYYY-MM-DD start date"),
				"endDate":     propStr("Optional YYYY-MM-DD end date"),
				"locationIds": propStrArray("Optional location UUID filters", 0),
				keyTagIDs:     propStrArray("Optional tag UUID filters", 0),
				"limit":       propInt("Max items to return (default 25, max 200)", intPtr(1), intPtr(200)),
			}, "dimension", "key"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				dim, _ := getString(args, "dimension")
				key, _ := getString(args, "key")
				limit := 25
				if l, ok := getInt(args, "limit"); ok && l > 0 {
					limit = min(l, 200)
				}
				filter, err := parseSpendFilter(args)
				if err != nil {
					return nil, err
				}

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)

				type drillItem struct {
					ID            string  `json:"id"`
					Name          string  `json:"name"`
					Quantity      float64 `json:"quantity"`
					PurchasePrice float64 `json:"purchasePrice"`
					PurchaseFrom  string  `json:"purchaseFrom,omitempty"`
					LocationName  string  `json:"locationName"`
				}
				matched := make([]drillItem, 0)
				for _, e := range entities {
					locID, locLabel := resolveEffectiveLocation(e, byID)
					if !matchesSpendFilter(e, locID, filter) {
						continue
					}
					hit := false
					switch dim {
					case "location":
						locKey := labelNone
						if locID != uuid.Nil {
							locKey = locID.String()
						}
						hit = locKey == key
					case "vendor":
						vendor := e.PurchaseFrom
						if vendor == "" {
							vendor = "(unspecified)"
						}
						hit = vendor == key
					case "tag":
						for _, t := range e.Tags {
							if t.ID.String() == key {
								hit = true
								break
							}
						}
					case "month":
						pt := e.PurchaseDate.Time()
						hit = !pt.IsZero() && pt.Format("2006-01") == key
					}
					if !hit {
						continue
					}
					matched = append(matched, drillItem{
						ID:            e.ID.String(),
						Name:          e.Name,
						Quantity:      e.Quantity,
						PurchasePrice: e.PurchasePrice,
						PurchaseFrom:  e.PurchaseFrom,
						LocationName:  locLabel,
					})
				}

				sort.Slice(matched, func(i, j int) bool {
					return matched[i].PurchasePrice > matched[j].PurchasePrice
				})
				total := len(matched)
				if len(matched) > limit {
					matched = matched[:limit]
				}
				return map[string]any{
					keyItems: matched,
					keyTotal: total,
				}, nil
			},
		},
		{
			Name:        "reporting_valuation_summary",
			Description: "Aggregate purchase price and estimated market value by location hierarchy, tag hierarchy, and entity type with configurable exclusions and zero-vs-null-vs-stale coverage metrics. Overall totals never double-count items with multiple tags. Note: purchasePrice and estimatedMarketValue represent whole-record values, not per-unit.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"excludeArchived":            propBool("Exclude archived items (default true)"),
				"excludeTagIds":              propStrArray("Exclude items having any of these tag UUIDs (e.g. employer-owned, vehicles)", 0),
				"excludeDescendantTags":      propBool("Expand excludeTagIds to descendant tags (default true)"),
				"excludeLocationIds":         propStrArray("Exclude items in these location UUIDs", 0),
				"excludeDescendantLocations": propBool("Expand excludeLocationIds to descendant locations (default true)"),
				"excludeEntityTypeIds":       propStrArray("Exclude items with these entity type UUIDs", 0),
				"locationIds":                propStrArray("Optional include-only location UUID filters", 0),
				keyTagIDs:                    propStrArray("Optional include-only tag UUID filters", 0),
				"rollupLocations":            propBool("Include ancestor location rollup totals (default true)"),
				"rollupTags":                 propBool("Include ancestor tag rollup totals (default true)"),
				"staleBefore":                propStr("YYYY-MM-DD cutoff date for stale estimatedMarketValueDate"),
				"maxValuationAgeDays":        propInt("Alternative to staleBefore: days before today", intPtr(1), nil),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				excludeArchived := true
				if b, ok := getBool(args, "excludeArchived"); ok {
					excludeArchived = b
				}
				excludeDescTags := true
				if b, ok := getBool(args, "excludeDescendantTags"); ok {
					excludeDescTags = b
				}
				excludeDescLocs := true
				if b, ok := getBool(args, "excludeDescendantLocations"); ok {
					excludeDescLocs = b
				}
				rollupLocs := true
				if b, ok := getBool(args, "rollupLocations"); ok {
					rollupLocs = b
				}
				rollupTags := true
				if b, ok := getBool(args, "rollupTags"); ok {
					rollupTags = b
				}

				exclTagIDs, err := parseUUIDSlice(args, "excludeTagIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				exclLocIDs, err := parseUUIDSlice(args, "excludeLocationIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				exclETIDs, err := parseUUIDSlice(args, "excludeEntityTypeIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				incLocIDs, err := parseUUIDSlice(args, "locationIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				incTagIDs, err := parseUUIDSlice(args, keyTagIDs)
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

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				tags, err := env.Repos.Tags.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)
				tagByID := make(map[uuid.UUID]repo.TagSummary, len(tags))
				for _, t := range tags {
					tagByID[t.ID] = t
				}

				exclTagSet := descendantTagSet(tags, exclTagIDs, excludeDescTags)
				incTagSet := descendantTagSet(tags, incTagIDs, true)
				exclETSet := make(map[uuid.UUID]bool, len(exclETIDs))
				for _, id := range exclETIDs {
					exclETSet[id] = true
				}
				exclLocSet := make(map[uuid.UUID]bool, len(exclLocIDs))
				for _, id := range exclLocIDs {
					exclLocSet[id] = true
				}
				incLocSet := make(map[uuid.UUID]bool, len(incLocIDs))
				for _, id := range incLocIDs {
					incLocSet[id] = true
				}

				type valBucket struct {
					Key              string  `json:"key"`
					Label            string  `json:"label"`
					Path             string  `json:"path,omitempty"`
					ItemCount        int     `json:"itemCount"`
					TotalQuantity    float64 `json:"totalQuantity"`
					PurchaseTotal    float64 `json:"purchaseTotal"`
					MarketValueTotal float64 `json:"marketValueTotal"`
					ValuedCount      int     `json:"valuedCount"`
					ZeroValuedCount  int     `json:"zeroValuedCount"`
					MissingCount     int     `json:"missingCount"`
					StaleCount       int     `json:"staleCount"`
				}
				addTo := func(m map[string]*valBucket, key, label, path string, e repo.EntityOut, valState string) {
					b, ok := m[key]
					if !ok {
						b = &valBucket{Key: key, Label: label, Path: path}
						m[key] = b
					}
					b.ItemCount++
					b.TotalQuantity += e.Quantity
					b.PurchaseTotal += e.PurchasePrice
					if e.EstimatedMarketValue != nil {
						b.MarketValueTotal += *e.EstimatedMarketValue
					}
					switch valState {
					case "missing":
						b.MissingCount++
					case "zero":
						b.ZeroValuedCount++
					case "stale":
						b.StaleCount++
					default:
						b.ValuedCount++
					}
				}
				finalize := func(m map[string]*valBucket) []valBucket {
					list := make([]valBucket, 0, len(m))
					for _, b := range m {
						b.PurchaseTotal = math.Round(b.PurchaseTotal*100) / 100
						b.MarketValueTotal = math.Round(b.MarketValueTotal*100) / 100
						list = append(list, *b)
					}
					sort.Slice(list, func(i, j int) bool {
						if list[i].MarketValueTotal != list[j].MarketValueTotal {
							return list[i].MarketValueTotal > list[j].MarketValueTotal
						}
						return list[i].PurchaseTotal > list[j].PurchaseTotal
					})
					return list
				}

				tagPath := func(t repo.TagSummary) string {
					parts := []string{t.Name}
					seen := map[uuid.UUID]bool{t.ID: true}
					cur := t
					for cur.ParentID != uuid.Nil && !seen[cur.ParentID] {
						parent, ok := tagByID[cur.ParentID]
						if !ok {
							break
						}
						parts = append([]string{parent.Name}, parts...)
						seen[cur.ParentID] = true
						cur = parent
					}
					return strings.Join(parts, " / ")
				}

				totals := &valBucket{Key: keyTotal, Label: "All Matched Items (de-duplicated)"}
				byLocation := map[string]*valBucket{}
				byTag := map[string]*valBucket{}
				byEntityType := map[string]*valBucket{}
				excludedCount := 0

				for _, e := range entities {
					if isLocationEntity(e) {
						continue
					}
					if excludeArchived && e.Archived {
						excludedCount++
						continue
					}
					if len(exclETSet) > 0 && e.EntityType != nil && exclETSet[e.EntityType.ID] {
						excludedCount++
						continue
					}
					loc := effectiveLocation(byID, e)
					if len(exclLocIDs) > 0 {
						hit := false
						if excludeDescLocs {
							for _, lid := range exclLocIDs {
								if isUnder(byID, e, lid) {
									hit = true
									break
								}
							}
						} else if loc != nil && exclLocSet[loc.ID] {
							hit = true
						}
						if hit {
							excludedCount++
							continue
						}
					}
					if len(exclTagSet) > 0 {
						hit := false
						for _, t := range e.Tags {
							if exclTagSet[t.ID] {
								hit = true
								break
							}
						}
						if hit {
							excludedCount++
							continue
						}
					}
					if len(incLocIDs) > 0 {
						hit := false
						for _, lid := range incLocIDs {
							if isUnder(byID, e, lid) || (loc != nil && incLocSet[loc.ID]) {
								hit = true
								break
							}
						}
						if !hit {
							continue
						}
					}
					if len(incTagSet) > 0 {
						hit := false
						for _, t := range e.Tags {
							if incTagSet[t.ID] {
								hit = true
								break
							}
						}
						if !hit {
							continue
						}
					}

					valState := classifyValuation(e, staleBefore)
					// Count each matched item EXACTLY ONCE in overall totals.
					addTo(map[string]*valBucket{keyTotal: totals}, keyTotal, totals.Label, "", e, valState)

					// Entity type bucket
					etKey, etLabel := labelNone, labelNone
					if e.EntityType != nil {
						etKey = e.EntityType.ID.String()
						etLabel = e.EntityType.Name
					}
					addTo(byEntityType, etKey, etLabel, "", e, valState)

					// Location bucket (with optional ancestor rollup, once per ancestor)
					if loc == nil {
						addTo(byLocation, labelNone, labelNone, "", e, valState)
					} else {
						seenLoc := map[uuid.UUID]bool{}
						cur := *loc
						for !seenLoc[cur.ID] {
							seenLoc[cur.ID] = true
							path := buildEntityPathString(byID, cur)
							if path != "" {
								path = path + " / " + cur.Name
							} else {
								path = cur.Name
							}
							addTo(byLocation, cur.ID.String(), cur.Name, path, e, valState)
							if !rollupLocs || cur.Parent == nil {
								break
							}
							parent, ok := byID[cur.Parent.ID]
							if !ok || !isLocationEntity(parent) {
								break
							}
							cur = parent
						}
					}

					// Tag buckets (de-duplicated per tag per item, even when rolling up)
					if len(e.Tags) == 0 {
						addTo(byTag, "(untagged)", "(untagged)", "", e, valState)
					} else {
						seenTag := map[uuid.UUID]bool{}
						for _, ts := range e.Tags {
							cur, ok := tagByID[ts.ID]
							if !ok {
								if !seenTag[ts.ID] {
									seenTag[ts.ID] = true
									addTo(byTag, ts.ID.String(), ts.Name, ts.Name, e, valState)
								}
								continue
							}
							for !seenTag[cur.ID] {
								seenTag[cur.ID] = true
								addTo(byTag, cur.ID.String(), cur.Name, tagPath(cur), e, valState)
								if !rollupTags || cur.ParentID == uuid.Nil {
									break
								}
								parent, pOK := tagByID[cur.ParentID]
								if !pOK {
									break
								}
								cur = parent
							}
						}
					}
				}

				totals.PurchaseTotal = math.Round(totals.PurchaseTotal*100) / 100
				totals.MarketValueTotal = math.Round(totals.MarketValueTotal*100) / 100

				return map[string]any{
					"valuationSemantics": "whole_record",
					"multiTagNote":       "totals counts each matched item exactly once; byTag buckets may overlap when items have multiple tags.",
					"excludedCount":      excludedCount,
					"totals":             totals,
					"byLocation":         finalize(byLocation),
					"byTag":              finalize(byTag),
					"byEntityType":       finalize(byEntityType),
				}, nil
			},
		},
	}
}
