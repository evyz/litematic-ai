#!/usr/bin/env bash
# Runs all tests of the API, with a temporary Postgres and Redis. The project database is not touched.
# Arguments go to go test, for example: bash scripts/test-api.sh ./internal/api -run Wallet -v
set -euo pipefail
cd "$(dirname "$0")/.."

# The same images as in compose.yaml.
image() { sed -n "s/^ *image: \($1:.*\)$/\1/p" compose.yaml | head -1; }

postgres="litematic-test-postgres-$$"
redis="litematic-test-redis-$$"
trap 'docker rm -fv "$postgres" "$redis" >/dev/null 2>&1 || true' EXIT

# Docker chooses free ports. The data is in memory: it is faster, and nothing is left behind.
docker run -d --name "$postgres" -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql "$(image postgres)" >/dev/null
docker run -d --name "$redis" -p 127.0.0.1::6379 "$(image redis)" >/dev/null

ready=
for _ in $(seq 60); do
  # -h forces TCP: during first init Postgres answers on the socket only.
  if docker exec "$postgres" pg_isready -q -h 127.0.0.1 -U postgres &&
    docker exec "$redis" redis-cli ping >/dev/null 2>&1; then ready=1; break; fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  echo "The test Postgres or Redis did not start" >&2
  docker logs --tail 20 "$postgres" >&2
  exit 1
fi

port() { docker port "$1" "$2" | head -1 | sed 's/.*://'; }
export DB_TEST=1 PGHOST=127.0.0.1 PGUSER=postgres PGPASSWORD=test PGDATABASE=postgres PGSSLMODE=disable
PGPORT="$(port "$postgres" 5432)"
REDIS_URL="redis://127.0.0.1:$(port "$redis" 6379)/0"
export PGPORT REDIS_URL

cd services/api
go test "${@:-./...}"
