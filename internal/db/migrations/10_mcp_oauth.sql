-- MCP clients like Claude register themselves (OAuth dynamic client registration) and get tokens for /mcp after you
-- log in and allow them. Only hashes of the tokens are stored.
CREATE TABLE oauth_clients
(
    id            TEXT PRIMARY KEY,
    name          TEXT        NOT NULL DEFAULT '',
    redirect_uris TEXT[]      NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE mcp_tokens
(
    hash       BYTEA PRIMARY KEY,
    kind       TEXT        NOT NULL CHECK (kind IN ('access', 'refresh')),
    client_id  TEXT        NOT NULL REFERENCES oauth_clients (id) ON DELETE CASCADE,
    user_id    BIGINT      NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX mcp_tokens_expires_at_idx ON mcp_tokens (expires_at);
