-- +goose Up
-- A deleted chat is hidden, but its rows stay: the wallet shows for what tokens were spent.
alter table chats add column deleted_at timestamptz;

-- +goose Down
alter table chats drop column deleted_at;
