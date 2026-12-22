#!/usr/bin/env bash
# Runs all tests of the API, with a temporary Postgres, Redis and RustFS. The project database is not touched.
# Arguments go to go test, for example: bash scripts/test-api.sh ./internal/api -run Wallet -v
set -euo pipefail
cd "$(dirname "$0")/.."

# The same images as in compose.yaml.
image() { sed -n "s|^ *image: \($1:.*\)$|\1|p" compose.yaml | head -1; }

postgres="litematic-test-postgres-$$"
redis="litematic-test-redis-$$"
s3="litematic-test-rustfs-$$"
trap 'docker rm -fv "$postgres" "$redis" "$s3" >/dev/null 2>&1 || true' EXIT

# Docker chooses free ports. The data is in memory: it is faster, and nothing is left behind.
docker run -d --name "$postgres" -e POSTGRES_PASSWORD=test -p 127.0.0.1::5432 \
  --tmpfs /var/lib/postgresql "$(image postgres)" >/dev/null
docker run -d --name "$redis" -p 127.0.0.1::6379 "$(image redis)" >/dev/null
docker run -d --name "$s3" -e RUSTFS_ACCESS_KEY=test -e RUSTFS_SECRET_KEY=test-secret -e RUSTFS_OBS_LOG_DIRECTORY= \
  -p 127.0.0.1::9000 --tmpfs /data:uid=10001,gid=10001 "$(image rustfs/rustfs)" >/dev/null

ready=
for _ in $(seq 60); do
  # -h forces TCP: during first init Postgres answers on the socket only.
  if docker exec "$postgres" pg_isready -q -h 127.0.0.1 -U postgres &&
    docker exec "$redis" redis-cli ping >/dev/null 2>&1 &&
    docker exec "$s3" curl -fsS http://127.0.0.1:9000/health/ready >/dev/null 2>&1; then ready=1; break; fi
  sleep 0.5
done
if [ -z "$ready" ]; then
  echo "The test Postgres, Redis or RustFS did not start" >&2
  docker logs --tail 20 "$postgres" >&2
  docker logs --tail 20 "$s3" >&2
  exit 1
fi

port() { docker port "$1" "$2" | head -1 | sed 's/.*://'; }
export DB_TEST=1 PGHOST=127.0.0.1 PGUSER=postgres PGPASSWORD=test PGDATABASE=postgres PGSSLMODE=disable
PGPORT="$(port "$postgres" 5432)"
REDIS_URL="redis://127.0.0.1:$(port "$redis" 6379)/0"
S3_ENDPOINT="http://127.0.0.1:$(port "$s3" 9000)"
export PGPORT REDIS_URL S3_ENDPOINT S3_ACCESS_KEY=test S3_SECRET_KEY=test-secret

cd services/api
go test "${@:-./...}"
