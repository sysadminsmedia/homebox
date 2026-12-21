-- +goose Up
-- Layouts: a location can be a layout (a drawing area with a floor plan), and an
-- entity can be placed on a layout with a box, a turn and an optional picture.
create table if not exists entity_layouts
(
    id                 uuid               not null
        primary key,
    created_at         datetime           not null,
    updated_at         datetime           not null,
    width              real default 800   not null,
    height             real default 500   not null,
    entity_layout_entity  uuid               not null
        constraint entity_layouts_entities_entity
            references entities
            on delete cascade,
    entity_layout_drawing uuid
        constraint entity_layouts_attachments_drawing
            references attachments
            on delete set null
);

create unique index if not exists entitylayout_entity_layout_entity
    on entity_layouts (entity_layout_entity);

create table if not exists entity_placements
(
    id                       uuid             not null
        primary key,
    created_at               datetime         not null,
    updated_at               datetime         not null,
    x                        real default 0   not null,
    y                        real default 0   not null,
    w                        real default 0   not null,
    h                        real default 0   not null,
    rotate                   real default 0   not null,
    entity_placement_entity  uuid             not null
        constraint entity_placements_entities_entity
            references entities
            on delete cascade,
    entity_placement_layout     uuid             not null
        constraint entity_placements_entity_layouts_layout
            references entity_layouts
            on delete cascade,
    entity_placement_picture uuid
        constraint entity_placements_attachments_picture
            references attachments
            on delete set null
);

create unique index if not exists entityplacement_entity_placement_entity_entity_placement_layout
    on entity_placements (entity_placement_entity, entity_placement_layout);

create index if not exists entityplacement_entity_placement_layout
    on entity_placements (entity_placement_layout);

-- +goose Down
drop index if exists entityplacement_entity_placement_layout;
drop index if exists entityplacement_entity_placement_entity_entity_placement_layout;
drop table if exists entity_placements;
drop index if exists entitylayout_entity_layout_entity;
drop table if exists entity_layouts;
