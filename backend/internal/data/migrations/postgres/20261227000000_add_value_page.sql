-- +goose Up
alter table tags add column is_vehicle boolean not null default false;

create table if not exists value_snapshots
(
    id         uuid             not null
        primary key,
    created_at timestamptz      not null,
    updated_at timestamptz      not null,
    date       varchar(10)      not null,
    total      double precision not null,
    household  double precision,
    item_count bigint           not null,
    automatic  boolean          not null default false,
    group_id   uuid             not null
        constraint value_snapshots_groups_value_snapshots
            references groups
            on delete cascade
);

create unique index if not exists valuesnapshot_group_id_date
    on value_snapshots (group_id, date);

-- +goose Down
drop table if exists value_snapshots;
alter table tags drop column is_vehicle;
