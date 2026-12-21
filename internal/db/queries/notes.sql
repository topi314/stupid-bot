-- name: CreateNote :one
INSERT INTO notes (name, content, guild_id, channel_id, user_id)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetNoteByName :one
SELECT *
FROM notes
WHERE name = $1;

-- name: ListNotes :many
SELECT *
FROM notes
WHERE (sqlc.narg('guild_id')::BIGINT IS NULL OR guild_id = sqlc.narg('guild_id'))
  AND (sqlc.narg('channel_id')::BIGINT IS NULL OR channel_id = sqlc.narg('channel_id'))
  AND (sqlc.narg('user_id')::BIGINT IS NULL OR user_id = sqlc.narg('user_id'))
ORDER BY name;

-- name: SearchNotes :many
SELECT *
FROM notes
WHERE (sqlc.narg('name')::TEXT IS NULL OR name = sqlc.narg('name'))
  AND (sqlc.narg('content')::TEXT IS NULL OR content = sqlc.narg('content'))
  AND (sqlc.narg('guild_id')::BIGINT IS NULL OR guild_id = sqlc.narg('guild_id'))
  AND (sqlc.narg('channel_id')::BIGINT IS NULL OR channel_id = sqlc.narg('channel_id'))
  AND (sqlc.narg('user_id')::BIGINT IS NULL OR user_id = sqlc.narg('user_id'))
ORDER BY name;

-- name: DeleteNoteByName :exec
DELETE
FROM notes
WHERE name = $1;

-- name: SearchNoteNames :many
SELECT name
FROM notes
WHERE name ILIKE sqlc.arg('prefix')::TEXT || '%'
ORDER BY name
LIMIT 25;

-- name: GetNote :one
SELECT *
FROM notes
WHERE id = $1;

-- name: UpdateNote :one
UPDATE notes
SET name    = $2,
    content = $3
WHERE id = $1
RETURNING *;

-- name: DeleteNote :execrows
DELETE
FROM notes
WHERE id = $1;

-- name: CountNotes :one
SELECT count(*)
FROM notes;
