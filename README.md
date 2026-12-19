# litematic-ai

A web editor for Minecraft builds (`.litematic`) with AI generation.

Work in progress: v0.5, a viewer without AI. See the [plan](docs/plan.md) (in Russian).

## Layout

```
apps/web      Vite, React, Three.js: projects and the 3D viewer
services/api  Go: HTTP API, .litematic import, chunk streaming
contracts/    fixtures shared by the Go and TypeScript tests
mocks/        sample .litematic files
```

## Run

Requires Docker with Compose and `make`.

```
make up
```

This creates missing `.env` files and starts everything. Open http://localhost:3000.
The API is on `localhost:8080`, Postgres on `localhost:5433`. Without `make`:

```
bash scripts/copy-env.sh
docker compose up -d --build --wait
```

`make down` stops everything and keeps the data, `make test` runs the tests, `make web` starts
the client with hot reload on http://localhost:5173.

Blocks use generated textures until a texture pack is added, see [apps/web/assets](apps/web/assets/README.md).

## API

| Method | Path | |
|---|---|---|
| GET | `/healthz` | service and database status |
| POST | `/api/auth/login` | `{"name", "password"}` → `{"token"}` |
| GET | `/api/maps` | list of projects |
| POST | `/api/maps` | multipart form: `file` with a `.litematic` and an optional `name` |
| GET | `/api/maps/{id}` | project, palette and non-empty chunk columns |
| GET | `/api/maps/{id}/blocks` | how many blocks of each type the project has |
| GET | `/api/maps/{id}/edits` | history, newest first, and the number of the current edit |
| POST | `/api/maps/{id}/edits` | change blocks in a selection, see below |
| POST | `/api/maps/{id}/edits/goto` | undo or redo up to `{"number"}`, 0 is the imported file |
| GET | `/api/maps/{id}/versions` | saved `.litematic` files |
| POST | `/api/maps/{id}/versions` | export the current state as a new version |
| GET | `/api/maps/{id}/versions/{number}/file` | download a version |
| GET | `/ws` | WebSocket with chunks around the camera |

`/api/maps` needs `Authorization: Bearer <token>`. In the WebSocket the client first sends
`{"type": "auth", "token"}`, then `{"type": "camera.chunk", "mapId", "cx", "cz", "radius"}` each time
the camera enters another chunk.

The development user is defined in `services/api/migrations/00002_test_user.sql`.

An edit has two opposite corners and either a block or rules:

```json
{"type": "fill", "from": [0, 0, 0], "to": [9, 4, 9], "block": "stone"}
{"type": "replace", "from": [0, 0, 0], "to": [9, 4, 9], "rules": [{"from": "grass_block", "to": "air"}]}
```

`*` in `from` is any block except air. A name matches all states of a block, `oak_log[axis=x]` only one.
Stairs, slabs, logs and similar blocks keep their direction when replaced with the same shape.
Every edit stores the changed sections before and after it. A new edit after an undo removes the undone ones.
After an edit the WebSocket sends `palette`, the changed sections and `edited` to everyone who has the project open.
