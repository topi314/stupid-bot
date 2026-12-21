-- name: CreateOAuthClient :one
INSERT INTO oauth_clients (id, name, redirect_uris)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetOAuthClient :one
SELECT *
FROM oauth_clients
WHERE id = $1;

-- name: CreateMCPToken :exec
INSERT INTO mcp_tokens (hash, kind, client_id, user_id, expires_at)
VALUES ($1, $2, $3, $4, $5);

-- name: GetMCPToken :one
SELECT *
FROM mcp_tokens
WHERE hash = $1
  AND kind = $2
  AND expires_at > now();

-- name: DeleteMCPToken :exec
DELETE
FROM mcp_tokens
WHERE hash = $1;

-- name: DeleteExpiredMCPTokens :exec
DELETE
FROM mcp_tokens
WHERE expires_at <= now();
