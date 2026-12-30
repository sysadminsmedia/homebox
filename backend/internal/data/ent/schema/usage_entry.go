package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// UsageEntry records a single usage event for an entity, for example using a
// charger to charge a phone.
type UsageEntry struct {
	ent.Schema
}

func (UsageEntry) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

func (UsageEntry) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("entity_id", uuid.UUID{}),
		field.Time("used_at").
			Default(time.Now),
	}
}

func (UsageEntry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("entity_id", "used_at"),
	}
}

func (UsageEntry) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("entity", Entity.Type).
			Field("entity_id").
			Ref("usage_entries").
			Required().
			Unique(),
	}
}
