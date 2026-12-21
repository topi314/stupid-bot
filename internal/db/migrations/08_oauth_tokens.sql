-- The Discord tokens from logging in on the website, so it can read the names of your servers again without another
-- login.
CREATE TABLE oauth_tokens
(
    user_id       BIGINT PRIMARY KEY,
    access_token  TEXT        NOT NULL,
    refresh_token TEXT        NOT NULL,
    scopes        TEXT        NOT NULL,
    token_type    TEXT        NOT NULL,
    expires_at    TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
