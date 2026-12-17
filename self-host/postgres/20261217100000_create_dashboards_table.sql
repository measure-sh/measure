-- migrate:up
create table if not exists measure.dashboards (
    id uuid primary key not null default gen_random_uuid(),
    app_id uuid not null references measure.apps(id) on delete cascade,
    name text not null,
    description text not null default '',
    pin_order integer,
    created_by uuid references measure.users(id) on delete set null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    constraint dashboards_name_length check (char_length(name) between 1 and 256),
    constraint dashboards_description_length check (char_length(description) <= 256),
    -- Postgres checks a unique constraint as each row changes, so swapping two
    -- pinned dashboards would fail at the first update, when both rows briefly
    -- hold the same pin_order. Checking at commit allows the swap and still
    -- rejects two dashboards pinned at the same position.
    constraint dashboards_app_id_pin_order_key unique (app_id, pin_order) deferrable initially deferred
);

comment on table measure.dashboards is 'app dashboards';
comment on column measure.dashboards.id is 'unique dashboard ID';
comment on column measure.dashboards.app_id is 'app that owns the dashboard';
comment on column measure.dashboards.name is 'dashboard name';
comment on column measure.dashboards.description is 'dashboard description';
comment on column measure.dashboards.pin_order is 'position among the app''s pinned dashboards, lowest first; null if not pinned';
comment on column measure.dashboards.created_by is 'user who created the dashboard';
comment on column measure.dashboards.created_at is 'UTC time when the dashboard was created';
comment on column measure.dashboards.updated_at is 'UTC time when the dashboard was last updated';

create index if not exists dashboards_app_id_updated_at_idx
    on measure.dashboards (app_id, updated_at desc);

-- migrate:down
drop table if exists measure.dashboards;
