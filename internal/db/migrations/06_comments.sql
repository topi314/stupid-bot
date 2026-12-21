-- Attachments are linked by a random key, so their links can't be guessed.
ALTER TABLE attachments
    ADD COLUMN key UUID NOT NULL UNIQUE DEFAULT gen_random_uuid();

-- Comments on issues, from the website or Discord.
CREATE TABLE issue_comments
(
    id         BIGSERIAL PRIMARY KEY,
    issue_id   BIGINT      NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
    content    TEXT        NOT NULL DEFAULT '',
    author_id  BIGINT      NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX issue_comments_issue_id_idx ON issue_comments (issue_id);

-- A comment can have attachments too.
ALTER TABLE attachments
    ADD COLUMN comment_id BIGINT REFERENCES issue_comments (id) ON DELETE CASCADE,
    DROP CONSTRAINT attachments_check,
    ADD CONSTRAINT attachments_owner_check CHECK (num_nonnulls(note_id, issue_id, comment_id) = 1);

CREATE INDEX attachments_comment_id_idx ON attachments (comment_id);
