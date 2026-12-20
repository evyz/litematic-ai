-- +goose Up
-- Only the owner invites, so the sender is maps.user_id. An answered or revoked invite is deleted.
create table map_invites (
    id         uuid primary key default gen_random_uuid(),
    map_id     uuid not null references maps (id) on delete cascade,
    user_id    bigint not null references users (id) on delete cascade,
    expires_at timestamptz not null,
    unique (map_id, user_id)
);
create index on map_invites (user_id);

-- +goose Down
drop table map_invites;
