-- +goose Up
ALTER TABLE entity_types ADD COLUMN can_contain boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN needs_parent boolean NOT NULL DEFAULT false;
ALTER TABLE entity_types ADD COLUMN has_quantity boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN has_identification boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN has_purchase boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN has_warranty boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN has_sold boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN has_maintenance boolean NOT NULL DEFAULT true;
ALTER TABLE entity_types ADD COLUMN menu_position integer;

UPDATE entity_types
SET needs_parent = true
WHERE is_location = false;

-- Locations have none of the item sections
UPDATE entity_types
SET has_quantity = false,
    has_identification = false,
    has_purchase = false,
    has_warranty = false,
    has_sold = false,
    has_maintenance = false
WHERE is_location = true;

-- The Create menu starts with the oldest item and location type of each group
UPDATE entity_types
SET menu_position = CASE WHEN is_location THEN 1 ELSE 0 END
WHERE id = (
    SELECT t.id
    FROM entity_types t
    WHERE t.group_entity_types = entity_types.group_entity_types
      AND t.is_location = entity_types.is_location
    ORDER BY t.created_at, t.id
    LIMIT 1
);

ALTER TABLE entity_types DROP COLUMN is_location;

-- +goose Down
ALTER TABLE entity_types ADD COLUMN is_location boolean NOT NULL DEFAULT false;

UPDATE entity_types
SET is_location = true
WHERE can_contain = true AND needs_parent = false AND has_quantity = false;

ALTER TABLE entity_types DROP COLUMN menu_position;
ALTER TABLE entity_types DROP COLUMN has_maintenance;
ALTER TABLE entity_types DROP COLUMN has_sold;
ALTER TABLE entity_types DROP COLUMN has_warranty;
ALTER TABLE entity_types DROP COLUMN has_purchase;
ALTER TABLE entity_types DROP COLUMN has_identification;
ALTER TABLE entity_types DROP COLUMN has_quantity;
ALTER TABLE entity_types DROP COLUMN needs_parent;
ALTER TABLE entity_types DROP COLUMN can_contain;
