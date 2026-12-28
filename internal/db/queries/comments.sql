-- name: CreateComment :one
INSERT INTO issue_comments (issue_id, content, author_id, author_name, via_share, source_url, via_bot)
VALUES ($1, $2, $3, $4, $5, sqlc.narg('source_url'), $6)
RETURNING *;

-- name: ListComments :many
SELECT *
FROM issue_comments
WHERE issue_id = $1
ORDER BY id;

-- name: GetComment :one
SELECT *
FROM issue_comments
WHERE id = $1;

-- name: DeleteComment :execrows
DELETE
FROM issue_comments
WHERE id = $1
  AND issue_id = $2;

-- name: CountComments :many
SELECT issue_id, count(*)::BIGINT AS count
FROM issue_comments
WHERE issue_id = ANY (sqlc.arg('issue_ids')::BIGINT[])
GROUP BY issue_id;

-- name: TouchIssue :exec
UPDATE issues
SET updated_at = now()
WHERE id = $1;
