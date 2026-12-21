-- An issue can be shared with a link that shows it without logging in.
ALTER TABLE issues
    ADD COLUMN share_code TEXT UNIQUE;
