package tools

import (
	"context"
	"math"
	"sort"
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
	if s, ok := getString(args, "startDate"); ok && s != "" {
		if t, err := parseFlexibleTime(s); err == nil {
			f.start = t
		}
	}
	if s, ok := getString(args, "endDate"); ok && s != "" {
		if t, err := parseFlexibleTime(s); err == nil {
			f.end = t
		}
	}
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

// resolveEffectiveLocation resolves an entity's effective location from the
// in-memory GetAll result. GetAll populates the embedded EntitySummary.Location
// (not the outer shadowed EntityOut.Location), so we check EntitySummary.Location
// first, then walk parent pointers to the nearest location ancestor or override.
func resolveEffectiveLocation(ent repo.EntityOut, byID map[uuid.UUID]repo.EntityOut) (uuid.UUID, string) {
	summaryLoc := func(e repo.EntityOut) *repo.EntitySummary {
		if e.Location != nil {
			return e.Location
		}
		return e.EntitySummary.Location
	}
	if loc := summaryLoc(ent); loc != nil {
		return loc.ID, loc.Name
	}
	if ent.LocationID != nil {
		if loc, ok := byID[*ent.LocationID]; ok {
			return loc.ID, loc.Name
		}
	}
	seen := map[uuid.UUID]bool{ent.ID: true}
	cur := ent
	for cur.Parent != nil {
		pid := cur.Parent.ID
		if seen[pid] {
			break
		}
		seen[pid] = true
		parent, ok := byID[pid]
		if !ok {
			break
		}
		if parent.EntityType != nil && parent.EntityType.IsLocation {
			return parent.ID, parent.Name
		}
		if loc := summaryLoc(parent); loc != nil {
			return loc.ID, loc.Name
		}
		if parent.LocationID != nil {
			if loc, ok := byID[*parent.LocationID]; ok {
				return loc.ID, loc.Name
			}
		}
		cur = parent
	}
	return uuid.Nil, "(none)"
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

func indexEntitiesByID(entities []repo.EntityOut) map[uuid.UUID]repo.EntityOut {
	byID := make(map[uuid.UUID]repo.EntityOut, len(entities))
	for _, ent := range entities {
		byID[ent.ID] = ent
	}
	return byID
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
				byID := indexEntitiesByID(entities)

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

					locKey := "(none)"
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
				byID := indexEntitiesByID(entities)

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
						locKey := "(none)"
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
					"items": matched,
					"total": total,
				}, nil
			},
		},
	}
}

// Keep unused import check clean if repo types change.
var _ = repo.EntityOut{}
