package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// EntityTypeField holds the schema definition for the EntityTypeField entity.
type EntityTypeField struct {
	ent.Schema
}

func (EntityTypeField) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		mixins.DetailsMixin{},
	}
}

// Fields of the EntityTypeField.
func (EntityTypeField) Fields() []ent.Field {
	return []ent.Field{
		field.Enum("type").
			Values("text", "number", "boolean", "time"),
		field.Int("position").
			Default(0),
		field.Bool("required").
			Default(false),
		field.String("default_value").
			MaxLen(500).
			Optional(),
	}
}

// Edges of the EntityTypeField.
func (EntityTypeField) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("entity_type", EntityType.Type).
			Ref("fields").
			Required().
			Unique(),
		// Deleting a definition leaves its values behind as free-form fields
		edge.To("entity_fields", EntityField.Type).
			Annotations(entsql.Annotation{
				OnDelete: entsql.SetNull,
			}),
	}
}
