#!/usr/bin/env bash
# The generation log, to find out why a build failed or cost much. Needs the running Postgres of make up.
#   bash scripts/generations.sh        the last 20 generations and their rejected answers
#   bash scripts/generations.sh 50     the last 50
#   bash scripts/generations.sh 3f2a   one generation by the start of its id: prompt, every answer, plan
#   bash scripts/generations.sh rated  writes the rated requests for make evals ARGS="--only rated"
set -euo pipefail
cd "$(dirname "$0")/.."

arg="${1:-20}"
psql() { docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -q -P pager=off "$@"' psql "$@"; }

if [ "$arg" = rated ]; then
  out=services/ai/evals/rated.json
  # A request that continues a chat is replayed after the request before it, as in the chat.
  psql -tA > "$out" <<'SQL'
select coalesce(jsonb_pretty(jsonb_agg(c order by created_at)), '[]') from (
  select g.created_at, jsonb_strip_nulls(jsonb_build_object(
    'id', 'r-' || left(g.id::text, 8), 'kind', 'free', 'height', jsonb_build_array(1, 64), 'rating', g.rating,
    'prompt', coalesce(p.prompt, g.prompt), 'then', case when p.prompt is not null then g.prompt end)) as c
  from generations g left join lateral (
    select prompt from generations p where p.chat_id = g.chat_id and p.status = 'done' and p.created_at < g.created_at
    order by p.created_at desc limit 1) p on true
  where g.rating <> 0
) rated;
SQL
  echo "Rated requests: $(grep -c "\"id\"" "$out"), written to $out"
elif [[ "$arg" =~ ^[0-9]+$ ]]; then
  psql -v count="$arg" <<'SQL'
create temp view last as
  select g.*, u.name as author from generations g join chats c on c.id = g.chat_id join users u on u.id = c.user_id
  order by g.created_at desc limit :count;
\echo Generations, the newest first
select left(id::text, 8) as id, to_char(created_at, 'MM-DD HH24:MI') as created, author, status, model, attempts,
  input_tokens + output_tokens as tokens, round(extract(epoch from finished_at - started_at)) as seconds,
  left(prompt, 40) as prompt, left(error, 40) as error
from last order by created_at desc;
\echo Rejected answers
select left(g.id::text, 8) as id, a.n as attempt, a.e->>'seconds' as seconds,
  (a.e->>'inputTokens')::int + (a.e->>'outputTokens')::int as tokens, left(a.e->>'problem', 110) as problem
from last g, jsonb_array_elements(g.log) with ordinality as a(e, n)
where a.e->>'problem' <> '' order by g.created_at desc, a.n;
SQL
else
  [[ "$arg" =~ ^[0-9a-f-]+$ ]] || { echo "expected a count or the start of an id" >&2; exit 1; }
  psql -v id="$arg%" -x <<'SQL'
select id, created_at, status, model, attempts, input_tokens, output_tokens, finished_at - started_at as took,
  prompt, error
from generations where id::text like :'id';
select a.n as attempt, a.e->>'seconds' as seconds, a.e->>'inputTokens' as input_tokens,
  a.e->>'outputTokens' as output_tokens, a.e->>'problem' as problem, a.e->>'answer' as answer
from generations g, jsonb_array_elements(g.log) with ordinality as a(e, n)
where g.id::text like :'id' order by g.id, a.n;
\x off
\pset tuples_only on
\pset format unaligned
\echo Plan
select jsonb_pretty(plan) from generations where id::text like :'id';
SQL
fi
