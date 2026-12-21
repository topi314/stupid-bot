-- name: CreateAttachment :one
INSERT INTO attachments (note_id, issue_id, comment_id, filename, content_type, size, width, height)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: DeleteAttachment :exec
DELETE
FROM attachments
WHERE id = $1;

-- name: GetAttachmentByKey :one
SELECT *
FROM attachments
WHERE key = $1;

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

-- name: ListCommentAttachments :many
SELECT *
FROM attachments
WHERE comment_id = ANY (sqlc.arg('comment_ids')::BIGINT[])
ORDER BY id;

-- name: ListAllIssueAttachments :many
-- The attachments of an issue and of its comments, whose files go when it is deleted.
SELECT *
FROM attachments
WHERE attachments.issue_id = sqlc.arg('issue_id')::BIGINT
   OR attachments.comment_id IN (SELECT c.id FROM issue_comments c WHERE c.issue_id = sqlc.arg('issue_id')::BIGINT);
