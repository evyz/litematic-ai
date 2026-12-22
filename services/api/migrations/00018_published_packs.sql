-- +goose Up
-- A published pack is in the community: everyone may see and choose it. The number orders the feed.
create sequence texture_pack_publications;
alter table texture_packs
    add column published_seq bigint unique,
    add column published_at timestamptz;
create index texture_packs_published on texture_packs (published_seq) where published_seq is not null;

-- +goose Down
alter table texture_packs drop column published_seq, drop column published_at;
drop sequence texture_pack_publications;
