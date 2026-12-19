-- +goose Up
-- Optional third-party codes (QR codes, barcodes, asset tags) on entities.
--
-- groups.external_codes_enabled is an opt-in switch for the UI; it defaults to
-- off, so upgrading changes nothing on screen.
--
-- entities.external_code stays NULL when unset. The unique index is scoped to
-- the group; NULLs are distinct in PostgreSQL unique indexes, so any number of
-- entities can be without a code.
ALTER TABLE "groups" ADD COLUMN "external_codes_enabled" boolean NOT NULL DEFAULT false;
ALTER TABLE "entities" ADD COLUMN "external_code" character varying NULL;

CREATE UNIQUE INDEX IF NOT EXISTS "entity_external_code_group_entities"
    ON "entities" ("external_code", "group_entities");

-- +goose Down
DROP INDEX IF EXISTS "entity_external_code_group_entities";
ALTER TABLE "entities" DROP COLUMN IF EXISTS "external_code";
ALTER TABLE "groups" DROP COLUMN IF EXISTS "external_codes_enabled";
