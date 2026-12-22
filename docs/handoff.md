# Передача проекта

Состояние на 20 декабря 2026 и как переехать на другой компьютер. Правила работы в [CLAUDE.md](../CLAUDE.md).

## Где остановились

Сделано: импорт и экспорт `.litematic`, редактор с историей и отменой, версии, AI-генерация через очередь,
тестовый кошелёк, Keycloak, совместная работа (участники, приглашения, камеры и аватарки, авторы правок),
удаление проектов. Подробно в [todo.md](todo.md).

**Перенос постройки** сделан, в три части:

1. **Сервер. Готово**, коммит `fbc7fde`. Поставленная из чата постройка становится группой (`map_groups`,
   миграция 00010). API: список групп, группа под блоком, её блоки, перенос с поворотом, разгруппировка,
   удаление. То, что было под постройкой, возвращается, сундуки тоже. Каждое действие это одна правка и одна
   отмена. Устройство описано в [architecture.md](architecture.md), раздел «Поставленные постройки», эндпоинты
   в README. Постройки, поставленные до этого, остаются обычными блоками.
2. **Редактор. Готово.** Инструмент «Builds» (клавиша `5`): клик выбирает постройку, синяя рамка отмечает её
   место, призрак идёт за курсором, `R` поворачивает, `Esc` отменяет, клик ставит. Внизу кнопки «Ungroup» и
   «Delete». На 409 и 404 редактор пишет, что постройку уже передвинули или убрали, и отпускает её. Код в
   `apps/web/src/features/editor/use-editor.ts` (`Placing`, `hold`, `changeHeld`).
3. **Занятость. Готово.** Взяв постройку, клиент шлёт по WebSocket `hold` с её id и рамкой, `null` когда отпустил.
   Сервер кладёт это в запись присутствия (`holding`) в Redis рядом с камерой. Остальные видят рамку цвета
   этого человека, а их клик по постройке отвечает «… is moving this build now». Если вкладку закрыли или `api`
   упал, занятость пропадает вместе с присутствием. 409 по `placement` остаётся страховкой.

**Подсказки и публичный профиль.** Браузерные `title` заменены на Tooltip из shadcn (`components/hint.tsx`).
В профиле переключатель «Show spent tokens» (`users.show_spending`, миграция 00011, по умолчанию выключен).
Страница `/u/:name` открывает чужой профиль, API `GET /api/users/{name}`: имя, а если владелец разрешил, то всего
потрачено и календарь. Баланс и история туда не попадают никогда. Имена участников в окне Share ведут на профили.

**Производительность.** Одинаковые грани соседних блоков объединяются, треугольников втрое меньше. Цифры в README,
раздел «Performance», отчёт с картинками в `docs/performance/index.html` (на английском). Туман скрывает край
загруженных чанков, выключается в настройках просмотра. LOD, скорее всего, не нужен: вся карта рисуется за 1,7 мс.

**Сообщество. Готово:**

- **Сервер.** Публикация версии, лента, просмотр, скачивание, копия к себе, снятие. Устройство в
  [architecture.md](architecture.md), раздел «Публикации», эндпоинты в README, тест `TestPublicationsPostgres`.
- **Интерфейс.** Кнопка публикации у версии во вкладке «Versions», картинка снимается с текущего вида. Лента
  `/community`, просмотр `/community/:id`, постройки автора в `/u/:name`, в копии подписано, чья она.
- Не решено: лайки, жалобы, модерация.

**Мелочи. Готово:** переименование проекта владельцем (`PATCH /api/maps/{id}`, у остальных имя обновляется сразу),
маленькое превью постройки в ответе чата, удаление чата автором (тест `TestDeleteChatPostgres`).
Тесты на GitHub: `.github/workflows/test.yml`, те же проверки, что `make test`, тремя параллельными задачами
(Go с базой, веб со сборкой, AI-сервис). Запускаются на каждый push в `main` и на pull request.

**Проверка постройки в AI-сервисе.** После проверки по схеме сервис собирает блоки тем же кодом, что API
(`plan-blocks` из `services/api/cmd/blocks`, лежит в образе `ai`). Висящие части (`Blueprint.Problems`, с номерами
частей и координатами) и ошибки сборки уходят модели, она исправляет план, всего до трёх попыток. Если исправить
не вышло, пользователь получает последний план, который собирается, хоть и с висящими частями.

**Журнал генераций.** Колонка `generations.log` (миграция 00014): каждый ответ модели со временем, токенами и
причиной отказа, отклонённые ответы ещё и с текстом (до 2000 символов). Смотреть: `make generations`, одна
генерация: `make generations ARGS=<начало id>`. Пользователям журнал не отдаётся.

**Оценка построек.** Автор чата ставит готовому ответу 👍 или 👎 (`PUT /api/generations/{id}/rating`, колонки
`rating` и `rated_at`, миграция 00015), остальные только видят оценку. `make generations ARGS=rated` выгружает оценённые
запросы в `services/ai/evals/rated.json` (не в git), продолжение чата идёт как `then` после прошлого запроса.
`make evals ARGS="--only rated"` гоняет их, только с общими проверками.

**Текстурпаки (в работе).** Решено: стандартный пак Minecraft 1.13+ (`.zip` или `.jar` игры), сервер оставляет
только `assets/*/textures/block/*.png`, хранит в Postgres. Пак выбирает каждый пользователь для себя. Публикация в
сообществе (вкладка «Textures») с галочкой «у меня есть права на эти текстуры», без проверки, что это пак игры.
Шаги: 1 клиент, 2 API загрузки, 3 выбор в настройках, 4 сообщество, 5 свободный пак по умолчанию, 6 доки.
Шаг 1 готов: `setTexturePack` в `world/render/textures.ts`, порядок «выбранный пак → пак из `apps/web/assets` →
заглушка», размер слоя по самой широкой текстуре (16–128), открытые карты меняют текстуры без пересборки чанков.
Шаг 2 готов: картинки в RustFS (S3, сервис `rustfs` в compose, MinIO закрыт в апреле 2026), описание в таблице
`texture_packs` (миграция 00016). `internal/pack` разбирает `.zip` и `.jar` (корень по `pack.mcmeta`, только
`assets/*/textures/block/*.png` и `pack.png`, ширина до 512), `internal/files` работает с S3 через `minio-go`.
Не больше 20 паков у пользователя, загрузка до 100 МБ (в nginx отдельный лимит для `/api/packs`). `scripts/copy-env.sh`
теперь дописывает в существующий `.env` новые настройки из примера. Тестовый пак `test-32x` у пользователя test.
Шаг 3 готов: в настройках вида строка «Texture pack» открывает окно паков (`features/packs`): загрузить, выбрать,
удалить. Выбор хранится в `users.texture_pack_id` (миграция 00017, `PUT /api/settings/texture-pack`), после входа
`useChosenTexturePack` включает его на всех устройствах.
Шаг 4 готов: пак публикуется из окна паков (значок глобуса, галочка «I made these textures or have the rights to
share them»), вкладка «Textures» в сообществе (`?tab=textures`) и раздел «Texture packs» в профиле, кнопка «Use».
Миграция 00018: `published_seq` (порядок ленты и курсор) и `published_at`. Снятие с публикации сбрасывает выбор
у всех, кроме автора. Чужой пак можно выбрать, только пока он опубликован. Шаг 5 готов: встроенные текстуры —
Pixel Perfection CE (github.com/Athemis/PixelPerfectionCE, коммит `28e38ca`, Minecraft 1.16.2, CC BY-SA 4.0),
922 картинки блоков в `apps/web/assets/minecraft/textures/block`, без изменений, авторство в
`apps/web/assets/README.md` и в окне паков. Блоки новее 1.16 получают сгенерированные текстуры. Текстуры
закрыты в todo.

Дальше по [todo.md](todo.md): улучшение AI (нужны постройки
владельца, см. [builds.md](builds.md)), мелочи, README и видео, посты.

## Переезд

В git нет базы и файлов `.env`. Их нужно перенести вручную, например через флешку или AirDrop.
Пушить их нельзя: там пароли.

### На старом компьютере (Windows, PowerShell, Docker запущен)

```powershell
docker compose up -d --no-build --wait postgres
```

```powershell
docker compose exec -T postgres sh -c 'pg_dump -U $POSTGRES_USER -Fc -d $POSTGRES_DB -f /tmp/litematic.dump && pg_dump -U $POSTGRES_USER -Fc -d keycloak -f /tmp/keycloak.dump'
```

```powershell
mkdir backup; docker compose cp postgres:/tmp/litematic.dump backup/; docker compose cp postgres:/tmp/keycloak.dump backup/
```

Перенести на новый компьютер:
- `backup/litematic.dump`: проекты, история, чаты, баланс;
- `backup/keycloak.dump`: аккаунты и пароли;
- `.env` и `services/api/.env`.

`.env` нужен именно старый: в базе Keycloak записаны старый секрет клиента (`KEYCLOAK_CLIENT_SECRET`) и пароль
админа. С новыми значениями API не сможет войти в Keycloak.

### На Mac

Нужны Docker Desktop, Git, `make` (`xcode-select --install`), Node 24 для `make test`, Go 1.27 для
`make api`, Ollama для генераций.

```
git clone https://github.com/evyz/litematic-ai.git && cd litematic-ai
```

Положить `.env` в корень, `services/api/.env` на место, дампы в `backup/`. Затем:

```
docker compose up -d --wait postgres
docker compose run --rm keycloak-db
docker compose cp backup/litematic.dump postgres:/tmp/
docker compose cp backup/keycloak.dump postgres:/tmp/
docker compose exec postgres sh -c 'pg_restore -U $POSTGRES_USER --no-owner -d $POSTGRES_DB /tmp/litematic.dump && pg_restore -U $POSTGRES_USER --no-owner -d keycloak /tmp/keycloak.dump'
make up
```

Восстанавливать нужно до первого `make up`, пока базы пустые. Если `make up` уже был, удалить данные
(`docker compose down -v`, это сотрёт всё в Docker этого проекта) и повторить.

Проверить: войти как `test`, открыть проекты (их должно быть 19), баланс как раньше.

### Модель

Ollama из compose требует NVIDIA, на Mac его не включаем. Ollama ставится на сам Mac и работает на Apple
Silicon. В `.env` уже стоит нужное: `COMPOSE_PROFILES=` пустой и `LLM_BASE_URL=http://host.docker.internal:11434/v1`.

```
ollama pull qwen3.5:9b
```

`LLM_CONTEXT` должен совпадать с контекстом модели: `ollama ps` показывает его, пока модель загружена. Сейчас
стоит 4096.

### Отличия от Windows

- На Windows старый buildx не собирал образы через compose, поэтому собирали `docker build` по одному.
  На Mac должен работать обычный `make up`.
- Образы для Apple Silicon (arm64) собираются из тех же Dockerfile, все базовые образы это поддерживают.
- Результаты evals (`services/ai/evals/results/`) в git не хранятся. Если нужны, перенести вручную.
