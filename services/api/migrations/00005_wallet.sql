-- +goose Up
alter table users add column balance bigint not null default 0,
    add column reserved bigint not null default 0,
    add constraint wallet_limits check (balance >= 0 and reserved between 0 and balance);
alter table generations add column reserved_tokens bigint not null default 0 check (reserved_tokens >= 0);

create table payments (
    id uuid primary key default gen_random_uuid(),
    user_id bigint not null references users,
    status text not null default 'pending',
    tokens bigint,
    created_at timestamptz not null default now(),
    paid_at timestamptz,
    check ((status = 'pending' and tokens is null and paid_at is null)
        or (status = 'paid' and tokens is not null and tokens between 1 and 10000000 and paid_at is not null))
);

create table wallet_entries (
    id bigint generated always as identity primary key,
    user_id bigint not null references users,
    kind text not null,
    tokens bigint not null,
    balance_after bigint not null check (balance_after >= 0),
    payment_id uuid unique references payments,
    generation_id uuid unique references generations,
    created_at timestamptz not null default clock_timestamp(),
    check ((kind = 'topup' and tokens > 0 and payment_id is not null and generation_id is null)
        or (kind = 'generation' and tokens <= 0 and generation_id is not null and payment_id is null))
);
create index on wallet_entries (user_id, id desc);

-- +goose StatementBegin
create function reject_wallet_change() returns trigger language plpgsql as $$
begin
    raise exception 'Wallet entries are append-only';
end;
$$;
-- +goose StatementEnd
create trigger immutable_wallet before update or delete or truncate on wallet_entries
    for each statement execute function reject_wallet_change();

-- +goose Down
drop table wallet_entries, payments;
drop function reject_wallet_change();
alter table generations drop column reserved_tokens;
alter table users drop column reserved, drop column balance;
