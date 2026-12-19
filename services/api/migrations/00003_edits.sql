-- +goose Up

-- Number of the last applied edit. Edits with bigger numbers are undone and can be redone.
alter table maps add column edit_number int not null default 0;

-- History is linear: a new edit after an undo removes the undone ones.
create table map_edits (
    map_id     uuid not null references maps (id) on delete cascade,
    number     int not null,
    operation  jsonb not null,
    changed    int not null,
    created_at timestamptz not null default now(),
    primary key (map_id, number)
);

-- Sections before and after an edit, same format as map_chunks. Null is an empty section.
create table map_edit_chunks (
    map_id uuid not null,
    number int not null,
    cx     int not null,
    cy     int not null,
    cz     int not null,
    before bytea,
    after  bytea,
    primary key (map_id, number, cx, cz, cy),
    foreign key (map_id, number) references map_edits (map_id, number) on delete cascade
);

-- Contents of chests, signs and so on that an edit has removed together with the block.
create table map_edit_block_entities (
    map_id uuid not null,
    number int not null,
    x      int not null,
    y      int not null,
    z      int not null,
    nbt    bytea not null,
    primary key (map_id, number, x, y, z),
    foreign key (map_id, number) references map_edits (map_id, number) on delete cascade
);

-- +goose Down
drop table map_edit_block_entities, map_edit_chunks, map_edits;
alter table maps drop column edit_number;
