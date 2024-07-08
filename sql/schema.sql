CREATE TABLE IF NOT EXISTS notes
(
    id         BIGSERIAL PRIMARY KEY,
    name       VARCHAR(255) NOT NULL UNIQUE,
    content    TEXT         NOT NULL,
    guild_id   varchar(255) NOT NULL,
    channel_id varchar(255) NOT NULL,
    user_id    varchar(255) NOT NULL,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS counters
(
    id    BIGSERIAL PRIMARY KEY,
    count BIGINT DEFAULT 0
);