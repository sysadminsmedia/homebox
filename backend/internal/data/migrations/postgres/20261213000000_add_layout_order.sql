-- +goose Up
-- Where an entity sits among its siblings on a layout (shelves in a rack, bins on a shelf).
alter table entities
    add column if not exists layout_order bigint default 0 not null;

-- +goose Down
alter table entities
    drop column if exists layout_order;
