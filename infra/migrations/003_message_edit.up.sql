-- P1.4: Add edited_at timestamp for message edits.
ALTER TABLE messages ADD COLUMN edited_at TIMESTAMPTZ;
