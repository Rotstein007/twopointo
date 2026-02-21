DROP INDEX IF EXISTS idx_messages_content_fts;
ALTER TABLE messages DROP COLUMN IF EXISTS content_fts;
