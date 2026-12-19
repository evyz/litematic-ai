-- +goose Up
create table users (
    id            bigint generated always as identity primary key,
    name          text not null unique,
    password_hash text not null
);

-- Only the token hash is stored, so a leaked table does not expose sessions.
create table sessions (
    token_hash bytea primary key,
    user_id    bigint not null references users (id) on delete cascade,
    expires_at timestamptz not null
);

-- A project. After import it lives independently of the source file.
create table maps (
    id           uuid primary key default gen_random_uuid(),
    user_id      bigint not null references users (id),
    name         text not null,
    data_version int not null,
    -- Array of keys like "minecraft:oak_log[axis=y]", index 0 is always air.
    -- Append-only: chunks refer to entries by index.
    palette      jsonb not null,
    created_at   timestamptz not null default now()
);
create index maps_user_id_idx on maps (user_id);

-- 16x16x16 section: 4096 palette indices, uint16 little-endian, y-z-x order.
-- Empty sections are not stored.
create table map_chunks (
    map_id uuid not null references maps (id) on delete cascade,
    cx     int not null,
    cy     int not null,
    cz     int not null,
    data   bytea not null check (octet_length(data) = 8192),
    primary key (map_id, cx, cz, cy)
);

-- Chest contents, signs, etc. Deleting a block must delete its row here.
-- The columns hold the real position; coordinates inside nbt are from the source file.
create table map_block_entities (
    map_id uuid not null references maps (id) on delete cascade,
    x      int not null,
    y      int not null,
    z      int not null,
    nbt    bytea not null,
    primary key (map_id, x, y, z)
);

-- Mobs, item frames, armor stands. The columns hold the real position here too.
create table map_entities (
    id     bigint generated always as identity primary key,
    map_id uuid not null references maps (id) on delete cascade,
    x      double precision not null,
    y      double precision not null,
    z      double precision not null,
    nbt    bytea not null
);
create index map_entities_map_id_idx on map_entities (map_id);

-- History of .litematic files. Version 1 is the uploaded file.
create table map_versions (
    map_id     uuid not null references maps (id) on delete cascade,
    number     int not null,
    kind       text not null check (kind in ('import', 'export')),
    file       bytea not null,
    created_at timestamptz not null default now(),
    primary key (map_id, number)
);

-- +goose Down
drop table map_versions, map_entities, map_block_entities, map_chunks, maps, sessions, users;
