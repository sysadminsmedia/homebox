package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// EntityLayout makes a location into a layout: the size of its drawing area and the
// floor plan drawn under what is placed on it. A location has at most one.
type EntityLayout struct {
	ent.Schema
}

func (EntityLayout) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

func (EntityLayout) Fields() []ent.Field {
	return []ent.Field{
		field.Float("width").
			Default(800),
		field.Float("height").
			Default(500),
	}
}

func (EntityLayout) Indexes() []ent.Index {
	return []ent.Index{
		index.Edges("entity").Unique(),
	}
}

func (EntityLayout) Edges() []ent.Edge {
	return []ent.Edge{
		// The location that is the layout. Deleting it deletes the layout.
		edge.To("entity", Entity.Type).
			Unique().
			Required().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		// The SVG floor plan. Deleting the attachment only clears this.
		edge.To("drawing", Attachment.Type).
			Unique().
			Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.From("placements", EntityPlacement.Type).
			Ref("layout"),
	}
}
