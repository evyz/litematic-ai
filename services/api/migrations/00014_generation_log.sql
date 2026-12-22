-- +goose Up
-- Every answer of the model: time, tokens and why it was rejected. It is for finding out why a build failed.
alter table generations add column log jsonb not null default '[]';

-- +goose Down
alter table generations drop column log;
