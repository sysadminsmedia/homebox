package tools

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func isBarcodeFieldName(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "barcode", "upc", "ean", "gtin", "isbn", "sku", "box code", "box_code", "boxcode", "asset code", "asset_code":
		return true
	}
	return strings.Contains(n, "barcode") || strings.Contains(n, "upc") || strings.Contains(n, "ean")
}

func identityTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	return []ToolDef{
		{
			Name:        "entities_resolve",
			Description: "Resolve items or locations by UUID, asset ID, scanned barcode (exact match preserving leading zeros), or exact name. Explicitly distinguishes exact, ambiguous, and not_found results.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"identifier":    propStr("UUID, asset ID (e.g. '000-001'), scanned barcode, or exact name"),
				"kind":          propEnum("Lookup mode (default auto)", "auto", "uuid", "assetId", "barcode", "exactName"),
				"caseSensitive": propBool("Case-sensitive match for exactName/barcode (default false for name, true for barcode)"),
				keyIsLocation:   propBool("Optional filter to restrict matches to locations (true) or items (false)"),
			}, "identifier"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				raw, _ := getString(args, "identifier")
				raw = strings.TrimSpace(raw)
				if raw == "" {
					return nil, NewStructuredError(errCodeValidation, "identifier is required")
				}
				kind, _ := getString(args, "kind")
				if kind == "" {
					kind = "auto"
				}
				isLocPtr := getBoolPtr(args, keyIsLocation)

				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				byID := indexEntities(entities)

				matchFilter := func(e repo.EntityOut) bool {
					return isLocPtr == nil || isLocationEntity(e) == *isLocPtr
				}

				candidates := make([]repo.EntityOut, 0)
				matchedBy := ""

				addUnique := func(e repo.EntityOut) {
					if !matchFilter(e) {
						return
					}
					if !slices.ContainsFunc(candidates, func(x repo.EntityOut) bool { return x.ID == e.ID }) {
						candidates = append(candidates, e)
					}
				}

				if kind == "uuid" || kind == "auto" {
					if id, pErr := uuid.Parse(raw); pErr == nil {
						if e, ok := byID[id]; ok {
							addUnique(e)
							matchedBy = "uuid"
						}
					}
				}

				if len(candidates) == 0 && (kind == "assetId" || kind == "auto") {
					if aid, ok := repo.ParseAssetID(raw); ok && aid > 0 {
						for _, e := range entities {
							if e.AssetID == aid {
								addUnique(e)
							}
						}
						if len(candidates) > 0 {
							matchedBy = "assetId"
						}
					}
				}

				if len(candidates) == 0 && (kind == "barcode" || kind == "auto") {
					cs := true
					if b, ok := getBool(args, "caseSensitive"); ok {
						cs = b
					}
					eq := func(a, b string) bool {
						if cs {
							return a == b
						}
						return strings.EqualFold(a, b)
					}
					for _, e := range entities {
						if eq(e.SerialNumber, raw) || eq(e.ModelNumber, raw) || eq(e.ImportRef, raw) {
							addUnique(e)
							continue
						}
						for _, f := range e.Fields {
							if isBarcodeFieldName(f.Name) && eq(fieldAsString(f), raw) {
								addUnique(e)
								break
							}
						}
					}
					if len(candidates) > 0 {
						matchedBy = "barcode"
					}
				}

				if len(candidates) == 0 && (kind == "exactName" || kind == "auto") {
					cs := false
					if b, ok := getBool(args, "caseSensitive"); ok {
						cs = b
					}
					for _, e := range entities {
						if (cs && e.Name == raw) || (!cs && strings.EqualFold(e.Name, raw)) {
							addUnique(e)
						}
					}
					if len(candidates) > 0 {
						matchedBy = "exactName"
					}
				}

				views := make([]map[string]any, 0, len(candidates))
				for _, e := range candidates {
					views = append(views, formatEntityView(e, byID, "summary", nil))
				}

				switch len(views) {
				case 0:
					return map[string]any{
						"status":     errCodeNotFound,
						"identifier": raw,
						"candidates": []any{},
					}, nil
				case 1:
					return map[string]any{
						"status":     "exact",
						"identifier": raw,
						"matchedBy":  matchedBy,
						"match":      views[0],
						"candidates": views,
					}, nil
				default:
					return map[string]any{
						"status":     "ambiguous",
						"identifier": raw,
						"matchedBy":  matchedBy,
						keyCount:     len(views),
						"candidates": views,
					}, nil
				}
			},
		},
		{
			Name:        "tags_tree",
			Description: "Return the full hierarchical tag tree with IDs, parent IDs, canonical paths, and direct/subtree item counts.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyIncludeArchived: propBool("Include archived items in counts (default false)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				includeArchived, _ := getBool(args, keyIncludeArchived)
				tags, err := env.Repos.Tags.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}

				directItems := map[uuid.UUID]map[uuid.UUID]bool{}
				for _, e := range entities {
					if isLocationEntity(e) || (!includeArchived && e.Archived) {
						continue
					}
					for _, t := range e.Tags {
						if directItems[t.ID] == nil {
							directItems[t.ID] = map[uuid.UUID]bool{}
						}
						directItems[t.ID][e.ID] = true
					}
				}

				type tagNode struct {
					ID           string     `json:"id"`
					ParentID     string     `json:"parentId,omitempty"`
					Name         string     `json:"name"`
					Description  string     `json:"description,omitempty"`
					Color        string     `json:"color,omitempty"`
					Icon         string     `json:"icon,omitempty"`
					Path         string     `json:"path"`
					DirectCount  int        `json:"directCount"`
					SubtreeCount int        `json:"subtreeCount"`
					Children     []*tagNode `json:"children"`
				}

				childrenByParent := map[uuid.UUID][]repo.TagSummary{}
				var roots []repo.TagSummary
				byID := map[uuid.UUID]repo.TagSummary{}
				for _, t := range tags {
					byID[t.ID] = t
				}
				for _, t := range tags {
					if t.ParentID == uuid.Nil {
						roots = append(roots, t)
					} else if _, ok := byID[t.ParentID]; ok {
						childrenByParent[t.ParentID] = append(childrenByParent[t.ParentID], t)
					} else {
						roots = append(roots, t)
					}
				}

				sortTags := func(list []repo.TagSummary) {
					slices.SortFunc(list, func(a, b repo.TagSummary) int {
						return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
					})
				}

				var build func(t repo.TagSummary, prefix string, seen map[uuid.UUID]bool) (*tagNode, map[uuid.UUID]bool)
				build = func(t repo.TagSummary, prefix string, seen map[uuid.UUID]bool) (*tagNode, map[uuid.UUID]bool) {
					p := t.Name
					if prefix != "" {
						p = prefix + " / " + t.Name
					}
					itemSet := map[uuid.UUID]bool{}
					for eid := range directItems[t.ID] {
						itemSet[eid] = true
					}
					node := &tagNode{
						ID:          t.ID.String(),
						Name:        t.Name,
						Description: t.Description,
						Color:       t.Color,
						Icon:        t.Icon,
						Path:        p,
						DirectCount: len(directItems[t.ID]),
						Children:    []*tagNode{},
					}
					if t.ParentID != uuid.Nil {
						node.ParentID = t.ParentID.String()
					}
					if !seen[t.ID] {
						seen[t.ID] = true
						kids := childrenByParent[t.ID]
						sortTags(kids)
						for _, ch := range kids {
							childNode, childItems := build(ch, p, seen)
							node.Children = append(node.Children, childNode)
							for eid := range childItems {
								itemSet[eid] = true
							}
						}
					}
					node.SubtreeCount = len(itemSet)
					return node, itemSet
				}

				sortTags(roots)
				tree := make([]*tagNode, 0, len(roots))
				for _, r := range roots {
					node, _ := build(r, "", map[uuid.UUID]bool{})
					tree = append(tree, node)
				}
				return map[string]any{
					keyCount: len(tags),
					"tree":   tree,
				}, nil
			},
		},
		{
			Name:        "entity_templates_list",
			Description: "List all entity templates (default values and custom field definitions) in the current group.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(nil),
			Handler: func(ctx context.Context, _ map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				return env.Repos.EntityTemplates.GetAll(ctx, sc.GID)
			},
		},
		{
			Name:        "entity_templates_get",
			Description: "Get a single entity template by UUID.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				"id": propSafeID("Template UUID"),
			}, "id"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				id, err := requireUUID(args, "id")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				return env.Repos.EntityTemplates.GetOne(ctx, sc.GID, id)
			},
		},
	}
}
