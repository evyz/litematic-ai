-- +goose Up
-- The texture pack the user sees the maps with. Empty: the bundled textures.
alter table users add column texture_pack_id uuid references texture_packs on delete set null;

-- +goose Down
alter table users drop column texture_pack_id;
