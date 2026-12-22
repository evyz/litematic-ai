-- +goose Up
-- The pictures are in S3 under packs/<id>/, here is what the client needs to know about them.
create table texture_packs (
    id          uuid primary key,
    user_id     bigint not null references users on delete cascade,
    name        text not null check (length(name) between 1 and 80),
    description text not null default '',
    resolution  int not null,
    -- Full names like minecraft:stone, so the client asks only for textures that exist.
    textures    jsonb not null,
    has_icon    boolean not null,
    size        bigint not null,
    created_at  timestamptz not null default now()
);
create index on texture_packs (user_id, created_at);

-- +goose Down
drop table texture_packs;
