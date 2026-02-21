-- Add full-text search support to the messages table.
-- The generated tsvector column is automatically kept in sync by Postgres;
-- no trigger is required.  GIN index enables fast @@ queries.

ALTER TABLE messages
    ADD COLUMN content_fts tsvector
    GENERATED ALWAYS AS (to_tsvector('english', content)) STORED;

CREATE INDEX idx_messages_content_fts ON messages USING GIN (content_fts);
