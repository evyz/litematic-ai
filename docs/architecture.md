# Как всё устроено

Схемы показывают то, что работает сейчас. Запланированное отмечено отдельно.

## Кто к кому обращается

```mermaid
flowchart TB
    B["Браузер<br/>React, Three.js, Web Worker"]
    N["web<br/>nginx, :3000"]
    G["api<br/>Go, :8080"]
    K["keycloak<br/>аккаунты и пароли, :8085"]
    P[("postgres<br/>проекты, история, очередь, кошелёк")]
    R["rabbitmq"]
    A["ai<br/>Python"]
    O["Ollama<br/>модель, на Windows или в Docker"]
    M["payments<br/>тестовая оплата, :8090"]
    D[("redis<br/>кто в проекте, камеры, лимит приглашений")]

    B -->|"HTTP: страница, /api"| N
    B <-->|"WebSocket /ws"| N
    N -->|"проксирует /api и /ws"| G
    G -->|"HTTP: пароль, регистрация, проверка сессий"| K
    G -->|"SQL"| P
    K -->|"SQL, своя база keycloak"| P
    G -->|"AMQP: запрос, отмена"| R
    R -->|"AMQP: ответ модели"| G
    R -->|"AMQP: запрос, отмена"| A
    A -->|"AMQP: ответ модели"| R
    A -->|"HTTP, формат OpenAI"| O
    B -->|"открывает страницу оплаты"| M
    M -->|"HTTP webhook с подписью HMAC"| G
    G -->|"RESP, pub/sub"| D
```

| Кто | К кому | Как | Зачем |
|---|---|---|---|
| Браузер | web (nginx) | HTTP, WebSocket | Страница, API, живые обновления |
| web | api | HTTP, WebSocket | Один адрес для всего, поэтому не нужен CORS |
| api | keycloak | HTTP | Проверить пароль, создать аккаунт, раз в 30 секунд сверить сессии |
| api | postgres | SQL | Все данные |
| api | redis | RESP | Кто в проекте и где его камера, лимит приглашений: 20 в минуту. Без Redis карта и правки работают, нет только аватарок и лимита |
| api | rabbitmq | AMQP | Отдать работу модели, получить ответ |
| ai | rabbitmq | AMQP | Взять запрос, вернуть план постройки |
| ai | Ollama | HTTP | Спросить модель |
| payments | api | HTTP | Сообщить об оплате |

Браузер не обращается напрямую к Keycloak, Postgres, RabbitMQ и модели. `ai` не знает о базе и пользователях:
получает текст и лимит токенов, возвращает план.

## Вход

```mermaid
sequenceDiagram
    participant B as Браузер
    participant G as api
    participant K as keycloak
    participant P as postgres
    B->>G: POST /api/auth/login, имя и пароль
    G->>K: проверить пароль
    K-->>G: id пользователя, имя, refresh-токен
    G->>P: создать пользователя, если его нет, и сессию
    G-->>B: токен нашей сессии
    Note over B: localStorage, уходит с каждым запросом
    loop раз в 30 секунд
        G->>K: обновить refresh-токены всех сессий
        K-->>G: отказ: бан, удаление или выход
        G->>P: удалить сессию, отменить запросы забаненного
        G-->>B: закрыть WebSocket
    end
```

В базе лежит только хеш токена сессии. Refresh-токен без секрета клиента бесполезен.

## Открыли проект

```mermaid
sequenceDiagram
    participant B as Браузер
    participant G as api
    participant P as postgres
    B->>G: GET /api/maps/{id}
    G->>P: есть ли доступ (map_access), палитра, границы
    G-->>B: палитра и список колонок
    B->>G: WebSocket: auth с токеном
    B->>G: WebSocket: camera.chunk, чанк камеры и радиус
    loop колонки от ближних к дальним
        G->>P: секции колонки
        G-->>B: секция 16×16×16, двоичный кадр
    end
    Note over B: Web Worker собирает меши, Three.js рисует
```

Новое сообщение приходит, только когда камера перешла в другой чанк. Недогруженное для старого места отменяется.

## Правка

```mermaid
sequenceDiagram
    participant A as Автор
    participant G as api
    participant P as postgres
    participant O as Остальные в проекте
    A->>G: POST /api/maps/{id}/edits, команда: залить от A до B
    G->>P: begin, заблокировать строку карты
    Note over G,P: вторая правка этой карты ждёт здесь
    G->>P: прочитать секции, посчитать новые
    G->>P: секции, запись истории, до и после, revision + 1
    G->>P: commit
    par всем, у кого открыта карта
        G-->>A: WebSocket: изменённые секции, edited
        G-->>O: WebSocket: изменённые секции, edited
    end
    G-->>A: сколько блоков изменилось
```

- Сначала база, потом рассылка: никто не увидит того, что не сохранилось.
- Шлём не команду, а готовые секции, прочитанные заново. Порядок доставки не важен.
- Если двое меняют один блок, побеждает последний, в истории остаются обе правки.

**Отмена.** Браузер присылает `revision`, которую видел. Если карту успели изменить, сервер отвечает 409, а браузер
обновляет историю. Сравнивать номер правки мало: после отмены номера используются заново.

## Генерация

```mermaid
sequenceDiagram
    participant B as Браузер
    participant G as api
    participant P as postgres
    participant R as rabbitmq
    participant A as ai
    participant O as Ollama
    B->>G: POST /api/maps/{id}/chats, текст запроса
    G->>P: бронь токенов автора, запрос в очередь
    G-->>B: WebSocket: queue
    Note over G,P: очередь живёт в Postgres, её можно переставлять
    G->>R: generation.requests, только когда модель свободна
    R->>A: запрос и лимит токенов
    loop до трёх попыток
        A->>O: промпт, схема и примеры
        O-->>A: план в JSON
        Note over A: проверка по схеме, ошибка уходит модели
    end
    A->>R: generation.results
    R->>G: план
    G->>P: план, списание токенов, остаток брони вернуть
    G-->>B: WebSocket: queue и wallet
    B->>G: GET /api/generations/{id}/blocks
    G-->>B: блоки, посчитанные из плана
    B->>G: POST /api/maps/{id}/place
    Note over G: дальше обычная правка
```

## Кто что может

Правило доступа одно, представление `map_access`: владелец проекта и его участники.

| | Владелец | Редактор | Остальные |
|---|---|---|---|
| Открыть, править, отменять, экспортировать | да | да | нет, проект для них не существует (404) |
| Начать свой чат | да | да | нет |
| Читать чужой чат, ставить его постройки | да | да | нет |
| Писать в чужой чат | нет | нет | нет |
| Удалить проект | да | нет | нет |
| Приглашать и убирать людей | да | нет, но может уйти сам | нет |

Платит автор чата. Если его убрали из проекта, его запросы в этом проекте отменяются, а бронь токенов возвращается.

**Удаление проекта.** Блоки, история, файлы, участники и приглашения стираются, незаконченные запросы отменяются.
Строка проекта с `deleted_at` и чаты остаются: на них ссылается журнал токенов, который нельзя менять. Представление
`map_access` такие проекты не показывает, поэтому для всех они просто пропадают.

## Приглашение

```mermaid
sequenceDiagram
    actor A as Владелец
    participant G as api
    participant D as redis
    participant K as keycloak
    participant P as postgres
    actor B as Приглашённый
    A->>G: POST /api/maps/{id}/invites, точный ник
    G->>D: не больше 20 попыток в минуту
    G->>K: есть ли такой аккаунт и не заблокирован ли он
    G->>P: приглашение на 24 часа
    G-->>B: WebSocket: access, если он в сети
    B->>G: GET /api/invites, так же при каждом входе
    B->>G: POST /api/invites/{id}/accept
    G->>P: удалить приглашение, добавить участника
    G-->>A: WebSocket: access
```

Ник ищется в Keycloak: он знает о переименованных, заблокированных и тех, кто ещё ни разу не входил.

## Данные

```mermaid
erDiagram
    users ||--o{ sessions : "вход"
    users ||--o{ maps : "владелец"
    users ||--o{ map_members : "редактор"
    maps ||--o{ map_members : ""
    maps ||--o{ map_invites : "ждут ответа"
    users ||--o{ map_invites : "приглашённый"
    maps ||--o{ map_chunks : "блоки сейчас"
    maps ||--o{ map_edits : "история"
    map_edits ||--o{ map_edit_chunks : "до и после"
    maps ||--o{ map_versions : "файлы .litematic"
    maps ||--o{ chats : ""
    users ||--o{ chats : "автор"
    chats ||--o{ generations : "запросы и планы"
    users ||--o{ wallet_entries : "журнал токенов"
    users ||--o{ payments : ""
```

## Redis

Нужен для того, что часто меняется и что не жалко потерять.

```mermaid
sequenceDiagram
    actor A as Анна
    participant G as api
    participant D as redis
    actor B as Борис
    A->>G: WebSocket: camera.move, до 10 раз в секунду
    G->>D: HSETEX project:{id}:online, срок 30 секунд
    G->>D: PUBLISH project:{id}:presence
    D-->>G: всем копиям api
    G-->>B: WebSocket: peers, только последнее положение
    Note over B: камера плавно едет к новой точке
    A--xG: закрыла вкладку
    G->>D: HDEL и PUBLISH left
    G-->>B: WebSocket: peers, left
```

- **`project:{id}:online`** хранит последнее положение каждого соединения, его читает тот, кто только что вошёл.
  Каждые 10 секунд запись продлевается. Если `api` упал, она исчезнет сама, и браузеры тоже забудут человека через 30 секунд.
- **Медленный клиент** не копит очередь: промежуточные положения пропускаются, последнее доходит всегда.
- **`limit:invite:{user}`** считает приглашения за минуту.

Камеры дойдут и до людей на другой копии `api`. Правки пока рассылает та копия, которая их приняла, поэтому для
нескольких копий их тоже надо перевести на pub/sub. Пользователи, приглашения, чанки и история остаются в Postgres.
