-- +goose Up
-- Per-item usage events. Each row records one "used" action with its timestamp.
CREATE TABLE IF NOT EXISTS "usage_entries" (
    "id"         uuid NOT NULL,
    "created_at" timestamptz NOT NULL,
    "updated_at" timestamptz NOT NULL,
    "used_at"    timestamptz NOT NULL,
    "entity_id"  uuid NOT NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "usage_entries_entities_usage_entries" FOREIGN KEY ("entity_id") REFERENCES "entities" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS "usageentry_entity_id_used_at" ON "usage_entries" ("entity_id", "used_at");

-- +goose Down
DROP TABLE IF EXISTS "usage_entries";
