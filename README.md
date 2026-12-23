# litematic-ai

[![Tests](https://github.com/evyz/litematic-ai/actions/workflows/test.yml/badge.svg)](https://github.com/evyz/litematic-ai/actions/workflows/test.yml)

Open a Minecraft build (`.litematic`) in the browser, edit it in 3D together with others, and ask an AI to build the rest.

- **3D editor**: fly around, fill, replace, undo, versions, export back to `.litematic`.
- **AI builds**: ask in a chat in any language, look at the preview, put it on the map, move and rotate it later.
- **Together**: invites, cameras of other people, edits of everyone at once.
- **Community**: publish builds and texture packs, copy builds of others.

It is a pet project that runs on your machine with one command. There are no real payments.

## How it works

```mermaid
flowchart LR
    B["Browser<br/>React, Three.js"] <-->|"HTTP, WebSocket"| G["api<br/>Go"]
    G <--> P[("Postgres<br/>builds, history, queue, wallet")]
    G <-->|"requests, plans"| R["RabbitMQ"]
    R <--> A["ai<br/>Python"]
    A <-->|"OpenAI format"| M["Model<br/>Ollama or cloud"]
    G --> K["Keycloak<br/>accounts"]
    G <--> D[("Redis<br/>cameras")]
    G --> S[("RustFS, S3<br/>texture packs")]
```

[docs/architecture.md](docs/architecture.md) has the details: login, chunk streaming, edits, moving builds, generation.

## What was hard

**The model writes a plan, not blocks.** A small house is hundreds of blocks with exact coordinates and states, too many
tokens and too many chances to be wrong. So the model fills a short JSON [plan](contracts/plan.schema.json): "a house 9 by
7, two floors, spruce roof". Go code turns it into blocks and takes care of stairs, windows and doors. The model often misses
by a block or two, so Go lowers parts that hang a little above the rest. The AI service builds every plan before it
answers, and if something still floats in the air, it tells the model which part it is and asks again.

**A queue that can be reordered.** RabbitMQ gives messages away in the order they came, but users want to move an urgent
request up. The queue is therefore a table in Postgres, and RabbitMQ gets the next request only when the model is
free. A user can only swap their own requests, so nobody else has to wait longer.

**Tokens are reserved, then charged.** Nobody knows the price of a generation in advance. A request reserves tokens, and
the answer charges what was used and releases the rest. A cancel, a timeout and a late answer may come at the same moment, so
they all go through one transaction that locks the wallet and changes the request only if it is not finished yet. The first
one wins, the others do nothing. A test runs these races 100 times.

## Layout

```
apps/web      Vite, React, Three.js: projects and the 3D viewer
services/api  Go: HTTP API, .litematic import and export, chunk streaming, plans to blocks
services/keycloak  accounts: the realm that Keycloak imports at the first start
services/payments  Go test checkout for local development
services/ai   Python: asks the model for a build plan, evals
contracts/    build plan format and fixtures shared by the services
mocks/        sample .litematic files
```

## Run

**[SETUP.md](SETUP.md)** is the full guide: what you need, the model (Ollama on your machine, Ollama in Docker with
an NVIDIA GPU or a cloud API with your key), first steps, ports and what to do when something is wrong.

Requires Docker with Compose and `make`.

```
make up
```

This creates missing `.env` files and starts everything. Open http://localhost:3000 and log in as `test` / `test`.
Every account gets the project **Test world**, 50 by 50 blocks of grass, at its next login.
The API is on `localhost:8080`, Postgres on `localhost:5433`, the RustFS console (S3 storage of texture packs) on
http://127.0.0.1:9001/rustfs/console/. Without `make`:

```
bash scripts/copy-env.sh
docker compose up -d --build --wait
```

`make down` stops everything and keeps the data, `make test` runs the tests, `make web` starts
the client with hot reload on http://localhost:5173.

Blocks use the textures of [Pixel Perfection CE](https://github.com/Athemis/PixelPerfectionCE) (CC BY-SA 4.0),
blocks newer than Minecraft 1.16 get generated ones. In the viewer settings, **Texture pack** uploads a Minecraft
resource pack (`.zip`) or the game itself (the `.jar` from `versions/<version>/` of the game folder) and chooses it.
A pack can be published to the **Textures** tab of the community, where others use it. Missing textures come from
[apps/web/assets](apps/web/assets/README.md), then from the generated ones.

## Performance

Equal faces of neighbouring blocks are merged into one big face with a repeating texture (greedy meshing).
Measured on a map of 875 sections and 293,000 blocks, render distance 8, 1920×1080, Apple M6:

| | Before | After |
|---|---|---|
| Triangles, whole map | 1,260,752 | 415,348 |
| Geometry, whole map | 55.5 MB | 18.3 MB |
| Meshing the whole map | 77 ms | 66 ms |
| Frame, almost everything in view | 2.4 ms | 1.7 ms |
| Frame, inside the build | 1.2 ms | 0.9 ms |

A frame is the median of rendering 60 frames in a row and waiting for the GPU, so the refresh rate of the
screen does not limit it.

| Before | After |
|---|---|
| ![Before: every block face is separate](docs/performance/faces-before.jpg) | ![After: equal faces are merged](docs/performance/faces-after.jpg) |

Every face has a random color here. The full report is in [docs/performance](docs/performance/index.html), open it in a browser.

## Accounts

Log in with `test` / `test` or `test2` / `test2`, or sign up. Accounts and passwords are kept by Keycloak, but users never see it:
the forms are ours, and only the API talks to it. The browser gets our own session token.

Admin console: http://127.0.0.1:8085, name and password are `KEYCLOAK_ADMIN*` in `.env`. To ban someone choose the
`litematic` realm, **Users**, the user, and turn **Enabled** off. Within about 30 seconds their sessions end, open
projects close and requests in the AI queue are canceled. Turn it on to unban, the projects stay.
**Sessions → Sign out** also works.

The API passes passwords to Keycloak itself (direct access grant). That is the price of own forms: Google login or
two-factor codes would need a redirect to the pages of Keycloak. E-mails are not verified, there is no mail server.

An installation from before Keycloak needs the `KEYCLOAK_*` lines from `.env.example` in `.env`, and everyone logs in
once more. [realm.json](services/keycloak/realm.json) is read only when the realm does not exist yet, later changes
go through the console.

## AI

A request goes to a queue in Postgres, then through RabbitMQ to `services/ai`. The model answers with a short
[plan](contracts/plan.schema.json) of boxes, spheres, roofs and so on, and the API turns it into blocks.

Any OpenAI-compatible server works, see `LLM_*` in `.env` and [SETUP.md](SETUP.md#the-model). By default it is
Ollama installed on your machine:

```
ollama pull qwen3.5:9b
```

While the model is off, requests wait in the queue.

### Token wallet

Every account gets 10,000 welcome tokens once, at its next login (`WELCOME_TOKENS` in `.env`, 0 turns them off).
Top-ups and welcome tokens come as notifications in the bell menu. The profile keeps spending and top-ups apart.
In **AI chats**, click the token balance and choose **Top up**.
The local test page opens in a new tab at http://127.0.0.1:8090 and accepts 1 to 10,000,000
tokens. No money changes hands. If confirmation fails, resubmit the same amount on the same page.
The menu shows available and reserved tokens and the latest 50 transactions.

Mock payments default to off. The root `.env.example` enables them for local development only.
Never enable them on a public server. For an existing local installation add `PAYMENTS_MOCK=true`,
a shared nonempty `PAYMENTS_SECRET` and optionally `PAYMENTS_PORT=8090` to the root `.env`.
Recreate the API and payments containers after changing settings. With the mock off both payment
routes are absent. There is no real payment provider.

Each new request needs at least 6,000 available tokens (HTTP 402 otherwise) and reserves up to
12,000. The worker shares that budget across attempts, including rejected answers. Before each
call it estimates one input token per three UTF-8 bytes of serialized messages plus 256 tokens
for overhead, then limits output to the remaining budget, 6,000 or the space left in `LLM_CONTEXT`, whichever is smaller.
Tokenization and chat templates vary by provider. The estimate can reject a request early or
underestimate input. Use a provider that returns prompt and completion usage. Missing usage falls back to estimated input and output counts. A successful
plan costs at most the reservation. Failure, cancellation and timeout release it without charge.
For **Not enough tokens**, top up and select **Try again** in the chat.

`make test` also runs the integration tests of the wallet, shared projects and builds: `scripts/test-api.sh` starts a
temporary Postgres and Redis for them and removes both at the end. Your data is not touched. To run only some of them:
`bash scripts/test-api.sh ./internal/api -run Wallet -v`. Plain `go test ./...` skips them.

GitHub runs the same checks on every push to `main` and on pull requests, see `.github/workflows/test.yml`.

### Evals

`make evals` sends every request from [cases.json](services/ai/evals/cases.json) to the model twice, checks the
builds and writes a page with pictures to `services/ai/evals/results`. It also compares the result with the previous
run. Use it before and after a change in the prompt, the plan format or the model.

```
make evals ARGS="--only house --runs 3"   # some cases, also --only dev or --only control
make evals ARGS="--recheck"               # check the last builds again, without the model
```

The checks find only clear mistakes, so rate the pictures too.

There are two sets. `dev` is for work on the prompt and the parts. `control` shows the honest result: never change
anything to fix one of its requests, or the number stops meaning anything.

Builds that passed all checks, qwen3.5:9b:

| | `dev` | `control` |
|---|---|---|
| Before tuning the prompt and the temperature, December 2026 | 33 of 40 (83%) | 60 of 80 (75%) |
| After it | 37 of 40 (93%) | 62 of 80 (78%) |
| With checks before the answer and the library of builds | 24 of 26 (92%) | 35 of 40 (88%) |
| Now, Go also lowers parts that hang a little | 50 of 52 (96%) | 72 of 80 (90%) |

`dev` grew by 10 points from the tuning and `control` only by 3: without the second set it would look better than it was.
`control` has had the same 20 requests all the time, so compare its rows. `dev` has changed: it got three requests for the
library, and in the last row a lighthouse replaced the Eiffel tower, which the model almost never got right. The step from 88% to
90% is within luck. What still fails is the height of a wizard tower and the water in a well and in a yard with a fountain.
A cloud model was not measured yet.

### Generation log

The AI service checks every plan by building its blocks with the API code. Floating parts and plans that cannot be
built go back to the model, up to three attempts. Parts that hang up to three blocks too high never get there: Go lowers
them. Every answer is logged with its time, tokens and the reason it was rejected. `make generations` shows the last 20
generations and the rejected answers, `make generations ARGS=50` more of them, and `make generations ARGS=3f2a` one generation by the start of its id, with every answer and the plan.

Authors rate finished builds in the chat. `make generations ARGS=rated` writes the rated requests to
`services/ai/evals/rated.json` (not in git, these are prompts of users), and `make evals ARGS="--only rated"` runs
them. They get only the common checks, so look at the pictures.

## API

| Method | Path | |
|---|---|---|
| GET | `/healthz` | service and database status |
| POST | `/api/auth/login` | `{"name", "password"}` → `{"token"}`, the name may be an e-mail |
| POST | `/api/auth/register` | `{"name", "email", "password"}` → `{"token"}` |
| POST | `/api/auth/logout` | end this session |
| GET | `/api/maps` | own projects and those shared with you |
| POST | `/api/maps` | multipart form: `file` with a `.litematic` and an optional `name` |
| GET | `/api/maps/{id}` | project, palette and non-empty chunk columns |
| GET | `/api/maps/{id}/blocks` | how many blocks of each type the project has |
| GET | `/api/maps/{id}/edits` | history with authors, newest first, the number of the current edit and the `revision` |
| POST | `/api/maps/{id}/edits` | change blocks in a selection, see below |
| POST | `/api/maps/{id}/edits/goto` | undo or redo up to `{"number", "revision"}`, 0 is the imported file. 409 if the project has changed since that revision |
| PATCH | `/api/maps/{id}` | rename it with `{"name"}`, only for the owner |
| DELETE | `/api/maps/{id}` | delete the project for everyone, only for the owner |
| GET | `/api/maps/{id}/members` | people of the project, for the owner also the sent invites |
| DELETE | `/api/maps/{id}/members/{user}` | remove an editor, or leave |
| POST | `/api/maps/{id}/invites` | invite `{"name"}`, only for the owner, 20 a minute |
| DELETE | `/api/maps/{id}/invites/{invite}` | take an invite back |
| GET | `/api/invites` | invites that wait for your answer, they expire in 24 hours |
| POST | `/api/invites/{id}/accept`, `/decline` | answer an invite |
| GET | `/api/maps/{id}/versions` | saved `.litematic` files |
| POST | `/api/maps/{id}/versions` | export the current state as a new version |
| GET | `/api/maps/{id}/versions/{number}/file` | download a version |
| GET, POST | `/api/maps/{id}/chats` | list chats of everyone in the project, start one with `{"prompt"}` |
| DELETE | `/api/chats/{id}` | only for its author: hides the chat, cancels its unfinished requests, paid ones stay in the wallet |
| GET | `/api/chats/{id}` | a chat with its requests and answers |
| POST | `/api/chats/{id}/generations` | the next `{"prompt"}` in a chat, only for its author |
| GET | `/api/generations/{id}/blocks` | blocks of a finished build, `?rotation=` is 0 to 3 |
| POST | `/api/generations/{id}/cancel` | cancel your waiting or running request |
| PUT | `/api/generations/{id}/rating` | rate a finished build of your chat: `{"rating": 1}`, `-1`, or `0` to take it back |
| POST | `/api/packs` | upload a texture pack: a resource pack `.zip` or the game `.jar`, up to 100 MB, in the `file` field |
| GET | `/api/packs` | your texture packs |
| GET | `/api/packs/{id}` | your or a published texture pack with the names of its textures |
| DELETE | `/api/packs/{id}` | delete your texture pack |
| GET | `/api/packs/{id}/textures/{namespace}/{name}.png` | one texture, without a login, cached forever |
| GET | `/api/packs/{id}/icon` | `pack.png` of the pack |
| POST | `/api/packs/{id}/publish` | put your pack in the community, needs `{"rights": true}` |
| DELETE | `/api/packs/{id}/publish` | take it back, those who used it get the built-in textures |
| GET | `/api/community/packs` | published packs, `?author=` and `?before=` the `next` of the previous page |
| PUT | `/api/settings/texture-pack` | choose your own or a published texture pack for all devices: `{"id": "..."}`, or `null` for the built-in textures |
| GET, PUT | `/api/queue` | your requests in the queue, change their order with `{"ids"}` |
| POST | `/api/maps/{id}/place` | put a build on the map: `{"generation", "at", "rotation"}`. It becomes a group |
| GET | `/api/maps/{id}/groups` | placed builds that can be moved |
| GET | `/api/maps/{id}/groups/at` | the build at `?x=&y=&z=` |
| GET | `/api/maps/{id}/groups/{group}/blocks` | its blocks as they are now, `?rotation=` is 0 to 3 |
| POST | `/api/maps/{id}/groups/{group}/move` | `{"placement", "at", "rotation"}`, what was under it comes back. 409 if somebody else has moved it: `placement` is new after every move |
| POST | `/api/maps/{id}/groups/{group}/ungroup`, `/remove` | `{"placement"}`, make its blocks ordinary or delete the build |
| GET, PUT | `/api/settings` | `{"showSpending"}`: others may see your spent tokens. Off by default |
| GET | `/api/users/{name}?zone=` | Public profile: the name, and the total spent and days of spending if the owner shows them. Never the balance or history |
| POST | `/api/maps/{id}/versions/{number}/publish` | Form with `title`, `description` and an optional picture in `preview` (JPEG, PNG or WebP, up to 512 KB). Shows this version to everyone, only for the owner |
| GET | `/api/publications?before=&author=` | Published builds, the newest first, 24 at once |
| GET, DELETE | `/api/publications/{id}` | One build. The author can unpublish it, copies stay |
| GET | `/api/publications/{id}/preview`, `/world`, `/file` | The picture, the whole build for the viewer, the `.litematic` |
| POST | `/api/publications/{id}/copy` | Makes your own project from it, returns `{"id"}` |
| GET | `/ws` | WebSocket with chunks around the camera and cameras of other people |

Mock checkout uses authenticated POST /api/wallet/payments to return a URL. The checkout posts
JSON with paymentId and tokens to POST /api/payments/webhook with the hex HMAC-SHA256 of the raw
body in X-Signature. Same amount retries return 204, conflicting amounts 409 and bad signatures 401.
GET /api/wallet returns balance, reserved, entries and topUpEnabled. A private wallet event asks
all connections of the owner to fetch it again, including on reconnect.

Everything except login, registration and the signed webhook needs `Authorization: Bearer <token>`. In the WebSocket the client first sends
`{"type": "auth", "token"}`, then `{"type": "camera.chunk", "mapId", "cx", "cz", "radius"}` each time
the camera enters another chunk.

`{"type": "camera.move", "position", "yaw", "pitch"}` shows your camera to others, up to 10 times a second. The server
answers with `{"type": "peers", "peers": [...]}`: new poses, or `{"id", "left": true}` when somebody leaves.

An edit has two opposite corners and either a block or rules:

```json
{"type": "fill", "from": [0, 0, 0], "to": [9, 4, 9], "block": "stone"}
{"type": "replace", "from": [0, 0, 0], "to": [9, 4, 9], "rules": [{"from": "grass_block", "to": "air"}]}
```

`*` in `from` is any block except air. A name matches all states of a block, `oak_log[axis=x]` only one.
Stairs, slabs, logs and similar blocks keep their direction when replaced with the same shape.
Every edit stores the changed sections before and after it. A new edit after an undo removes the undone ones.
After an edit the WebSocket sends `palette`, the changed sections and `edited` to everyone who has the project open.
`queue` means that the queue or a chat has changed.

## License

The code is under the [MIT License](LICENSE). The built-in textures are Pixel Perfection CE under
[CC BY-SA 4.0](apps/web/assets/LICENSE.md). The maps in `mocks/` were downloaded from the internet, belong to their
authors and are not covered by it.

This is not an official Minecraft product. It is not approved by or associated with Mojang or Microsoft.
