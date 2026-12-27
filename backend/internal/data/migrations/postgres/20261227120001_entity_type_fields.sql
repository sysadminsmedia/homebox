-- +goose Up
CREATE TABLE entity_type_fields (
    id                 uuid NOT NULL PRIMARY KEY,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    name               varchar(255) NOT NULL,
    description        varchar(1000) NULL,
    type               varchar(255) NOT NULL,
    position           bigint NOT NULL DEFAULT 0,
    required           boolean NOT NULL DEFAULT false,
    default_value      varchar(500) NULL,
    entity_type_fields uuid NOT NULL
        CONSTRAINT entity_type_fields_entity_types_fields REFERENCES entity_types (id) ON DELETE CASCADE
);
CREATE INDEX entitytypefield_entity_type_fields ON entity_type_fields (entity_type_fields);

ALTER TABLE entity_fields ADD COLUMN entity_type_field_entity_fields uuid NULL
    CONSTRAINT entity_fields_entity_type_fields_entity_fields REFERENCES entity_type_fields (id) ON DELETE SET NULL;
CREATE INDEX entityfield_entity_type_field_entity_fields ON entity_fields (entity_type_field_entity_fields);

ALTER TABLE entity_fields ALTER COLUMN number_value TYPE double precision;

-- +goose Down
ALTER TABLE entity_fields ALTER COLUMN number_value TYPE bigint;
DROP INDEX entityfield_entity_type_field_entity_fields;
ALTER TABLE entity_fields DROP COLUMN entity_type_field_entity_fields;
DROP TABLE entity_type_fields;
