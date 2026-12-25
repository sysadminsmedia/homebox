package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// PasskeyChallenge holds an in-flight WebAuthn ceremony challenge. Rows are
// atomically deleted on claim so they are strictly single-use and bounded.
// user_id is NULL for anonymous discoverable login challenges and required for
// registration challenges.
type PasskeyChallenge struct {
	ent.Schema
}

func (PasskeyChallenge) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
	}
}

func (PasskeyChallenge) Fields() []ent.Field {
	return []ent.Field{
		field.Bytes("token").
			Unique().
			Sensitive(),
		field.Enum("purpose").
			Values("register", "login"),
		field.UUID("user_id", uuid.UUID{}).
			Optional().
			Nillable(),
		field.Bytes("binding_hash").
			Optional().
			Nillable().
			Sensitive(),
		field.Bytes("session_data").
			Sensitive(),
		field.Time("expires_at"),
	}
}

func (PasskeyChallenge) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("user", User.Type).
			Ref("passkey_challenges").
			Field("user_id").
			Unique().
			Annotations(entsql.Annotation{
				OnDelete: entsql.Cascade,
			}),
	}
}

func (PasskeyChallenge) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token"),
		index.Fields("expires_at"),
		index.Fields("user_id", "purpose"),
	}
}
