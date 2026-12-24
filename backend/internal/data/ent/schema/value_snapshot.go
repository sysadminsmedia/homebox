package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// ValueSnapshot is one point in a collection's valuation history.
type ValueSnapshot struct {
	ent.Schema
}

func (ValueSnapshot) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		GroupMixin{ref: "value_snapshots", field: "group_id"},
	}
}

func (ValueSnapshot) Fields() []ent.Field {
	return []ent.Field{
		// A calendar day, YYYY-MM-DD. A string so it has no time zone.
		field.String("date").
			MaxLen(10).
			NotEmpty(),
		field.Float("total"),
		field.Float("household").
			Optional().
			Nillable(),
		field.Int("item_count"),
		// Automatic points are kept up to date by the daily task; imported
		// ones are never touched by it.
		field.Bool("automatic").
			Default(false),
	}
}

func (ValueSnapshot) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "date").Unique(),
	}
}
