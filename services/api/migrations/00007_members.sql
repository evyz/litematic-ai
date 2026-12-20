-- +goose Up
-- Editors of a project. The owner is maps.user_id and has no row here.
create table map_members (
    map_id     uuid not null references maps (id) on delete cascade,
    user_id    bigint not null references users (id) on delete cascade,
    created_at timestamptz not null default now(),
    primary key (map_id, user_id)
);
create index on map_members (user_id);

-- The only rule about who may open a project.
create view map_access as
    select id as map_id, user_id from maps
    union all
    select map_id, user_id from map_members;

-- The author writes to the chat and pays for its requests. Until now it was always the owner.
alter table chats add column user_id bigint references users (id);
update chats c set user_id = m.user_id from maps m where m.id = c.map_id;
alter table chats alter column user_id set not null;

alter table map_edits add column user_id bigint references users (id);
update map_edits e set user_id = m.user_id from maps m where m.id = e.map_id;
alter table map_edits alter column user_id set not null;

-- Grows with every edit, undo and redo. Numbers of edits are used again after an undo, this one never is.
alter table maps add column revision bigint not null default 0;

-- +goose Down
alter table maps drop column revision;
alter table map_edits drop column user_id;
alter table chats drop column user_id;
drop view map_access;
drop table map_members;
