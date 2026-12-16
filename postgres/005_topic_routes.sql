CREATE TABLE topic_routes (
    slug      TEXT PRIMARY KEY,
    title     TEXT NOT NULL,
    chat_id   BIGINT NOT NULL,
    thread_id BIGINT NOT NULL
);
