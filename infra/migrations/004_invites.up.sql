-- Invite codes for joining servers.
-- max_uses NULL = unlimited; expires_at NULL = never expires.
CREATE TABLE invites (
    code               TEXT        PRIMARY KEY,        -- short URL-safe random string
    server_id          TEXT        NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    created_by_user_id TEXT        NOT NULL REFERENCES users(id),
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at         TIMESTAMPTZ,
    max_uses           INTEGER,
    uses_count         INTEGER     NOT NULL DEFAULT 0
);

CREATE INDEX idx_invites_server ON invites (server_id);
