-- +goose Up
-- Passwords are in Keycloak now, and old sessions know nothing about it: everyone logs in once more.
delete from sessions;
alter table users add column keycloak_id uuid unique;
-- The same account as in services/keycloak/realm.json.
update users set keycloak_id = '7e570000-0000-4000-8000-000000000001' where name = 'test';
alter table users alter column keycloak_id set not null,
    drop column password_hash,
    -- Keycloak keeps names unique. Here an account deleted there may still hold its old name.
    drop constraint users_name_key;

-- Lets the API ask Keycloak whether the account is still active. Useless without the client secret.
alter table sessions add column refresh_token text not null;

-- +goose Down
-- Nobody can log in with an empty hash.
alter table sessions drop column refresh_token;
alter table users drop column keycloak_id,
    add column password_hash text not null default '',
    add constraint users_name_key unique (name);
