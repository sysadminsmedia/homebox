-- +goose Up
-- Layouts: a location can be a layout (a drawing area with a floor plan), and an
-- entity can be placed on a layout with a box, a turn and an optional picture.
CREATE TABLE IF NOT EXISTS "entity_layouts" (
    "id" uuid NOT NULL,
    "created_at" timestamptz NOT NULL,
    "updated_at" timestamptz NOT NULL,
    "width" double precision NOT NULL DEFAULT 800,
    "height" double precision NOT NULL DEFAULT 500,
    "entity_layout_entity" uuid NOT NULL,
    "entity_layout_drawing" uuid NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "entity_layouts_entities_entity" FOREIGN KEY ("entity_layout_entity") REFERENCES "entities" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
    CONSTRAINT "entity_layouts_attachments_drawing" FOREIGN KEY ("entity_layout_drawing") REFERENCES "attachments" ("id") ON UPDATE NO ACTION ON DELETE SET NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "entitylayout_entity_layout_entity" ON "entity_layouts" ("entity_layout_entity");

CREATE TABLE IF NOT EXISTS "entity_placements" (
    "id" uuid NOT NULL,
    "created_at" timestamptz NOT NULL,
    "updated_at" timestamptz NOT NULL,
    "x" double precision NOT NULL DEFAULT 0,
    "y" double precision NOT NULL DEFAULT 0,
    "w" double precision NOT NULL DEFAULT 0,
    "h" double precision NOT NULL DEFAULT 0,
    "rotate" double precision NOT NULL DEFAULT 0,
    "entity_placement_entity" uuid NOT NULL,
    "entity_placement_layout" uuid NOT NULL,
    "entity_placement_picture" uuid NULL,
    PRIMARY KEY ("id"),
    CONSTRAINT "entity_placements_entities_entity" FOREIGN KEY ("entity_placement_entity") REFERENCES "entities" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
    CONSTRAINT "entity_placements_entity_layouts_layout" FOREIGN KEY ("entity_placement_layout") REFERENCES "entity_layouts" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
    CONSTRAINT "entity_placements_attachments_picture" FOREIGN KEY ("entity_placement_picture") REFERENCES "attachments" ("id") ON UPDATE NO ACTION ON DELETE SET NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS "entityplacement_entity_placement_entity_entity_placement_layout" ON "entity_placements" ("entity_placement_entity", "entity_placement_layout");
CREATE INDEX IF NOT EXISTS "entityplacement_entity_placement_layout" ON "entity_placements" ("entity_placement_layout");

-- +goose Down
DROP INDEX IF EXISTS "entityplacement_entity_placement_layout";
DROP INDEX IF EXISTS "entityplacement_entity_placement_entity_entity_placement_layout";
DROP TABLE IF EXISTS "entity_placements";
DROP INDEX IF EXISTS "entitylayout_entity_layout_entity";
DROP TABLE IF EXISTS "entity_layouts";
