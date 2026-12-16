# Развёртывание через GitHub и Docker

Этот вариант поднимает приложение, PostgreSQL и локальную Ollama. Облачная подписка и API-кредиты не нужны. Модель `qwen2.5:3b` скачивается один раз внутри Docker.

## Требования

- Компьютер с Docker Desktop (Windows/macOS) или Docker + Compose (Linux).
- Интернет при первом запуске для скачивания образов и модели.
- Рекомендуется 8 ГБ RAM и 10 ГБ свободного места.
- Доступ к `api.telegram.org`.

## 1. Публикация кода на GitHub

Репозиторий лучше сделать приватным. Файлы `.env`, экспорты, обложки и сессии в `.gitignore` не попадают.

Пример команд на текущем компьютере:

```bash
git init
git add .
git commit -m "Telegram course and post agent"
git branch -M main
git remote add origin https://github.com/ВАШ_АККАУНТ/ВАШ_РЕПОЗИТОРИЙ.git
git push -u origin main
```

## 2. Установка на новом компьютере

```bash
git clone https://github.com/ВАШ_АККАУНТ/ВАШ_РЕПОЗИТОРИЙ.git
cd ВАШ_РЕПОЗИТОРИЙ
```

Скопируйте пример конфигурации:

- Windows: `copy .env.example .env`
- macOS/Linux: `cp .env.example .env`

Заполните `.env`:

- `BOT_TOKEN` — бот курсов и публикации;
- `APPROVAL_BOT_TOKEN` — отдельный бот согласования постов;
- `OWNER_CHAT_ID` — Telegram ID человека, который получает черновики;
- `CHAT_ID` — основной канал обычных постов;
- `POSTGRES_PASSWORD` — локальный пароль базы;
- `SOURCE_DOMAIN`, `BUTTON_URL`, `BUTTON_TEXT`, `BIND_CHAT_ID` — витрина карточек и форум (подробности в README.md).

Пароль базы должен совпадать в `POSTGRES_PASSWORD` и `DATABASE_URL`. Для Docker `OLLAMA_BASE_URL` остаётся `http://ollama:11434/v1`, а `OLLAMA_API_KEY=ollama` — нормальная техническая заглушка.

## 3. Запуск

```bash
docker compose up -d --build
```

При первом запуске Docker автоматически:

1. поднимает PostgreSQL;
2. применяет миграции;
3. применяет `seed.sql` (в шаблоне он пустой: темы удобнее привязывать командой `/bind`);
4. запускает Ollama и скачивает модель;
5. запускает бота.

Первый запуск может занять 10–30 минут в зависимости от сети и компьютера. Посмотреть логи:

```bash
docker compose logs -f app
```

Проверить контейнеры:

```bash
docker compose ps
```

Health-check приложения: `http://localhost:8080/healthz` должен отвечать `ok`.

## 4. Импорт старой истории (один раз)

Создайте в корне проекта папку `export` и положите туда содержимое экспорта Telegram так, чтобы файл находился здесь:

```text
export/Telegram Export.html
export/data/...
```

Затем:

```bash
docker compose run --rm -it import
```

Пароль экспорта вводится локально и нигде не сохраняется. Тексты и фотографии попадут в Docker-тома. Повторный импорт не создаёт дублей.

Если папка называется иначе, задайте в `.env`:

```env
EXPORT_DIR=./моя-папка-экспорта
```

## 5. Проверка работы

- Откройте бота `BOT_TOKEN`: `/start` → «Выложить курс» → ссылка на товар → проверка карточки → цена → публикация в нужную тему.
- Откройте бота `APPROVAL_BOT_TOKEN`: `/start` → «Создать пост» → проверка → публикация.
- Сначала убедитесь, что `AUTO_PUBLISH=false`.

## Ежедневное использование

Запуск после перезагрузки:

```bash
docker compose up -d
```

Остановка:

```bash
docker compose down
```

Обновление кода:

```bash
git pull
docker compose up -d --build
```

Локальные тома `pgdata`, `app_data` и `ollama` при этом сохраняются. Не используйте `docker compose down -v`, если не хотите удалить данные.

## Важные правила

- Одновременно должна работать только одна копия приложения с этими Telegram-токенами. Перед запуском на новом компьютере остановите старую копию.
- Не публикуйте `.env`, пароли, экспорт Telegram и папки сессий.
- Для обычных постов нужен доступ к Telegram API и работающий Docker.
- Если Telegram недоступен у провайдера, используйте VPN или заполните `HTTPS_PROXY` в `.env`.
- Чтобы сменить локальную модель, измените `OLLAMA_MODEL` и выполните `docker compose up -d` — новая модель скачается автоматически.

## Бэкап базы

```bash
docker compose exec -T postgres pg_dump -U postagent postagent > backup.sql
```
