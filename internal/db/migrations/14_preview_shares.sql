-- Preview shares let people without a login into a preview, with a link that has the share's code in it. They can
-- belong to an issue, whose share page then links to the preview, and can run out.
CREATE TABLE preview_shares
(
    id         BIGSERIAL PRIMARY KEY,
    code       TEXT        NOT NULL UNIQUE,
    url        TEXT        NOT NULL,
    -- host is the url's host, which the share lets people into.
    host       TEXT        NOT NULL,
    -- name says what or who the share is for.
    name       TEXT        NOT NULL DEFAULT '',
    issue_id   BIGINT REFERENCES issues (id) ON DELETE SET NULL,
    created_by BIGINT      NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ
);

CREATE INDEX preview_shares_issue_id_idx ON preview_shares (issue_id);
