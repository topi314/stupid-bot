-- name: CreateIssue :one
INSERT INTO issues (title, description, created_by, projects, labels, original_description, source_url, created_by_agent)
VALUES ($1, $2, $3, coalesce(sqlc.narg('projects')::TEXT[], '{}'), coalesce(sqlc.narg('labels')::TEXT[], '{}'),
        sqlc.narg('original_description'), sqlc.narg('source_url'), sqlc.narg('created_by_agent'))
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
    -- Projects and labels stay as they are when they aren't given.
    projects    = coalesce(sqlc.narg('projects')::TEXT[], projects),
    labels      = coalesce(sqlc.narg('labels')::TEXT[], labels),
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

-- name: SetIssueProjects :one
UPDATE issues
SET projects   = coalesce(sqlc.narg('projects')::TEXT[], '{}'),
    updated_at = now()
WHERE id = $1
RETURNING *;

-- name: ListProjects :many
-- The projects issues have, the most used first.
SELECT project::TEXT AS project
FROM issues,
     unnest(projects) AS project
GROUP BY project
ORDER BY count(*) DESC, project;

-- name: TouchUpIssue :one
-- The title, description, projects and labels the AI touched up. The first description as it was written stays the
-- original.
UPDATE issues
SET title                = $2,
    description          = $3,
    projects             = sqlc.arg('projects')::TEXT[],
    labels               = sqlc.arg('labels')::TEXT[],
    original_description = CASE
                               WHEN description = $3 THEN original_description
                               ELSE coalesce(original_description, description) END,
    updated_at           = now()
WHERE id = $1
RETURNING *;

-- name: RestoreIssueDescription :one
UPDATE issues
SET description          = original_description,
    original_description = NULL,
    updated_at           = now()
WHERE id = $1
  AND original_description IS NOT NULL
RETURNING *;

-- name: ListLabels :many
-- The labels issues have, the most used first.
SELECT label::TEXT AS label
FROM issues,
     unnest(labels) AS label
GROUP BY label
ORDER BY count(*) DESC, label;

-- name: SetIssuePreview :one
UPDATE issues
SET preview_url = sqlc.narg('preview_url'),
    updated_at  = now()
WHERE id = $1
RETURNING *;
