-- +goose Up
-- Workload identity federation. A federated credential is a per-user trust
-- rule (issuer + subject + audience + optional claim conditions). Workloads
-- holding a matching external OIDC token exchange it for a short-lived
-- federated token, stored hashed, that acts as the owning user.
CREATE TABLE IF NOT EXISTS "federated_credentials" (
    "id"               uuid NOT NULL,
    "created_at"       timestamptz NOT NULL,
    "updated_at"       timestamptz NOT NULL,
    "name"             character varying NOT NULL,
    "issuer"           character varying NOT NULL,
    "subject"          character varying NOT NULL,
    "audience"         character varying NOT NULL,
    "claim_conditions" jsonb NULL,
    "last_used_at"     timestamptz NULL,
    "user_id"          uuid NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "federated_credentials_users_federated_credentials" FOREIGN KEY ("user_id") REFERENCES "users" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS "federatedcredential_user_id" ON "federated_credentials" ("user_id");

CREATE TABLE IF NOT EXISTS "federated_tokens" (
    "id"            uuid NOT NULL,
    "created_at"    timestamptz NOT NULL,
    "updated_at"    timestamptz NOT NULL,
    "token"         bytea NOT NULL,
    "expires_at"    timestamptz NOT NULL,
    "credential_id" uuid NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "federated_tokens_federated_credentials_tokens" FOREIGN KEY ("credential_id") REFERENCES "federated_credentials" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS "federated_tokens_token_key" ON "federated_tokens" ("token");
CREATE INDEX IF NOT EXISTS "federatedtoken_token" ON "federated_tokens" ("token");
CREATE INDEX IF NOT EXISTS "federatedtoken_expires_at" ON "federated_tokens" ("expires_at");

-- +goose Down
DROP TABLE IF EXISTS "federated_tokens";
DROP TABLE IF EXISTS "federated_credentials";
