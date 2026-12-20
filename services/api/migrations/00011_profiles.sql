-- +goose Up
-- What others see on the profile of a user. Private by default.
alter table users add column show_spending boolean not null default false;

-- +goose Down
alter table users drop column show_spending;
