-- name: UpsertOAuthToken :exec
INSERT INTO oauth_tokens (user_id, access_token, refresh_token, scopes, token_type, expires_at, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, now())
ON CONFLICT (user_id) DO UPDATE
    SET access_token  = EXCLUDED.access_token,
        refresh_token = EXCLUDED.refresh_token,
        scopes        = EXCLUDED.scopes,
        token_type    = EXCLUDED.token_type,
        expires_at    = EXCLUDED.expires_at,
        updated_at    = now();

-- name: GetOAuthToken :one
SELECT *
FROM oauth_tokens
WHERE user_id = $1;
