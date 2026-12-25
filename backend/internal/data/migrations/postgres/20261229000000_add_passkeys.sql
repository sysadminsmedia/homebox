-- +goose Up
CREATE TABLE IF NOT EXISTS "passkey_credentials" (
    "id"               uuid NOT NULL,
    "created_at"       timestamptz NOT NULL,
    "updated_at"       timestamptz NOT NULL,
    "name"             character varying NOT NULL,
    "credential_id"    bytea NOT NULL,
    "public_key"       bytea NOT NULL,
    "attestation_type" character varying NOT NULL DEFAULT '',
    "transports"       jsonb NULL,
    "aaguid"           bytea NULL,
    "sign_count"       bigint NOT NULL DEFAULT 0,
    "clone_warning"    boolean NOT NULL DEFAULT false,
    "user_present"     boolean NOT NULL DEFAULT false,
    "user_verified"    boolean NOT NULL DEFAULT false,
    "backup_eligible"  boolean NOT NULL DEFAULT false,
    "backup_state"     boolean NOT NULL DEFAULT false,
    "attachment"       character varying NOT NULL DEFAULT '',
    "last_used_at"     timestamptz NULL,
    "user_id"          uuid NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "passkey_credentials_users_passkey_credentials" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS "passkey_credentials_credential_id_key" ON "passkey_credentials" ("credential_id");
CREATE INDEX IF NOT EXISTS "passkeycredential_credential_id" ON "passkey_credentials" ("credential_id");
CREATE INDEX IF NOT EXISTS "passkeycredential_user_id" ON "passkey_credentials" ("user_id");

CREATE TABLE IF NOT EXISTS "passkey_challenges" (
    "id"           uuid NOT NULL,
    "created_at"   timestamptz NOT NULL,
    "updated_at"   timestamptz NOT NULL,
    "token"        bytea NOT NULL,
    "purpose"      character varying NOT NULL,
    "user_id"      uuid NULL,
    "binding_hash" bytea NULL,
    "session_data" bytea NOT NULL,
    "expires_at"   timestamptz NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "passkey_challenges_users_passkey_challenges" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS "passkey_challenges_token_key" ON "passkey_challenges" ("token");
CREATE INDEX IF NOT EXISTS "passkeychallenge_token" ON "passkey_challenges" ("token");
CREATE INDEX IF NOT EXISTS "passkeychallenge_expires_at" ON "passkey_challenges" ("expires_at");
CREATE INDEX IF NOT EXISTS "passkeychallenge_user_id_purpose" ON "passkey_challenges" ("user_id", "purpose");

-- +goose Down
DROP TABLE IF EXISTS "passkey_challenges";
DROP TABLE IF EXISTS "passkey_credentials";
