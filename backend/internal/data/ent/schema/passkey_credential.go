package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/sysadminsmedia/homebox/backend/internal/data/ent/schema/mixins"
)

// PasskeyCredential holds a registered WebAuthn / passkey public-key credential
// belonging to a user.
type PasskeyCredential struct {
	ent.Schema
}

func (PasskeyCredential) Mixin() []ent.Mixin {
	return []ent.Mixin{
		mixins.BaseMixin{},
		UserMixin{
			ref:   "passkey_credentials",
			field: "user_id",
		},
	}
}

func (PasskeyCredential) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			MaxLen(255).
			NotEmpty(),
		field.Bytes("credential_id").
			Unique().
			Sensitive(),
		field.Bytes("public_key").
			Sensitive(),
		field.String("attestation_type").
			MaxLen(64).
			Default(""),
		field.JSON("transports", []string{}).
			Optional(),
		field.Bytes("aaguid").
			Optional(),
		field.Uint32("sign_count").
			Default(0).
			SchemaType(map[string]string{
				dialect.Postgres: "bigint",
			}),
		field.Bool("clone_warning").
			Default(false),
		field.Bool("user_present").
			Default(false),
		field.Bool("user_verified").
			Default(false),
		field.Bool("backup_eligible").
			Default(false),
		field.Bool("backup_state").
			Default(false),
		field.String("attachment").
			MaxLen(32).
			Default(""),
		field.Time("last_used_at").
			Optional().
			Nillable(),
	}
}

func (PasskeyCredential) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("credential_id"),
		index.Fields("user_id"),
	}
}
