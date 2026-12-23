# How it works

The diagrams show what works now.

## Who talks to whom

```mermaid
flowchart TB
    B["Browser<br/>React, Three.js, Web Worker"]
    N["web<br/>nginx, :3000"]
    G["api<br/>Go, :8080"]
    K["keycloak<br/>accounts and passwords, :8085"]
    P[("postgres<br/>projects, history, queue, wallet")]
    R["rabbitmq"]
    A["ai<br/>Python"]
    O["Ollama<br/>the model, on the machine or in Docker"]
    M["payments<br/>test checkout, :8090"]
    D[("redis<br/>who is in a project, cameras, invite limit")]
    S[("rustfs<br/>S3: texture packs, :9000")]

    B -->|"HTTP: page, /api"| N
    B <-->|"WebSocket /ws"| N
    N -->|"proxies /api and /ws"| G
    G -->|"HTTP: password, sign-up, session checks"| K
    G -->|"SQL"| P
    K -->|"SQL, its own database keycloak"| P
    G -->|"AMQP: request, cancel"| R
    R -->|"AMQP: answer of the model"| G
    R -->|"AMQP: request, cancel"| A
    A -->|"AMQP: answer of the model"| R
    A -->|"HTTP, OpenAI format"| O
    B -->|"opens the checkout page"| M
    M -->|"HTTP webhook signed with HMAC"| G
    G -->|"RESP, pub/sub"| D
    G -->|"S3: pictures of packs"| S
```

| Who | To whom | How | Why |
|---|---|---|---|
| Browser | web (nginx) | HTTP, WebSocket | The page, the API, live updates |
| web | api | HTTP, WebSocket | One address for everything, so CORS is not needed |
| api | keycloak | HTTP | Check a password, create an account, compare sessions every 30 seconds |
| api | postgres | SQL | All data |
| api | redis | RESP | Who is in a project and where their camera is, the limit of 20 invites a minute. Without Redis the map and edits work, only the avatars and the limit are gone |
| api | rabbitmq | AMQP | Give work to the model, get the answer |
| api | rustfs | S3 | Pictures of texture packs: `packs/<id>/textures/<namespace>/<name>.png` and `packs/<id>/pack.png`. The browser gets them through the API and caches them forever, a pack does not change after the upload |
| ai | rabbitmq | AMQP | Take a request, return a build plan |
| ai | Ollama | HTTP | Ask the model |
| payments | api | HTTP | Report a payment |

The browser never talks to Keycloak, Postgres, RabbitMQ or the model directly. `ai` knows nothing about the database
and users: it gets a text and a token limit and returns a plan.

## Login

```mermaid
sequenceDiagram
    participant B as Browser
    participant G as api
    participant K as keycloak
    participant P as postgres
    B->>G: POST /api/auth/login, name and password
    G->>K: check the password
    K-->>G: user id, name, refresh token
    G->>P: create the user if there is none, and a session
    Note over G,P: once per account: welcome tokens and the project Test world
    G-->>B: token of our session
    Note over B: localStorage, sent with every request
    loop every 30 seconds
        G->>K: refresh the tokens of all sessions
        K-->>G: refused: banned, deleted or signed out
        G->>P: delete the session, cancel requests of a banned user
        G-->>B: close the WebSocket
    end
```

The database has only a hash of the session token. A refresh token is useless without the client secret.

## Opening a project

```mermaid
sequenceDiagram
    participant B as Browser
    participant G as api
    participant P as postgres
    B->>G: GET /api/maps/{id}
    G->>P: is there access (map_access), palette, bounds
    G-->>B: palette and list of columns
    B->>G: WebSocket: auth with the token
    B->>G: WebSocket: camera.chunk, chunk of the camera and radius
    loop columns from near to far
        G->>P: sections of the column
        G-->>B: section 16×16×16, binary frame
    end
    Note over B: a Web Worker builds meshes, Three.js draws
```

A new message is sent only when the camera enters another chunk. What was not loaded yet for the old place is canceled.

The mesher joins equal neighbouring faces inside a section into rectangles, the texture repeats on them
(`mesher/mesh.ts`). Only faces of a full block with the same texture and brightness are joined, others stay as they are.
A face never crosses the border of a section, so an edit of a block rebuilds only its section and the neighbours.

Fog is computed in the shader from the horizontal distance to the camera and fully covers everything before the nearest
edge of the loaded chunks (`fogRange` in `chunks.ts`). Height does not count: chunks are loaded in columns.

## An edit

```mermaid
sequenceDiagram
    participant A as Author
    participant G as api
    participant P as postgres
    participant O as Others in the project
    A->>G: POST /api/maps/{id}/edits, command: fill from A to B
    G->>P: begin, lock the row of the map
    Note over G,P: a second edit of this map waits here
    G->>P: read the sections, compute new ones
    G->>P: sections, history before and after, revision + 1
    G->>P: commit
    par everyone who has the map open
        G-->>A: WebSocket: changed sections, edited
        G-->>O: WebSocket: changed sections, edited
    end
    G-->>A: how many blocks have changed
```

- The database first, then the others: nobody sees what was not saved.
- Ready sections are sent, read again, and not the command. The order of delivery does not matter.
- If two people change one block, the last one wins, and the history keeps both edits.

**Undo.** The browser sends the `revision` it has seen. If the map has changed since then, the server answers 409 and the
browser updates the history. Comparing the number of the edit is not enough: numbers are used again after an undo.

## Placed builds

A place on the map is a stack: the ground, builds on it, the higher one was placed or moved later. `map_chunks` keeps
only the top of the stack, so drawing, replacing and exporting know nothing about builds. A group in `map_groups`
remembers its blocks, the ground under each of them and the contents of the chests it has covered.

- **Moving and rotating.** The old place is restored, the new one is remembered. It is one edit and one undo.
- **An edit of a block of a build** stays with it, even a deletion. A block next to it or inside belongs to the ground.
- **Ungrouping.** The blocks become ground, the map looks the same. A build that was lower loses the blocks covered by
  them: their place is gone.
- **Undo.** A row of `map_groups` is the state of a group after the edit with this number, the current one is the last
  before `maps.edit_number`. An undo changes only this number.
- **Two people drag one build.** `placement` changes with every move. Who lets go second gets 409.

## Publications

The owner publishes a version of a project. A publication has its own copy of the file (`publications`, migration 00012),
so it does not change with the project and stays if the project is deleted. It gives nobody access to the project.

- It is viewed without a WebSocket: `/world` returns the palette and all sections at once, in the same frame format. There
  are no edits at all, so no separate read-only access is needed. A map of 875 sections takes 200 KB after gzip.
- In the browser it is the same `World`, but sections come from `LoadedChunks` (`world/published.ts`) and not from
  `ChunkSocket`. A build of up to 2000 sections is shown whole, without render distance and fog. A larger one is shown
  around the camera, as in a project.
- The browser of the author takes the picture from the current view, so it may have edits newer than the version.
- A copy is an ordinary new project from the same file. `maps.copied_from` remembers where it is from.
- An unpublished one loses its file and picture, but the row stays: copies show whose build it was.

## Generation

```mermaid
sequenceDiagram
    participant B as Browser
    participant G as api
    participant P as postgres
    participant R as rabbitmq
    participant A as ai
    participant O as Ollama
    B->>G: POST /api/maps/{id}/chats, text of the request
    G->>P: reserve tokens of the author, put the request into the queue
    G-->>B: WebSocket: queue
    Note over G,P: the queue lives in Postgres and can be reordered
    G->>R: generation.requests, only when the model is free
    R->>A: request and token limit
    Note over A: finds saved builds by the words of the request (plan-blocks library)
    loop up to three attempts
        A->>O: prompt, schema and examples, up to three matching saved builds
        O-->>A: plan in JSON
        Note over A: checked against the schema, then built with the code of the API (plan-blocks):<br/>parts up to 3 blocks too high are lowered,<br/>other floating parts and build errors go back to the model
    end
    A->>R: generation.results
    R->>G: plan
    G->>P: plan, charge tokens, release the rest of the reservation
    G-->>B: WebSocket: queue and wallet
    B->>G: GET /api/generations/{id}/blocks
    G-->>B: blocks computed from the plan
    B->>G: POST /api/maps/{id}/place
    Note over G: an ordinary edit from here
```

**Library of builds.** Saved builds are in `services/api/internal/library/builds`: `.litematic` files and
`library.json` with a description, words to search by, materials that can be replaced and a slice that can be repeated.
Go embeds them into `api` and `plan-blocks`, so the service and the API draw a build in the same way. The plan part
`template` places a build whole: `facing` rotates it, `repeat` copies the slice, `materials` replaces blocks. The `ai`
service looks for builds by the words of the request and of the previous request in the chat: another form of a word
matches too (tower, towers), and a rare word weighs more. At most three found builds go into the prompt, with their
description and an example. If nothing is found, the model sees neither the descriptions nor the `template` part, and
the prompt is the same as without a library.

## Who can do what

There is one access rule, the view `map_access`: the owner of a project and its members.

| | Owner | Editor | Others |
|---|---|---|---|
| Open, edit, undo, export | yes | yes | no, the project does not exist for them (404) |
| Start their own chat | yes | yes | no |
| Read a chat of another person, place its builds | yes | yes | no |
| Write in a chat of another person or delete it | no | no | no |
| Rate an answer in a chat of another person | no | no | no |
| Rename the project | yes | no | no |
| Delete the project | yes | no | no |
| Invite and remove people | yes | no, but can leave | no |

The author of a chat pays. If they are removed from the project, their requests in it are canceled and the reserved
tokens come back.

**Deleting a chat.** Only its author can. The rows stay with `chats.deleted_at` (migration 00013), as with a project: the
token ledger refers to the answers. The chat disappears for everyone, its builds can no longer be viewed or placed, and
those already placed stay on the map. Unfinished requests are canceled and their reservation comes back, paid ones stay
paid.

**Deleting a project.** Blocks, history, files, members and invites are erased, unfinished requests are canceled. The row
of the project with `deleted_at` and the chats stay: the token ledger refers to them and cannot be changed. The view
`map_access` does not show such projects, so for everyone they are simply gone.

## Invites

```mermaid
sequenceDiagram
    actor A as Owner
    participant G as api
    participant D as redis
    participant K as keycloak
    participant P as postgres
    actor B as Invited
    A->>G: POST /api/maps/{id}/invites, exact name
    G->>D: at most 20 attempts a minute
    G->>K: is there such an account and is it not blocked
    G->>P: invite for 24 hours
    G-->>B: WebSocket: access, if online
    B->>G: GET /api/invites, also at every login
    B->>G: POST /api/invites/{id}/accept
    G->>P: delete the invite, add the member
    G-->>A: WebSocket: access
```

The name is looked up in Keycloak: it knows who was renamed, blocked or has never logged in yet.

## Data

```mermaid
erDiagram
    users ||--o{ sessions : "login"
    users ||--o{ maps : "owner"
    users ||--o{ map_members : "editor"
    maps ||--o{ map_members : ""
    maps ||--o{ map_invites : "wait for an answer"
    users ||--o{ map_invites : "invited"
    maps ||--o{ map_chunks : "blocks now"
    maps ||--o{ map_edits : "history"
    map_edits ||--o{ map_edit_chunks : "before and after"
    map_edits ||--o{ map_groups : "builds after an edit"
    maps ||--o{ map_versions : ".litematic files"
    maps ||--o{ chats : ""
    users ||--o{ chats : "author"
    chats ||--o{ generations : "requests and plans"
    users ||--o{ wallet_entries : "token ledger"
    users ||--o{ payments : ""
```

## Redis

It keeps what changes often and is not a pity to lose.

```mermaid
sequenceDiagram
    actor A as Anna
    participant G as api
    participant D as redis
    actor B as Boris
    A->>G: WebSocket: camera.move, up to 10 times a second
    G->>D: HSETEX project:{id}:online, expires in 30 seconds
    G->>D: PUBLISH project:{id}:presence
    D-->>G: to all copies of api
    G-->>B: WebSocket: peers, only the last pose
    Note over B: the camera moves smoothly to the new point
    A--xG: closes the tab
    G->>D: HDEL and PUBLISH left
    G-->>B: WebSocket: peers, left
```

- **`project:{id}:online`** has the last pose of every connection, someone who has just entered reads it. The entry is
  prolonged every 10 seconds. If `api` crashes, it expires by itself, and browsers forget the person after 30 seconds too.
- **A slow client** does not collect a queue: poses in between are skipped, the last one always arrives.
- **`limit:invite:{user}`** counts invites within a minute.

Cameras also reach people on another copy of `api`. Edits are sent only by the copy that has accepted them, so several
copies would need pub/sub for them too. Users, invites, chunks and history stay in Postgres.
