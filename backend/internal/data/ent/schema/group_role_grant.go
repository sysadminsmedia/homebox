package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// GroupRoleGrant gives every user holding a role (globally) the collection
// permissions of that role inside one collection.
type GroupRoleGrant struct {
	ent.Schema
}

func (GroupRoleGrant) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		GroupMixin{ref: "role_grants", field: "group_id"},
	}
}

func (GroupRoleGrant) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("role_id", uuid.UUID{}),
	}
}

func (GroupRoleGrant) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("group_id", "role_id").Unique(),
	}
}

func (GroupRoleGrant) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("role", Role.Type).
			Ref("group_grants").
			Field("role_id").
			Unique().
			Required(),
	}
}
