package tools

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/validate"
)

type customFieldView struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Type         string     `json:"type"`
	Value        any        `json:"value"`
	TextValue    string     `json:"textValue,omitempty"`
	NumberValue  int        `json:"numberValue,omitempty"`
	BooleanValue bool       `json:"booleanValue,omitempty"`
	TimeValue    *time.Time `json:"timeValue,omitempty"`
	IsEmpty      bool       `json:"isEmpty"`
}

func toCustomFieldView(f repo.EntityFieldData) customFieldView {
	v := customFieldView{
		ID:           f.ID.String(),
		Name:         f.Name,
		Type:         f.Type,
		TextValue:    f.TextValue,
		NumberValue:  f.NumberValue,
		BooleanValue: f.BooleanValue,
	}
	if f.TimeValue != nil && !f.TimeValue.IsZero() {
		t := f.TimeValue.UTC()
		v.TimeValue = &t
	}
	switch f.Type {
	case "text":
		v.Value = f.TextValue
		v.IsEmpty = strings.TrimSpace(f.TextValue) == ""
	case fieldTypeNumber:
		v.Value = f.NumberValue
		v.IsEmpty = false
	case fieldTypeBoolean:
		v.Value = f.BooleanValue
		v.IsEmpty = false
	case "time":
		if f.TimeValue != nil && !f.TimeValue.IsZero() {
			t := f.TimeValue.UTC()
			v.Value = t.Format(time.RFC3339)
			v.TimeValue = &t
			v.IsEmpty = false
		} else {
			v.Value = nil
			v.IsEmpty = true
		}
	default:
		v.Value = f.TextValue
		v.IsEmpty = strings.TrimSpace(f.TextValue) == ""
	}
	return v
}

func applyFieldValueMap(dst *repo.EntityFieldData, raw map[string]any) error {
	clearVal, _ := getBool(raw, "clear")
	if clearVal {
		dst.TextValue = ""
		dst.NumberValue = 0
		dst.BooleanValue = false
		dst.TimeValue = nil
		return nil
	}
	if _, hasText := raw["textValue"]; hasText {
		if raw["textValue"] == nil {
			dst.TextValue = ""
		} else if s, ok := raw["textValue"].(string); ok {
			// Preserve leading zeros verbatim for barcodes / box codes.
			dst.TextValue = s
		} else {
			return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q textValue must be a string or null", dst.Name))
		}
	}
	if rawNum, hasNum := raw["numberValue"]; hasNum {
		if rawNum == nil {
			dst.NumberValue = 0
		} else if f, ok := getFloat(raw, "numberValue"); ok {
			if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < float64(math.MinInt) || f > float64(math.MaxInt) {
				return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q numberValue must be an exact integer", dst.Name))
			}
			dst.NumberValue = int(f)
		} else {
			return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q numberValue must be an integer or null", dst.Name))
		}
	}
	if _, hasBool := raw["booleanValue"]; hasBool {
		if raw["booleanValue"] == nil {
			dst.BooleanValue = false
		} else if b, ok := getBool(raw, "booleanValue"); ok {
			dst.BooleanValue = b
		} else {
			return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q booleanValue must be a boolean or null", dst.Name))
		}
	}
	if _, hasTime := raw["timeValue"]; hasTime {
		if raw["timeValue"] == nil {
			dst.TimeValue = nil
		} else if s, ok := raw["timeValue"].(string); ok {
			if strings.TrimSpace(s) == "" {
				dst.TimeValue = nil
			} else {
				t, err := parseFlexibleTime(s)
				if err != nil {
					return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q timeValue: %s", dst.Name, err.Error()))
				}
				utc := repo.FieldTime{Time: t.UTC()}
				dst.TimeValue = &utc
			}
		} else {
			return NewStructuredError(errCodeValidation, fmt.Sprintf("field %q timeValue must be an RFC3339/YYYY-MM-DD string or null", dst.Name))
		}
	}
	return nil
}

// applyCustomFieldUpsert merges partial typed custom field updates onto existing
// fields without clobbering unrelated fields.
func applyCustomFieldUpsert(existing []repo.EntityFieldData, ops []map[string]any) ([]repo.EntityFieldData, error) {
	out := slices.Clone(existing)
	for i, op := range ops {
		rawID, hasID := getString(op, "id")
		name, hasName := getString(op, "name")
		name = strings.TrimSpace(name)

		targetIdx := -1
		switch {
		case hasID && rawID != "":
			fid, err := uuid.Parse(rawID)
			if err != nil {
				return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fields[%d].id must be a valid UUID", i))
			}
			for idx := range out {
				if out[idx].ID == fid {
					targetIdx = idx
					break
				}
			}
			if targetIdx < 0 {
				return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("custom field id %s not found on item", fid))
			}
		case hasName && name != "":
			var matches []int
			var matchIDs []string
			for idx := range out {
				if strings.EqualFold(out[idx].Name, name) {
					matches = append(matches, idx)
					matchIDs = append(matchIDs, out[idx].ID.String())
				}
			}
			if len(matches) > 1 {
				return nil, NewStructuredError(
					"ambiguous_match",
					fmt.Sprintf("multiple custom fields named %q exist on this item; specify field id", name),
					map[string]any{"name": name, "candidateIds": matchIDs},
				)
			}
			if len(matches) == 1 {
				targetIdx = matches[0]
			}
		default:
			return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fields[%d] requires id or name", i))
		}

		if targetIdx >= 0 {
			f := out[targetIdx]
			if hasName && name != "" {
				f.Name = name
			}
			if typ, ok := getString(op, "type"); ok && typ != "" {
				f.Type = strings.ToLower(strings.TrimSpace(typ))
			}
			if err := applyFieldValueMap(&f, op); err != nil {
				return nil, err
			}
			out[targetIdx] = f
			continue
		}

		// Create new field.
		if name == "" {
			return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fields[%d].name is required when creating a new field", i))
		}
		typ, _ := getString(op, "type")
		typ = strings.ToLower(strings.TrimSpace(typ))
		if typ == "" {
			typ = "text"
		}
		nf := repo.EntityFieldData{
			Type: typ,
			Name: name,
		}
		if err := applyFieldValueMap(&nf, op); err != nil {
			return nil, err
		}
		out = append(out, nf)
	}
	return out, nil
}

type fieldFilterSpec struct {
	Name     string `json:"name"`
	Op       string `json:"op"`
	Type     string `json:"type"`
	Value    any    `json:"value"`
	ValueMax any    `json:"valueMax"`
}

func parseFieldFilters(args map[string]any) ([]fieldFilterSpec, error) {
	raw, ok := args["fieldFilters"]
	if !ok || raw == nil {
		return nil, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil, NewStructuredError(errCodeValidation, "fieldFilters must be an array")
	}
	out := make([]fieldFilterSpec, 0, len(arr))
	for i, elem := range arr {
		m, ok := elem.(map[string]any)
		if !ok {
			return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fieldFilters[%d] must be an object", i))
		}
		name, _ := getString(m, "name")
		op, _ := getString(m, "op")
		typ, _ := getString(m, "type")
		if strings.TrimSpace(name) == "" {
			return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fieldFilters[%d].name is required", i))
		}
		if op == "" {
			op = "eq"
		}
		out = append(out, fieldFilterSpec{
			Name:     strings.TrimSpace(name),
			Op:       strings.ToLower(strings.TrimSpace(op)),
			Type:     strings.ToLower(strings.TrimSpace(typ)),
			Value:    m["value"],
			ValueMax: m["valueMax"],
		})
	}
	return out, nil
}

func fieldAsString(f repo.EntityFieldData) string {
	switch f.Type {
	case fieldTypeNumber:
		return strconv.Itoa(f.NumberValue)
	case fieldTypeBoolean:
		return strconv.FormatBool(f.BooleanValue)
	case "time":
		if f.TimeValue != nil && !f.TimeValue.IsZero() {
			return f.TimeValue.UTC().Format(time.RFC3339)
		}
		return ""
	default:
		return f.TextValue
	}
}

func fieldAsFloat(f repo.EntityFieldData) (float64, bool) {
	switch f.Type {
	case fieldTypeNumber:
		return float64(f.NumberValue), true
	case "text":
		v, err := strconv.ParseFloat(strings.TrimSpace(f.TextValue), 64)
		return v, err == nil
	default:
		return 0, false
	}
}

func fieldAsTime(f repo.EntityFieldData) (time.Time, bool) {
	if f.Type == "time" && f.TimeValue != nil && !f.TimeValue.IsZero() {
		return f.TimeValue.UTC(), true
	}
	if f.Type == "text" && strings.TrimSpace(f.TextValue) != "" {
		t, err := parseFlexibleTime(strings.TrimSpace(f.TextValue))
		return t.UTC(), err == nil
	}
	return time.Time{}, false
}

func anyAsFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		return f, err == nil
	}
	return 0, false
}

func anyAsTime(v any) (time.Time, bool) {
	s, ok := v.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return time.Time{}, false
	}
	t, err := parseFlexibleTime(strings.TrimSpace(s))
	return t.UTC(), err == nil
}

func fieldEquals(f repo.EntityFieldData, spec fieldFilterSpec) bool {
	switch {
	case f.Type == fieldTypeBoolean || spec.Type == fieldTypeBoolean:
		bv, ok := spec.Value.(bool)
		return ok && f.BooleanValue == bv
	case f.Type == fieldTypeNumber || spec.Type == fieldTypeNumber:
		fv, ok1 := fieldAsFloat(f)
		tv, ok2 := anyAsFloat(spec.Value)
		return ok1 && ok2 && fv == tv
	case f.Type == "time" || spec.Type == "time":
		ft, ok1 := fieldAsTime(f)
		tt, ok2 := anyAsTime(spec.Value)
		return ok1 && ok2 && ft.Equal(tt)
	default:
		// Exact string comparison preserving leading zeros.
		target := fmt.Sprint(spec.Value)
		if spec.Value == nil {
			target = ""
		}
		return fieldAsString(f) == target
	}
}

func matchesFieldFilter(e repo.EntityOut, spec fieldFilterSpec) bool { //nolint:gocyclo // typed operator matrix
	var matching []repo.EntityFieldData
	for _, f := range e.Fields {
		if strings.EqualFold(f.Name, spec.Name) {
			matching = append(matching, f)
		}
	}
	switch spec.Op {
	case "missing":
		return len(matching) == 0
	case "present":
		return len(matching) > 0
	case "empty":
		if len(matching) == 0 {
			return true
		}
		for _, f := range matching {
			if toCustomFieldView(f).IsEmpty {
				return true
			}
		}
		return false
	}

	if len(matching) == 0 {
		return spec.Op == "neq"
	}

	for _, f := range matching {
		switch spec.Op {
		case "eq":
			if fieldEquals(f, spec) {
				return true
			}
		case "neq":
			if !fieldEquals(f, spec) {
				return true
			}
		case "contains":
			needle := strings.ToLower(fmt.Sprint(spec.Value))
			if strings.Contains(strings.ToLower(fieldAsString(f)), needle) {
				return true
			}
		case "gt", "gte", "lt", "lte", "between":
			if spec.Type == "time" || f.Type == "time" {
				ft, ok1 := fieldAsTime(f)
				minT, ok2 := anyAsTime(spec.Value)
				if ok1 && ok2 {
					switch spec.Op {
					case "gt":
						if ft.After(minT) {
							return true
						}
					case "gte":
						if !ft.Before(minT) {
							return true
						}
					case "lt":
						if ft.Before(minT) {
							return true
						}
					case "lte":
						if !ft.After(minT) {
							return true
						}
					case "between":
						maxT, ok3 := anyAsTime(spec.ValueMax)
						if ok3 && !ft.Before(minT) && !ft.After(maxT) {
							return true
						}
					}
				}
			} else {
				fv, ok1 := fieldAsFloat(f)
				minV, ok2 := anyAsFloat(spec.Value)
				if ok1 && ok2 {
					switch spec.Op {
					case "gt":
						if fv > minV {
							return true
						}
					case "gte":
						if fv >= minV {
							return true
						}
					case "lt":
						if fv < minV {
							return true
						}
					case "lte":
						if fv <= minV {
							return true
						}
					case "between":
						maxV, ok3 := anyAsFloat(spec.ValueMax)
						if ok3 && fv >= minV && fv <= maxV {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func customFieldTools(env *Env) []ToolDef { //nolint:gocyclo // declarative tool registration
	fieldOpSchema := map[string]any{
		"type": schemaTypeObject,
		schemaKeyProperties: map[string]any{
			"id":           propSafeID("Existing custom field UUID (optional; required if name is ambiguous)"),
			"name":         propStr("Custom field name (required when creating a new field)"),
			"type":         propEnum("Field type (default text)", "text", fieldTypeNumber, fieldTypeBoolean, "time"),
			"textValue":    propNullableStr("String value (preserves leading zeros); null clears"),
			"numberValue":  propNullableNum("Integer value; null clears"),
			"booleanValue": propNullableBool("Boolean value; null clears"),
			"timeValue":    propNullableStr("RFC3339 or YYYY-MM-DD value; null clears"),
			"clear":        propBool("When true, explicitly clears the field value"),
		},
	}

	return []ToolDef{
		{
			Name:        "items_custom_fields_list",
			Description: "List complete custom field definitions, IDs, types, and values for an item, or aggregate field definitions across the group when itemId is omitted.",
			Write:       false,
			Annotations: &ToolAnnotations{ReadOnly: true, Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:       propSafeID("Optional item UUID; omit to list group-wide field definitions"),
				"includeValues": propBool("When listing group-wide definitions, include distinct sample values (default false)"),
			}),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				if _, hasItem := getString(args, keyItemID); hasItem {
					itemID, err := requireUUID(args, keyItemID)
					if err != nil {
						return nil, NewStructuredError(errCodeValidation, err.Error())
					}
					entOut, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID)
					if err != nil {
						return nil, err
					}
					fields := make([]customFieldView, 0, len(entOut.Fields))
					for _, f := range entOut.Fields {
						fields = append(fields, toCustomFieldView(f))
					}
					return map[string]any{
						keyItemID: itemID.String(),
						keyCount:  len(fields),
						"fields":  fields,
					}, nil
				}

				includeValues, _ := getBool(args, "includeValues")
				entities, err := env.Repos.Entities.GetAll(ctx, sc.GID)
				if err != nil {
					return nil, err
				}
				type defAgg struct {
					Name       string             `json:"name"`
					Types      []string           `json:"types"`
					UsageCount int                `json:"usageCount"`
					ItemCount  int                `json:"itemCount"`
					Values     []string           `json:"values,omitempty"`
					typeSet    map[string]bool    `json:"-"`
					valSet     map[string]bool    `json:"-"`
					itemSet    map[uuid.UUID]bool `json:"-"`
				}
				aggs := map[string]*defAgg{}
				for _, e := range entities {
					for _, f := range e.Fields {
						a, ok := aggs[f.Name]
						if !ok {
							a = &defAgg{
								Name:    f.Name,
								typeSet: map[string]bool{},
								valSet:  map[string]bool{},
								itemSet: map[uuid.UUID]bool{},
							}
							aggs[f.Name] = a
						}
						a.UsageCount++
						a.typeSet[f.Type] = true
						a.itemSet[e.ID] = true
						if includeValues {
							val := fieldAsString(f)
							if val != "" && len(a.valSet) < 50 {
								a.valSet[val] = true
							}
						}
					}
				}
				defs := make([]defAgg, 0, len(aggs))
				for _, a := range aggs {
					a.ItemCount = len(a.itemSet)
					for t := range a.typeSet {
						a.Types = append(a.Types, t)
					}
					sort.Strings(a.Types)
					if includeValues {
						for v := range a.valSet {
							a.Values = append(a.Values, v)
						}
						sort.Strings(a.Values)
					}
					defs = append(defs, *a)
				}
				sort.Slice(defs, func(i, j int) bool { return defs[i].Name < defs[j].Name })
				return map[string]any{
					keyCount:      len(defs),
					"definitions": defs,
				}, nil
			},
		},
		{
			Name:        "items_custom_fields_set",
			Description: "Create or partially update typed custom fields on an item keyed by field ID or unambiguous name, without overwriting unrelated fields. Preserves leading zeros on text values and supports explicit clearing.",
			Write:       true,
			Annotations: &ToolAnnotations{Idempotent: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID: propSafeID("Item or location UUID"),
				"fields": map[string]any{
					"type":   schemaTypeArray,
					keyItems: fieldOpSchema,
				},
				keyIfUpdatedAt: propStr("Optional optimistic concurrency precondition (RFC3339 updatedAt from prior read)"),
			}, keyItemID, "fields"),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID)
				if err != nil {
					return nil, err
				}
				if err := checkIfUpdatedAt(args, existing.UpdatedAt); err != nil {
					return nil, err
				}
				rawArr, ok := args["fields"].([]any)
				if !ok || len(rawArr) == 0 {
					return nil, NewStructuredError(errCodeValidation, "fields must be a non-empty array")
				}
				ops := make([]map[string]any, 0, len(rawArr))
				for i, elem := range rawArr {
					m, ok := elem.(map[string]any)
					if !ok {
						return nil, NewStructuredError(errCodeValidation, fmt.Sprintf("fields[%d] must be an object", i))
					}
					ops = append(ops, m)
				}

				nextFields, err := applyCustomFieldUpsert(existing.Fields, ops)
				if err != nil {
					return nil, err
				}
				upd, err := entityUpdateFrom(existing)
				if err != nil {
					return nil, err
				}
				upd.Fields = nextFields
				if err := validate.Check(upd); err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				saved, err := env.Repos.Entities.UpdateByGroup(ctx, sc.GID, upd)
				if err != nil {
					return nil, err
				}
				views := make([]customFieldView, 0, len(saved.Fields))
				for _, f := range saved.Fields {
					views = append(views, toCustomFieldView(f))
				}
				return map[string]any{
					keyItemID:    saved.ID.String(),
					keyUpdatedAt: saved.UpdatedAt.UTC().Format(time.RFC3339Nano),
					"fields":     views,
				}, nil
			},
		},
		{
			Name:        "items_custom_fields_remove",
			Description: "Explicitly remove individual custom fields from an item by field ID or unambiguous name without modifying unrelated fields.",
			Write:       true,
			Annotations: &ToolAnnotations{Destructive: true},
			InputSchema: schemaObj(map[string]any{
				keyItemID:      propSafeID("Item or location UUID"),
				"fieldIds":     propStrArray("Custom field UUIDs to remove", 0),
				"names":        propStrArray("Unambiguous custom field names to remove", 0),
				keyIfUpdatedAt: propStr("Optional optimistic concurrency precondition (RFC3339 updatedAt from prior read)"),
			}, keyItemID),
			Handler: func(ctx context.Context, args map[string]any) (any, error) {
				sc, err := authContext(ctx)
				if err != nil {
					return nil, err
				}
				itemID, err := requireUUID(args, keyItemID)
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				fieldIDs, err := parseUUIDSlice(args, "fieldIds")
				if err != nil {
					return nil, NewStructuredError(errCodeValidation, err.Error())
				}
				names := getStringSlice(args, "names")
				if len(fieldIDs) == 0 && len(names) == 0 {
					return nil, NewStructuredError(errCodeValidation, "provide at least one entry in fieldIds or names")
				}

				existing, err := env.Repos.Entities.GetOneByGroup(ctx, sc.GID, itemID)
				if err != nil {
					return nil, err
				}
				if err := checkIfUpdatedAt(args, existing.UpdatedAt); err != nil {
					return nil, err
				}

				removeIDs := map[uuid.UUID]bool{}
				for _, fid := range fieldIDs {
					found := false
					for _, f := range existing.Fields {
						if f.ID == fid {
							found = true
							removeIDs[fid] = true
							break
						}
					}
					if !found {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("custom field id %s not found on item", fid))
					}
				}
				for _, n := range names {
					n = strings.TrimSpace(n)
					var matches []repo.EntityFieldData
					for _, f := range existing.Fields {
						if strings.EqualFold(f.Name, n) {
							matches = append(matches, f)
						}
					}
					if len(matches) == 0 {
						return nil, NewStructuredError(errCodeNotFound, fmt.Sprintf("custom field named %q not found on item", n))
					}
					if len(matches) > 1 {
						ids := make([]string, 0, len(matches))
						for _, m := range matches {
							ids = append(ids, m.ID.String())
						}
						return nil, NewStructuredError("ambiguous_match", fmt.Sprintf("multiple custom fields named %q exist on item; use fieldIds", n), map[string]any{"candidateIds": ids})
					}
					removeIDs[matches[0].ID] = true
				}

				kept := make([]repo.EntityFieldData, 0, len(existing.Fields))
				for _, f := range existing.Fields {
					if !removeIDs[f.ID] {
						kept = append(kept, f)
					}
				}
				upd, err := entityUpdateFrom(existing)
				if err != nil {
					return nil, err
				}
				upd.Fields = kept
				saved, err := env.Repos.Entities.UpdateByGroup(ctx, sc.GID, upd)
				if err != nil {
					return nil, err
				}
				removed := make([]string, 0, len(removeIDs))
				for id := range removeIDs {
					removed = append(removed, id.String())
				}
				sort.Strings(removed)
				return map[string]any{
					keyItemID:    saved.ID.String(),
					"removedIds": removed,
					"remaining":  len(saved.Fields),
					keyUpdatedAt: saved.UpdatedAt.UTC().Format(time.RFC3339Nano),
				}, nil
			},
		},
	}
}
