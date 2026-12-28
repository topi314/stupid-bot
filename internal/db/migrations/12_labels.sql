-- Issues can have labels, free-form tags for what kind of issue they are, like "bug" or "feature".
ALTER TABLE issues
    ADD COLUMN labels TEXT[] NOT NULL DEFAULT '{}';

CREATE INDEX issues_labels_idx ON issues USING GIN (labels);
