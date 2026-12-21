-- name: CreateIssue :one
INSERT INTO issues (title, description, created_by)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetIssue :one
SELECT *
FROM issues
WHERE id = $1;

-- name: ListIssues :many
SELECT *
FROM issues
WHERE sqlc.narg('status')::TEXT IS NULL
   OR status = sqlc.narg('status')
ORDER BY CASE status WHEN 'in_progress' THEN 0 WHEN 'open' THEN 1 ELSE 2 END, id DESC;

-- name: UpdateIssue :one
UPDATE issues
SET title       = $2,
    description = $3,
    status      = sqlc.arg('status'),
    closed_at   = CASE
                      WHEN sqlc.arg('status') <> 'closed' THEN NULL
                      WHEN status = 'closed' THEN closed_at
                      ELSE now() END,
    updated_at  = now()
WHERE id = $1
RETURNING *;

-- name: SetIssueStatus :one
UPDATE issues
SET status     = sqlc.arg('status'),
    closed_at  = CASE
                     WHEN sqlc.arg('status') <> 'closed' THEN NULL
                     WHEN status = 'closed' THEN closed_at
                     ELSE now() END,
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: DeleteIssue :execrows
DELETE
FROM issues
WHERE id = $1;

-- name: SearchIssues :many
SELECT id, title, status
FROM issues
WHERE (sqlc.narg('status')::TEXT IS NULL OR status = sqlc.narg('status'))
  AND (title ILIKE '%' || sqlc.arg('query')::TEXT || '%' OR id::TEXT = sqlc.arg('query')::TEXT)
ORDER BY id DESC
LIMIT 25;

-- name: CountIssuesByStatus :many
SELECT status, count(*)::BIGINT AS count
FROM issues
GROUP BY status;

-- name: SetIssueShareCode :one
UPDATE issues
SET share_code = $2
WHERE id = $1
RETURNING *;

-- name: GetIssueByShareCode :one
SELECT *
FROM issues
WHERE share_code = $1;
