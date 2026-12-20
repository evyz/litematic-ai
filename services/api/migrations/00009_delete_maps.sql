-- +goose Up
-- A deleted project loses its blocks, history and files. The row and the chats stay: the append-only
-- wallet shows for what tokens were spent, also to people who were only editors.
alter table maps add column deleted_at timestamptz;

create or replace view map_access as
    select id as map_id, user_id from maps where deleted_at is null
    union all
    select mm.map_id, mm.user_id from map_members mm join maps m on m.id = mm.map_id where m.deleted_at is null;

-- +goose Down
create or replace view map_access as
    select id as map_id, user_id from maps
    union all
    select map_id, user_id from map_members;
alter table maps drop column deleted_at;
