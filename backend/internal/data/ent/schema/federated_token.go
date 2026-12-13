package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// FederatedToken is a short-lived access token issued by exchanging an
// external workload token against a FederatedCredential. Only the peppered
// hash is stored. Deleting the credential deletes its tokens, which revokes
// them immediately.
type FederatedToken struct {
	ent.Schema
}

func (FederatedToken) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

func (FederatedToken) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("credential_id", uuid.UUID{}),
		field.Bytes("token").
			Unique().
			Sensitive(),
		field.Time("expires_at"),
	}
}

func (FederatedToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("credential", FederatedCredential.Type).
			Ref("tokens").
			Field("credential_id").
			Unique().
			Required(),
	}
}

func (FederatedToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token"),
		index.Fields("expires_at"),
	}
}
