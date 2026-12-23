# litematic-ai

A portfolio pet project: a web editor for Minecraft builds (`.litematic`) with 3D, AI generation and
collaborative editing. Everything runs locally with `make up`. No real payments, deploy is optional.

Read first: [docs/handoff.md](docs/handoff.md) (where the work stopped), [docs/todo.md](docs/todo.md),
[docs/architecture.md](docs/architecture.md), [README.md](README.md). The docs are in Russian, except architecture.md.

## How we work

- Never commit or push. The owner commits and pushes themself. Work in small parts, stop after each one,
  say how it was checked and suggest a commit message.
- Talk to the owner in Russian, plainly and briefly.
- Code, comments, UI text and file names in English. Only `docs/` is in Russian, except `docs/architecture.md`.
- `docs/plan.md` belongs to the owner: do not change it. If a decision in it gets in the way, say so.
- `services/` is the backend, `apps/` the apps. Compose takes values from env. Secrets only in `.env`,
  examples in `.env.example`.
- No dependencies that are not really needed. No Mojang textures in the repo.
- Keep the owner's test projects ("Edit test…", "Export test"). The owner checks exports in Minecraft.
- Before claiming something is not committed, look at `git status`.

## Checks

- Unit tests: `make test`.
- Database tests need Postgres and Redis, they are skipped without `DB_TEST=1`:
  ```
  docker run -d --rm --name lit-testdb -e POSTGRES_PASSWORD=x -p 127.0.0.1:15434:5432 postgres:18.7-alpine
  docker run -d --rm --name lit-testredis -p 127.0.0.1:16381:6379 redis:8.8.6-alpine
  cd services/api && DB_TEST=1 PGHOST=127.0.0.1 PGPORT=15434 PGUSER=postgres PGPASSWORD=x \
    PGDATABASE=postgres REDIS_URL=redis://127.0.0.1:16381/0 go test ./...
  ```
  `TestGroupsModelPostgres` takes about 20 s: it checks moving builds against a simple model.
- Logins: `test`/`test` and `test2`/`test2`. Web on http://127.0.0.1:3000.
- Check UI changes in a browser, with two users where it is about working together.
