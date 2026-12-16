-- pgvector и эмбеддинги добавим отдельной миграцией, когда дойдём до ingest/поиска по смыслу.

CREATE TABLE posts (
    id          BIGINT NOT NULL,
    channel_id  BIGINT NOT NULL,
    text        TEXT   NOT NULL,
    posted_at   TIMESTAMPTZ NOT NULL,
    views       INT NOT NULL DEFAULT 0,
    reactions   INT NOT NULL DEFAULT 0,
    forwards    INT NOT NULL DEFAULT 0,
    PRIMARY KEY (channel_id, id)
);
CREATE INDEX posts_recent_idx ON posts (channel_id, posted_at DESC);

CREATE TABLE style_profiles (
    channel_id BIGINT PRIMARY KEY,
    summary    TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE drafts (
    id         BIGSERIAL PRIMARY KEY,
    channel_id BIGINT NOT NULL,
    topic      TEXT NOT NULL,
    text       TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);