-- +goose Up
CREATE INDEX IF NOT EXISTS "entityfield_entity_fields" ON "entity_fields" ("entity_fields");

-- +goose Down
DROP INDEX IF EXISTS "entityfield_entity_fields";
