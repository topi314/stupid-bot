-- Names of the channels and servers the bot was used in. A user-installed bot can't look them up later, so it
-- remembers what Discord sends with each interaction.
CREATE TABLE discord_channels
(
    id         BIGINT PRIMARY KEY,
    guild_id   BIGINT      NOT NULL DEFAULT 0,
    name       TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE discord_guilds
(
    id         BIGINT PRIMARY KEY,
    name       TEXT        NOT NULL,
    icon_url   TEXT        NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
