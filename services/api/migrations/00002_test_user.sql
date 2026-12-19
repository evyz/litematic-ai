-- Development user until real registration exists: name "test", password "test".
-- Remove it before any public deployment.

-- +goose Up
insert into users (name, password_hash)
values ('test', '$2a$10$rRE5ajni7Q06qgInKPXUhOBayc0zfVtYArA19w2SUHrq5r9WF0nMK');

-- +goose Down
delete from users where name = 'test';
