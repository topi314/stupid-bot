-- Issues can link to a preview of the work on them, like a dev server an agent made reachable, so it can be tried out
-- right from Discord.
ALTER TABLE issues
    ADD COLUMN preview_url TEXT;
