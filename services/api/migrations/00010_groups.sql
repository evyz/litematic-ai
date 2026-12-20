-- +goose Up
-- Placed builds that can be moved. Their blocks are in map_chunks like all others, a group remembers
-- which blocks are its own and what is under them.
-- A row is the state of a group after an edit, so the current one is the last row up to maps.edit_number.
-- An undo only changes that number.
create table map_groups (
    map_id    uuid not null,
    number    int not null,
    group_id  uuid not null,
    -- The group was ungrouped or deleted by this edit.
    removed   boolean not null default false,
    name      text not null,
    -- Number of the edit that placed or moved it. The bigger one is on top.
    layer     int not null,
    -- New after every move: tells whether a user has seen the group where it is now.
    placement uuid not null,
    x         int not null,
    y         int not null,
    z         int not null,
    sx        int not null,
    sy        int not null,
    sz        int not null,
    -- 5 x u16, little-endian: x, y, z from the corner, own block, block under it.
    blocks    bytea not null,
    -- Contents of chests and so on that are under the group.
    covered   jsonb not null,
    primary key (map_id, group_id, number),
    foreign key (map_id, number) references map_edits (map_id, number) on delete cascade
);
create index on map_groups (map_id, number);

-- Moving a group away brings back the chests that were under it.
alter table map_edit_block_entities add column added boolean not null default false;

-- +goose Down
alter table map_edit_block_entities drop column added;
drop table map_groups;
