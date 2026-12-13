package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// FederatedCredential is a workload identity federation trust rule. It lets a
// workload that holds a token from an external OIDC issuer (a CI job, a
// Kubernetes service account, another identity provider) exchange that token
// for a short-lived Homebox token acting as the owning user, without anyone
// handling a long-lived secret. A token matches only when its issuer,
// subject, and audience equal the rule's values and every claim condition
// holds.
type FederatedCredential struct {
	ent.Schema
}

func (FederatedCredential) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		UserMixin{
			ref:   "federated_credentials",
			field: "user_id",
		},
	}
}

func (FederatedCredential) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			MaxLen(255).
			NotEmpty(),
		field.String("issuer").
			MaxLen(2048).
			NotEmpty(),
		field.String("subject").
			MaxLen(1024).
			NotEmpty(),
		field.String("audience").
			MaxLen(1024).
			NotEmpty(),
		field.JSON("claim_conditions", map[string]string{}).
			Optional(),
		field.Time("last_used_at").
			Optional().
			Nillable(),
	}
}

func (FederatedCredential) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("tokens", FederatedToken.Type).
			Annotations(entsql.Annotation{
				OnDelete: entsql.Cascade,
			}),
	}
}

func (FederatedCredential) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id"),
	}
}
