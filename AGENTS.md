# AGENTS.md — карта проекта для ИИ-ассистентов

Этот файл — контекст для нейросетей (opencode, Cursor, Claude Code и др.).
Прочитай его целиком перед любыми правками. Человеческая документация:
`README.md` (запуск и адаптация), `README-DEPLOY.md` (развёртывание).

## 1. Что это

**PostAgent** — Telegram-агент контент-конвейера для канала с онлайн-курсами.
Модуль Go: `postagent` (Go 1.26). Два сценария:

1. **Обычные посты.** Бот читает историю канала (экспорт + live-сбор), стиль
   (задаётся командой `/style`), генерирует черновик поста через LLM
   и присылает владельцу на согласование. Публикация — только по кнопке
   (human-in-the-loop, `AUTO_PUBLISH=false` по умолчанию).
2. **Карточки курсов.** Владелец кидает ссылку на товар с витрины
   (WooCommerce, домен ограничен `SOURCE_DOMAIN`), бот парсит страницу
   **без LLM** (название, цена, описание, обложка, внешняя ссылка автора),
   собирает карточку с кнопкой (`BUTTON_URL`/`BUTTON_TEXT`) и публикует
   в нужную тему форума.

Продукт тиражируемый: клиентские данные (домен витрины, кнопка, форум, темы,
стиль) живут в `.env` и PostgreSQL — **код под нового клиента не меняется**.

## 2. Стек и ключевые факты

- Go 1.26, только stdlib + `jackc/pgx/v5` (PostgreSQL), `gotd/td`
  (чтение зашифрованного экспорта Telegram Desktop), `golang.org/x/net/html`
  (парсинг витрины), `joho/godotenv`. Фреймворков нет: Telegram Bot API
  вызывается своим кодом в `telegram/`.
- LLM: локальная Ollama (OpenAI-совместимый `/v1`, дефолт `qwen2.5:3b`)
  или облачный Anthropic-совместимый API. Выбор — `AI_PROVIDER`,
  реализация за интерфейсом `ports.LLM` (`Complete(ctx, system, user)`).
- PostgreSQL: pgxpool, миграции — `embed` файлов `postgres/*.sql`
  **по порядку имён** (`001_…`, `002_…`), каждая в своей транзакции,
  учёт в таблице `schema_migrations`. Новая миграция = новый файл
  `postgres/006_*.sql`, ничего регистрировать не надо.
- Docker Compose: `postgres`, `migrate`, `seed` (применяет `seed.sql`),
  `ollama`, `model-pull` (качает модель), `app`, `import`
  (profile `setup`, одноразовый импорт истории).
- **Ботов два, и это обязательное ограничение Bot API**: у одного токена
  `getUpdates` может читать только один поллер. `APPROVAL_BOT_TOKEN` —
  бот согласования (личные сообщения владельцу), `BOT_TOKEN` —
  бот-публикатор (админ канала: сбор постов через `ingest.Poller`,
  команда `/bind`, карточки). Если токены совпадают, сбор постов выключен.
- Bot API **не отдаёт историю канала задним числом** — `ingest` собирает
  только новые посты. Прошлая история попадает в БД одним импортом:
  экспорт Telegram Desktop → `cmd/import-export` (расшифровка в `tgx`).
- У ботов не должно быть webhook, с одними токенами должна работать
  только одна копия приложения.

## 3. Карта кода

| Путь | Роль | Когда сюда смотреть |
|---|---|---|
| `main.go` | Сборка: config → БД+миграции → LLM → generate.Service → два бота + poller + health + schedule | добавление сервиса, порядок запуска |
| `config/config.go` | чтение и валидация `.env` | новая переменная окружения |
| `domain/domain.go` | сущности: Post, StyleProfile, Course, Draft (+статусы), TopicRoute, CourseAnalysis | поля сущностей |
| `ports/ports.go` | интерфейсы репозиториев, LLM, Publisher | новое хранилище/фича с БД |
| `postgres/` | миграции `*.sql` + репозитории | схема БД, новые поля |
| `bot/bot.go` | каркас бота: long polling, `recover`, команды, кнопки `pub/rew/rej`, `Publish`, `SendDraft`, `Notify` | новая команда, логика кнопок |
| `bot/menu.go` | главное меню, мастер курса (wizard: link → name → cover, fallback description), `saveCourse` | UX-сценарии |
| `bot/catalog.go` | `createCatalogDraft`: Fetch витрины → скачивание обложки → Course → Draft → предпросмотр | сценарий карточки |
| `bot/price.go` | ввод цены перед публикацией курсового черновика (`pricePending`) | формат цены |
| `bot/topics.go` | определение и привязка тем форума, `/bind`, публикация в тред | темы |
| `bot/covers.go` | сохранение обложек в `COVERS_DIR` | фото |
| `catalog/product.go` | `Options` (SourceDomain/ButtonURL/ButtonText), `IsProductURL`, `Fetch`, `parseDocument` (селекторы WooCommerce), `FormatProduct` (вид карточки), лимиты | смена магазина/вида карточки |
| `catalog/topics.go` | `TopicDefinitions`: slugs, названия, keywords (данные канала) | новые разделы |
| `catalog/hashtags.go` | `topicSemanticTags` + `Hashtags()` — подбор до 2 хэштегов | хэштеги |
| `generate/generate.go` | промпты (system/channel/revise/fix), лимиты текста, `GenerateChannelPost`, `polish` (дочистка HTML), `cleanText` | тон и правила постов |
| `generate/analyze.go` | `AnalyzeCourse` (страница → JSON: описание + 5 названий), `SuggestCourseNames` | мастер курса |
| `client/` | `client.go` (Anthropic-совместимый), `ollama.go` (OpenAI-совместимый) | другой провайдер LLM |
| `history/`, `tgx/`, `cmd/history`, `cmd/import-export` | импорт истории (HTML и зашифрованный экспорт), дедуп | история канала |
| `ingest/ingest.go` | live-сбор постов и реакций в `posts` | что попадает в промпт |
| `schedule/` | парсинг `SCHEDULE` и запуск автогенерации в таймзоне | автопостинг |
| `telegram/` | Bot API: `API` (updates/send/photo/callback), `Publisher` (публикация/редактирование), клавиатуры | низкоуровневая отправка |
| `seed.sql` | начальные данные; в шаблоне закомментированные примеры | темы/стиль без /bind |

## 4. Потоки данных

**Обычный пост:**

```
posts (экспорт + ingest) ──► generate.channelMaterials
   (стиль из style_profiles, топ-посты по Engagement,
    недавние посты, каталог курсов, RandomCover)
        │
        ▼  LLM.Complete(system=channelSystemPrompt, user=материалы)
   черновик: чистка → polish (если HTML невалиден — fixPrompt)
        │
        ▼  Drafts.Create (status=pending) ──► бот согласования:
   [Опубликовать] [Переписать] [Отклонить]  (+ /post, /new, SCHEDULE)
        │
        ▼  Publisher.Publish → SetPublished(message_id)
```

**Карточка курса:**

```
ссылка на товар (только SOURCE_DOMAIN)
   ──► catalog.Options.Fetch: download ≤3МБ → parseDocument
   (h1.product_title; .price с <ins> поверх <del>; .posted_in «Категория:»;
    #tab-description → .bbWrapper; og:image|wp-post-image;
    первая внешняя https-ссылка ≠ домен страницы)
   ──► Course (ButtonURL/ButtonText из Options, дефолт «Купить»)
   ──► FormatProduct (лимит 900 символов, шапка с ценой, футер
        «⏩Сайт» + Hashtags) ──► Draft ──► владелец вводит цену
   ──► DetectTopic (категория → название) ──► publishToSlug:
        topic_routes из БД, иначе /bind, иначе выбор кнопкой
```

## 5. Состояние бота и статусы

`bot.Bot` держит в памяти: `pending` (ждём инструкцию правки), `pricePending`
(ждём цену), `topicPending`+`topicSlug` (ждём выбор/привязку темы), `wizard`
(мастер курса). Черновики: `pending → approved/published/rejected`;
после публикации хранится `message_id` (для `Publisher.Edit`).

Ошибки и все сообщения пользователю — **на русском**, в Telegram-HTML
(только `<b> <i> <u> <s> <code> <pre> <a> <blockquote>`).
Лимиты с запасом: текст 3800 (TG 4096), подпись к фото 950 (TG 1024),
карточка 900, канал-пост ~700, кнопка 30.

## 6. Кукабук частых изменений

| Задача | Где и что менять |
|---|---|
| Новый клиент/канал | только `.env` (токены, ID, `SOURCE_DOMAIN`, `BUTTON_URL`, `BUTTON_TEXT`, `BIND_CHAT_ID`) + `/style` + импорт истории |
| Кнопка под карточкой | `.env`: `BUTTON_URL`, `BUTTON_TEXT` |
| Другая витрина (WooCommerce) | `.env`: `SOURCE_DOMAIN`; поддомены разрешены, «example.ru.evil.com» — нет |
| Витрина не на WooCommerce | селекторы в `catalog/product.go` → `parseDocument` (классы `product_title`, `price`, `tab-description`, `bbWrapper`, `posted_in`, `og:image`) |
| Вид карточки (шапка/футер/лимит) | `catalog/product.go` → `FormatProduct`, `maxPostLen` |
| Новый раздел форума | `catalog/topics.go`: `TopicDefinitions` (slug+keywords) + при желании `catalog/hashtags.go`: `topicSemanticTags[slug]`. Затем `/bind slug` в теме. `ThreadID` в коде не задаётся |
| Тон и правила постов | промпты в `generate/generate.go` (`channelSystemPrompt`, `systemPrompt`, `revisePrompt`, `fixPrompt`) |
| Другая LLM | `.env`: `OLLAMA_MODEL` или `AI_PROVIDER=anthropic` + ключ/модель; новый провайдер = имплементация `ports.LLM` в `client/` |
| Новая команда бота | `bot/bot.go` → `onCommand` (switch) или `onCallback`; тексты меню — `bot/menu.go` |
| Новая env-переменная | `config/config.go` → `Config` + `Load()` (+валидация), `.env.example`, таблица в `README.md` |
| Новое поле в БД | миграция `postgres/006_*.sql` (embed, порядок имён) + репозиторий + `domain/` |
| Автопостинг по расписанию | `.env`: `SCHEDULE=10:00,19:00`; `AUTO_PUBLISH=true` — публикация без подтверждения (опасно, по умолчанию false) |
| Смена таймзоны | `.env`: `TIMEZONE` |

## 7. Соглашения проекта

- Комментарии в коде, доки и сообщения пользователю — на русском.
- Никаких глобальных мутабельных конфигов: всё через env (`config.Load`)
  и поля структур, собираемых в `main.go`.
- Бизнес-логика пакета не знает про HTTP/Telegram: `generate` и `catalog`
  работают с `domain` и `ports`; ботоводство изолировано в `bot` и `telegram`.
- Проверки типов на этапе компиляции: `postgres` проверяет реализацию
  `ports.*` через `var _ ports.X = (*Y)(nil)`.
- `recover()` обязателен в обработчиках апдейтов (бот не должен падать
  от одного кривого сообщения).
- Модель не доверяет ссылки и цены: кнопка и цена берутся кодом
  (`catalog`, `bot/price.go`), промпты запрещают выдумывать факты.
- Новая логика сопровождается тестами: `*_test.go` рядом с кодом,
  без внешних сервисов (LLM не мокается — тестируется чистая логика:
  парсинг, форматирование, меню, промпты-строки).

## 8. Команды

```bash
# проверка и тесты (Go установлен локально)
gofmt -l . && go vet ./... && go test ./...

# тесты без Go — через Docker
docker compose -f docker-compose.dev.yml run --rm dev

# запуск/пересборка
docker compose up -d --build
docker compose logs -f app        # логи
docker compose down               # остановка (БЕЗ -v: -v снесёт тома с данными)

# разовый импорт истории (нужен export/Telegram Export.html)
docker compose run --rm -it import

# бэкап базы
docker compose exec -T postgres pg_dump -U postagent postagent > backup.sql
```

## 9. Опасные места (прочитай, чтобы не сломать)

- `.env`, экспорты Telegram, `data/`, `.telegram/` — **никогда** не коммитить
  и не публиковать (в `.gitignore` уже всё есть).
- Нельзя запускать вторую копию с теми же токенами — Telegram будет отдавать
  апдейты то одной, то другой.
- `BOT_TOKEN` и `APPROVAL_BOT_TOKEN` обязаны быть разными ботами,
  иначе выключится сбор постов канала и `/bind`.
- `publishToSlug` публикует в `topic_routes` (БД) с фолбэком на
  `BindChatID`+`ThreadID`; `thread_id <= 1` — General, туда в форумы
  не публикуем.
- Обложки — локальные файлы (`COVERS_DIR`, пути `file://…`), при переносе
  между машинами том `app_data` нужно сохранять.
- `ingest.Poller` и боты пишут `getUpdates` с offset — не добавляй второй
  поллер на тот же токен.
- Правки в `catalog/topics.go`/`hashtags.go` — данные канала: при тираже
  под клиента меняются slugs+keywords, но не структура функций.
