package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// Role is an instance-wide set of permissions. A role is assigned to users
// globally (user_roles), used as a membership role inside a collection
// (user_groups.role_id) and can be granted access to a collection
// (group_role_grants). See the permissions package for the catalogue.
type Role struct {
	ent.Schema
}

func (Role) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

// Fields of the Role.
func (Role) Fields() []ent.Field {
	return []ent.Field{
		// key identifies built-in roles (admin, manager, user, viewer) so they
		// survive renames. Custom roles have no key.
		field.String("key").
			MaxLen(50).
			Optional().
			Nillable().
			Unique(),
		field.String("name").
			MaxLen(100).
			NotEmpty().
			Unique(),
		field.String("description").
			MaxLen(1000).
			Optional(),
		field.JSON("permissions", []string{}).
			Default([]string{}),
		field.Bool("is_system").
			Default(false),
	}
}

// Edges of the Role.
func (Role) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("users", User.Type).
			Ref("roles"),
		edge.To("group_grants", GroupRoleGrant.Type).
			Annotations(entsql.Annotation{OnDelete: entsql.Cascade}),
		edge.To("invitations", GroupInvitationToken.Type).
			Annotations(entsql.Annotation{OnDelete: entsql.SetNull}),
	}
}
