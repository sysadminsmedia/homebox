package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// EntityPlacement is where one entity sits on one layout: a box in layout units, a
// turn in degrees, and optionally the picture it is drawn as.
type EntityPlacement struct {
	ent.Schema
}

func (EntityPlacement) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

func (EntityPlacement) Fields() []ent.Field {
	return []ent.Field{
		field.Float("x").
			Default(0),
		field.Float("y").
			Default(0),
		field.Float("w").
			Default(0),
		field.Float("h").
			Default(0),
		field.Float("rotate").
			Default(0),
	}
}

func (EntityPlacement) Indexes() []ent.Index {
	return []ent.Index{
		index.Edges("entity", "layout").Unique(),
		index.Edges("layout"),
	}
}

func (EntityPlacement) Edges() []ent.Edge {
	return []ent.Edge{
		// The entity that is placed. Deleting it removes its placements.
		edge.To("entity", Entity.Type).
			Unique().
			Required().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("layout", EntityLayout.Type).
			Unique().
			Required().
			Annotations(entsql.OnDelete(entsql.Cascade)),
		// The picture the entity is drawn as. Deleting the attachment only clears this.
		edge.To("picture", Attachment.Type).
			Unique().
			Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}
