-- Files saved from the messages notes and issues were made from. The files themselves are on disk, named by their id.
CREATE TABLE attachments
(
    id           BIGSERIAL PRIMARY KEY,
    note_id      BIGINT REFERENCES notes (id) ON DELETE CASCADE,
    issue_id     BIGINT REFERENCES issues (id) ON DELETE CASCADE,
    filename     TEXT        NOT NULL,
    content_type TEXT        NOT NULL,
    size         BIGINT      NOT NULL,
    width        INT,
    height       INT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((note_id IS NULL) <> (issue_id IS NULL))
);

CREATE INDEX attachments_note_id_idx ON attachments (note_id);
CREATE INDEX attachments_issue_id_idx ON attachments (issue_id);
