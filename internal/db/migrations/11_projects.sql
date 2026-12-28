-- Issues can belong to projects, free-form tags like "bot" or "website".
ALTER TABLE issues
    ADD COLUMN projects TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX issues_projects_idx ON issues USING GIN (projects);

-- When the AI touches up an issue's description, the text as it was written is kept here.
ALTER TABLE issues
    ADD COLUMN original_description TEXT;

-- The Discord message an issue or comment was made from, which used to be a "From <link>" line at the end of its text.
ALTER TABLE issues
    ADD COLUMN source_url TEXT;

ALTER TABLE issue_comments
    ADD COLUMN source_url TEXT;

UPDATE issues
SET source_url  = substring(description FROM '(?:^|\n)From (https://discord\.com/channels/\S+)\s*$'),
    description = btrim(regexp_replace(description, '(^|\n)From https://discord\.com/channels/\S+\s*$', ''), E' \n')
WHERE description ~ '(^|\n)From https://discord\.com/channels/\S+\s*$';

UPDATE issue_comments
SET source_url = substring(content FROM '(?:^|\n)From (https://discord\.com/channels/\S+)\s*$'),
    content    = btrim(regexp_replace(content, '(^|\n)From https://discord\.com/channels/\S+\s*$', ''), E' \n')
WHERE content ~ '(^|\n)From https://discord\.com/channels/\S+\s*$';

-- Whether a bot, like an AI agent working on the issue through the MCP server, wrote the comment for its user.
ALTER TABLE issue_comments
    ADD COLUMN via_bot BOOLEAN NOT NULL DEFAULT false;
