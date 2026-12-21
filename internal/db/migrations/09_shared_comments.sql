-- Comments can come from a share link, by someone without a login who can give a name.
ALTER TABLE issue_comments
    ADD COLUMN author_name TEXT    NOT NULL DEFAULT '',
    ADD COLUMN via_share   BOOLEAN NOT NULL DEFAULT false;
