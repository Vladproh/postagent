CREATE TABLE courses (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',   -- о чём курс и для кого (идёт в промпт)
    cover_url   TEXT NOT NULL DEFAULT '',   -- https-ссылка на обложку
    button_url  TEXT NOT NULL DEFAULT '',
    button_text TEXT NOT NULL DEFAULT '',
    chat_id     BIGINT,                      -- группа по умолчанию
    thread_id   BIGINT                       -- тема по умолчанию
);

-- Bot API не отдаёт названия тем, поэтому храним соответствие сами.
CREATE TABLE topics (
    chat_id   BIGINT NOT NULL,
    thread_id BIGINT NOT NULL,
    name      TEXT NOT NULL,
    course_id BIGINT REFERENCES courses(id),
    PRIMARY KEY (chat_id, thread_id)
);

ALTER TABLE drafts
    ADD COLUMN thread_id   BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN course_id   BIGINT REFERENCES courses(id),
    ADD COLUMN button_text TEXT NOT NULL DEFAULT '',
    ADD COLUMN button_url  TEXT NOT NULL DEFAULT '',
    ADD COLUMN cover_url   TEXT NOT NULL DEFAULT '',
    ADD COLUMN message_id  BIGINT;           -- после публикации, нужен для Edit