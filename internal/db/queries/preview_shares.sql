-- name: CreatePreviewShare :one
INSERT INTO preview_shares (code, url, host, name, issue_id, created_by, expires_at)
VALUES ($1, $2, $3, $4, sqlc.narg('issue_id'), $5, sqlc.narg('expires_at'))
RETURNING *;

-- name: GetPreviewShare :one
SELECT *
FROM preview_shares
WHERE id = $1;

-- name: GetPreviewShareByCode :one
SELECT *
FROM preview_shares
WHERE code = $1;

-- name: ListPreviewShares :many
SELECT *
FROM preview_shares
ORDER BY id DESC;

-- name: ListIssuePreviewShares :many
-- The shares of the issues that still work, the newest first.
SELECT *
FROM preview_shares
WHERE issue_id = ANY (sqlc.arg('issue_ids')::BIGINT[])
  AND (expires_at IS NULL OR expires_at > now())
ORDER BY id DESC;

-- name: DeletePreviewShare :execrows
DELETE
FROM preview_shares
WHERE id = $1;
