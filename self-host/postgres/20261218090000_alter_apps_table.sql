-- migrate:up
alter table measure.apps
  alter column app_name type varchar(256);

-- migrate:down
alter table measure.apps
  alter column app_name type varchar(512);
