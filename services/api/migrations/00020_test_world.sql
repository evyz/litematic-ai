-- Every account gets the project "Test world" once. A deleted one does not come back.

-- +goose Up
alter table users add column test_world boolean not null default false;

-- +goose Down
alter table users drop column test_world;
