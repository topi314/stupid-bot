-- name: UpsertChannel :exec
INSERT INTO discord_channels (id, guild_id, name, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (id) DO UPDATE
    SET guild_id   = EXCLUDED.guild_id,
        name       = EXCLUDED.name,
        updated_at = now();

-- name: ListChannels :many
SELECT *
FROM discord_channels
WHERE id = ANY (sqlc.arg('ids')::BIGINT[]);

-- name: UpsertGuild :exec
INSERT INTO discord_guilds (id, name, icon_url, updated_at)
VALUES ($1, $2, $3, now())
ON CONFLICT (id) DO UPDATE
    SET name       = EXCLUDED.name,
        icon_url   = EXCLUDED.icon_url,
        updated_at = now();

-- name: ListGuilds :many
SELECT *
FROM discord_guilds
WHERE id = ANY (sqlc.arg('ids')::BIGINT[]);
