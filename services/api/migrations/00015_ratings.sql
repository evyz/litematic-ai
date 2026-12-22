-- +goose Up
-- The author of a chat rates its answers: 1 is good, -1 is bad, 0 is not rated. Rated requests go to the evals.
alter table generations add column rating smallint not null default 0 check (rating between -1 and 1),
  add column rated_at timestamptz;

-- +goose Down
alter table generations drop column rating, drop column rated_at;
