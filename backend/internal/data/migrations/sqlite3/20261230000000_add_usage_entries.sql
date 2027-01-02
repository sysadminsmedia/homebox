-- +goose Up
-- Per-item usage events. Each row records one "used" action with its timestamp.
create table if not exists usage_entries
(
    id         uuid     not null
        primary key,
    created_at datetime not null,
    updated_at datetime not null,
    used_at    datetime not null,
    entity_id  uuid     not null
        constraint usage_entries_entities_usage_entries
            references entities
            on delete cascade
);

create index if not exists usageentry_entity_id_used_at
    on usage_entries (entity_id, used_at);

-- +goose Down
drop table if exists usage_entries;
