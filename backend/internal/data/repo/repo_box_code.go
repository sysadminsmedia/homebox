package repo

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/entityfield"
)

// boxCodeFieldNames are the custom field names read as an entity's box code,
// compared ignoring case. internal/mcp/tools treats the same names as one.
var boxCodeFieldNames = []string{"box code", "box_code", "boxcode"}

// boxCodeFields loads only the custom fields that can hold a box code.
func boxCodeFields(q *ent.EntityFieldQuery) {
	q.Where(entityfield.Or(
		entityfield.NameEqualFold(boxCodeFieldNames[0]),
		entityfield.NameEqualFold(boxCodeFieldNames[1]),
		entityfield.NameEqualFold(boxCodeFieldNames[2]),
	)).Order(ent.Asc(entityfield.FieldName), ent.Asc(entityfield.FieldCreatedAt))
}

// managedBoxCodeField is the name the web app writes box codes under. It wins
// over the other spellings.
const managedBoxCodeField = "Box Code"

// boxCode returns the first non-empty box code among fields.
func boxCode(fields []*ent.EntityField) string {
	for _, f := range fields {
		if f.Name == managedBoxCodeField {
			if value := boxCodeText(f); value != "" {
				return value
			}
		}
	}
	for _, f := range fields {
		if slices.Contains(boxCodeFieldNames, strings.ToLower(f.Name)) {
			if value := boxCodeText(f); value != "" {
				return value
			}
		}
	}
	return ""
}

func boxCodeText(f *ent.EntityField) string {
	switch f.Type {
	case entityfield.TypeText:
		return f.TextValue
	case entityfield.TypeNumber:
		return strconv.Itoa(f.NumberValue)
	case entityfield.TypeBoolean, entityfield.TypeTime:
		// Not a code.
	}
	return ""
}
