-- name: CreateAttachment :one
INSERT INTO attachments (note_id, issue_id, filename, content_type, size, width, height)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: DeleteAttachment :exec
DELETE
FROM attachments
WHERE id = $1;

-- name: GetAttachment :one
SELECT *
FROM attachments
WHERE id = $1;

-- name: ListNoteAttachments :many
SELECT *
FROM attachments
WHERE note_id = ANY (sqlc.arg('note_ids')::BIGINT[])
ORDER BY id;

-- name: ListIssueAttachments :many
SELECT *
FROM attachments
WHERE issue_id = ANY (sqlc.arg('issue_ids')::BIGINT[])
ORDER BY id;
