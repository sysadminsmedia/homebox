-- +goose Up
alter table tags add column is_vehicle bool not null default false;

create table if not exists value_snapshots
(
    id         uuid     not null
        primary key,
    created_at datetime not null,
    updated_at datetime not null,
    date       text     not null,
    total      real     not null,
    household  real,
    item_count integer  not null,
    automatic  bool     not null default false,
    group_id   uuid     not null
        constraint value_snapshots_groups_value_snapshots
            references groups
            on delete cascade
);

create unique index if not exists valuesnapshot_group_id_date
    on value_snapshots (group_id, date);

-- +goose Down
drop table if exists value_snapshots;
alter table tags drop column is_vehicle;
