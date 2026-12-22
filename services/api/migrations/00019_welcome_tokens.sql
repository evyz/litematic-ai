-- Welcome tokens: every account gets them once. Credits (top-ups and welcome tokens) the user has not seen yet are
-- shown as notifications.

-- +goose Up
alter table wallet_entries drop constraint wallet_entries_check,
    add constraint wallet_entries_check check (
        (kind = 'topup' and tokens > 0 and payment_id is not null and generation_id is null)
        or (kind = 'welcome' and tokens > 0 and payment_id is null and generation_id is null)
        or (kind = 'generation' and tokens <= 0 and generation_id is not null and payment_id is null));
create unique index wallet_entries_one_welcome on wallet_entries (user_id) where kind = 'welcome';

-- The last credit the user has seen in the notifications. Old top-ups are not new.
alter table users add column credits_seen bigint not null default 0;
update users u set credits_seen = coalesce((select max(id) from wallet_entries e where e.user_id = u.id), 0);

-- +goose Down
alter table users drop column credits_seen;
drop index wallet_entries_one_welcome;
alter table wallet_entries disable trigger immutable_wallet;
update users u set balance = balance - e.tokens from wallet_entries e where e.user_id = u.id and e.kind = 'welcome';
delete from wallet_entries where kind = 'welcome';
alter table wallet_entries enable trigger immutable_wallet;
alter table wallet_entries drop constraint wallet_entries_check,
    add constraint wallet_entries_check check (
        (kind = 'topup' and tokens > 0 and payment_id is not null and generation_id is null)
        or (kind = 'generation' and tokens <= 0 and generation_id is not null and payment_id is null));
