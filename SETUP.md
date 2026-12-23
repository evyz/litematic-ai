# Running litematic-ai on your machine

Everything runs in Docker, one command starts it. The only part outside Docker is the AI model, because Docker on a
Mac cannot use its GPU. Without a model you can still do everything except generating builds.

Checked from a fresh copy of the repository with empty data on a Mac (Apple Silicon, Docker Desktop):
`make up` passed, then the steps of [First steps](#first-steps), including an AI build. Linux and Windows were not
checked, the notes for them come from how Docker works there.

## What you need

- **Docker** with Compose v2: Docker Desktop on macOS and Windows, Docker Engine on Linux.
- **git**, and **make** if you have it (there is a way without it).
- **Memory.** The services take about 0.9 GB, Keycloak most of it. Give Docker at least 4 GB to build the images.
  The model needs its own: qwen3.5:9b takes about 7 GB of disk and 8 GB of memory (or video memory).
- **Disk.** About 3 GB for the images and a few GB of build cache, plus the model.
- **Free ports** on 127.0.0.1: 3000, 5433, 5673, 6380, 8080, 8085, 8090, 9000, 9001, 15673. Any of them can be changed in
  `.env`, see [Ports](#ports).

## Start

```bash
git clone https://github.com/evyz/litematic-ai.git
```

```bash
cd litematic-ai
```

```bash
make up
```

`make up` creates `.env` and `services/api/.env` from the `.env.example` files, builds the images and waits until
every service is healthy. The first start downloads about 3 GB of images, how long it takes depends on the
connection. Building the services from scratch took about 30 seconds on the Mac above with the base images already
downloaded. Later starts take seconds.

Without `make`:

```bash
bash scripts/copy-env.sh
```

```bash
docker compose up -d --build --wait
```

Open http://localhost:3000 and log in as `test` / `test`. A second user is `test2` / `test2`. You can also sign up,
there is no e-mail check.

## The model

AI builds need a model behind an OpenAI-compatible API that supports structured output
(`response_format` with `json_schema`). Choose one of three ways and put it into `.env`, then restart the AI service:

```bash
docker compose up -d ai
```

While there is no model, AI requests wait in the queue and run when it appears. The rest of the app works.

### Ollama on your machine (the default)

Install [Ollama](https://ollama.com) and download the model:

```bash
ollama pull qwen3.5:9b
```

`.env` already points to it: `LLM_BASE_URL=http://host.docker.internal:11434/v1`. On a Mac it runs on the GPU of
Apple Silicon.

`LLM_CONTEXT` must match the context of Ollama, 4096 by default. While the model is loaded, `ollama ps` shows it. A
larger context lets the model fix its mistakes in longer chats: set `OLLAMA_CONTEXT_LENGTH=16384` for Ollama and
`LLM_CONTEXT=16384` in `.env`.

On Linux Ollama listens only on 127.0.0.1, and containers cannot reach it there. Start it with
`OLLAMA_HOST=0.0.0.0` and make sure the firewall does not open port 11434 to the network.

### Ollama in Docker, with an NVIDIA GPU

Needs the NVIDIA driver and the NVIDIA Container Toolkit. In `.env`:

```
COMPOSE_PROFILES=ollama
LLM_BASE_URL=http://ollama:11434/v1
LLM_CONTEXT=16384
```

Then start everything again and download the model once:

```bash
make up
```

```bash
docker compose exec ollama ollama pull qwen3.5:9b
```

Without an NVIDIA GPU this way fails with `could not select device driver "nvidia"`. To run it on the CPU anyway,
remove the `deploy` block of `ollama` in `compose.yaml`, it is many times slower.

### A cloud model with your key

Any provider with an OpenAI-compatible API and structured output. In `.env`:

```
LLM_BASE_URL=https://api.example.com/v1
LLM_MODEL=the-model-name
LLM_API_KEY=your-key
LLM_REASONING=
LLM_CONTEXT=32000
```

- `LLM_MODEL` must be in the list that `GET /models` of the provider returns, or the service thinks the model is off.
- `LLM_REASONING` is sent as `reasoning_effort`. Leave it empty if the provider does not know it.
- `LLM_CONTEXT` is the context of the model, the service uses it to fit the request and the answer.
- The key stays in `.env`, which is not in git.

This way was not checked with a real provider yet. `make evals` shows how well a model builds, see the
[README](README.md#evals).

## First steps

1. **A project.** Open **Test world**: every account gets this flat map of 50 by 50 blocks once. **New project** imports
   your own `.litematic` file.
2. **3D.** Drag to look around, `WASD` to move, `Space` and `Shift` for height. Tools are at the bottom, settings
   are behind the gear.
3. **Tokens.** Every account gets 10,000 welcome tokens at login, the bell shows it. For more click **Top up**: a test
   payment page opens in a new tab, no money is charged. If the browser blocks it, allow pop-ups for localhost.
4. **AI.** **AI chats** → **New chat**, for example "a wooden watchtower" or "a small spruce house". The preview
   appears in the chat, **Place on the map** puts it into the world.
5. **Working together.** **Share** invites a user by name. Log in as `test2` in a private window or another browser,
   accept the invitation in the bell menu, and you see each other's cameras and edits.
6. **Texture pack.** Settings → **Texture pack** uploads a resource pack `.zip` or the `.jar` of the game.

## Ports

| Service | Address | `.env` |
|---|---|---|
| Web app | http://localhost:3000 | `WEB_PORT` |
| API | http://localhost:8080 | `API_PORT` |
| Postgres | localhost:5433 | `POSTGRES_PORT` |
| Keycloak admin console | http://127.0.0.1:8085 | `KEYCLOAK_PORT` |
| Test payments | http://127.0.0.1:8090 | `PAYMENTS_PORT` |
| RabbitMQ management | http://127.0.0.1:15673 | `RABBITMQ_UI_PORT` |
| RustFS console (texture packs) | http://127.0.0.1:9001/rustfs/console/ | `S3_CONSOLE_PORT` |
| Redis, RabbitMQ, S3 API | 6380, 5673, 9000 | `REDIS_PORT`, `RABBITMQ_PORT`, `S3_PORT` |

Everything listens on 127.0.0.1 only. After changing a port run `make up` again. Passwords and keys in `.env` are
applied only when the data is first created, see the comments there.

## Stop, update, start over

- `make down` stops everything and keeps the data.
- After `git pull` run `make up` again. `make env` adds new settings from `.env.example` to your `.env` and keeps
  the old ones.
- `docker compose down -v` stops everything and **deletes all data**: projects, accounts, texture packs.
- The Docker project is always called `litematic-ai`, whatever the folder. A second copy on the same machine needs
  `COMPOSE_PROJECT_NAME=another-name` and other ports in its `.env`, or it replaces the containers of the first one.

## When something is wrong

- **`make up` stops with an error about a port.** Another program uses it. Change that port in `.env`.
- **`could not select device driver "nvidia"`.** `COMPOSE_PROFILES=ollama` is set without an NVIDIA GPU, see
  [The model](#the-model).
- **AI requests wait forever.** The service does not see the model: `docker compose logs ai`. Check that the model
  server runs, that `LLM_MODEL` is the exact name from `ollama list` or the provider, and the notes for Linux above.
- **"This is too long for the model".** `LLM_CONTEXT` is smaller than the request. Start a new chat or raise the
  context of the model and `LLM_CONTEXT` together.
- **Something else.** `docker compose ps` shows which service is not healthy, `docker compose logs <service>` why.
