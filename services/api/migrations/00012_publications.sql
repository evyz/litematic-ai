-- +goose Up
-- A version of a project that its owner has shown to everyone. It has its own copy of the file, so it
-- does not change with the project and stays when the project is deleted.
create table publications (
    id             bigint generated always as identity primary key,
    user_id        bigint not null references users (id),
    map_id         uuid not null references maps (id),
    version        int not null,
    title          text not null,
    description    text not null,
    -- Size of the build and the number of its blocks, to show them without opening the file.
    width          int not null,
    height         int not null,
    length         int not null,
    blocks         int not null,
    -- A picture from the browser of the author, may be missing.
    preview        bytea,
    file           bytea,
    created_at     timestamptz not null default now(),
    -- The row stays for the copies: they show whose build it was.
    unpublished_at timestamptz,
    check ((unpublished_at is null) = (file is not null))
);
create unique index publications_version_idx on publications (map_id, version) where unpublished_at is null;
create index publications_user_id_idx on publications (user_id, id desc) where unpublished_at is null;

-- The project was copied from this publication.
alter table maps add column copied_from bigint references publications (id);

-- +goose Down
alter table maps drop column copied_from;
drop table publications;
