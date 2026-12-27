package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// EntityType holds the schema definition for the EntityType entity.
type EntityType struct {
	ent.Schema
}

func (EntityType) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		mixins.DetailsMixin{},
		GroupMixin{ref: "entity_types"},
	}
}

// Fields of the EntityType.
func (EntityType) Fields() []ent.Field {
	return []ent.Field{
		field.Bool("can_contain").
			Default(true),
		field.Bool("needs_parent").
			Default(false),
		field.Bool("has_quantity").
			Default(true),
		field.Bool("has_identification").
			Default(true),
		field.Bool("has_purchase").
			Default(true),
		field.Bool("has_warranty").
			Default(true),
		field.Bool("has_sold").
			Default(true),
		field.Bool("has_maintenance").
			Default(true),
		// Place in the Create menu, null when it isn't in the menu
		field.Int("menu_position").
			Optional().
			Nillable(),
		field.String("icon").
			MaxLen(255).
			Optional(),
		field.String("color").
			MaxLen(255).
			Optional(),
	}
}

// Edges of the EntityType.
func (EntityType) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("entities", Entity.Type).
			Annotations(entsql.Annotation{
				OnDelete: entsql.Restrict,
			}),
		edge.To("default_template", EntityTemplate.Type).
			Unique(),
		edge.To("fields", EntityTypeField.Type).
			Annotations(entsql.Annotation{
				OnDelete: entsql.Cascade,
			}),
	}
}
