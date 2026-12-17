-- migrate:up
create table if not exists measure.dashboard_tiles (
    id uuid primary key not null default gen_random_uuid(),
    dashboard_id uuid not null references measure.dashboards(id) on delete cascade,
    name text not null,
    description text not null default '',
    spec jsonb not null,
    schema_version integer not null,
    layout jsonb not null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    constraint dashboard_tiles_name_length check (char_length(name) between 1 and 256),
    constraint dashboard_tiles_description_length check (char_length(description) <= 256)
);

comment on table measure.dashboard_tiles is 'charts placed on dashboards';
comment on column measure.dashboard_tiles.id is 'unique tile ID';
comment on column measure.dashboard_tiles.dashboard_id is 'dashboard that contains the tile';
comment on column measure.dashboard_tiles.name is 'tile name';
comment on column measure.dashboard_tiles.description is 'description of the tile';
comment on column measure.dashboard_tiles.spec is 'tile query specification: chart type, calculations, filters, breakdowns, and controls';
comment on column measure.dashboard_tiles.schema_version is 'version of the spec format';
comment on column measure.dashboard_tiles.layout is 'tile position and size on a 12-column grid, in x, y, w, and h units';
comment on column measure.dashboard_tiles.created_at is 'UTC time when the tile was created';
comment on column measure.dashboard_tiles.updated_at is 'UTC time when the tile was last updated';

create index if not exists dashboard_tiles_dashboard_id_idx
    on measure.dashboard_tiles (dashboard_id);

-- migrate:down
drop table if exists measure.dashboard_tiles;
