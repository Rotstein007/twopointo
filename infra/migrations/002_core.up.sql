-- Core: servers, roles, channels, messages
-- Channel overwrites: deferred to P1.3+ (TODO)

CREATE TABLE servers (
    id            TEXT        PRIMARY KEY,           -- ULID
    name          TEXT        NOT NULL,
    owner_user_id TEXT        NOT NULL REFERENCES users(id),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE server_members (
    server_id TEXT        NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    user_id   TEXT        NOT NULL REFERENCES users(id),
    joined_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (server_id, user_id)
);

-- permissions_bitfield is a decimal string representation of a BigInt (Discord-compatible).
CREATE TABLE roles (
    id                   TEXT        PRIMARY KEY,      -- ULID
    server_id            TEXT        NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    name                 TEXT        NOT NULL,
    position             INTEGER     NOT NULL DEFAULT 0,
    permissions_bitfield TEXT        NOT NULL DEFAULT '0',
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_roles_server ON roles (server_id, position);

CREATE TABLE member_roles (
    server_id TEXT NOT NULL,
    user_id   TEXT NOT NULL,
    role_id   TEXT NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    PRIMARY KEY (server_id, user_id, role_id),
    FOREIGN KEY (server_id, user_id) REFERENCES server_members (server_id, user_id) ON DELETE CASCADE
);

CREATE TABLE channels (
    id         TEXT        PRIMARY KEY,      -- ULID
    server_id  TEXT        NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
    name       TEXT        NOT NULL,
    type       TEXT        NOT NULL DEFAULT 'text',
    position   INTEGER     NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_channels_server ON channels (server_id, position);

CREATE TABLE messages (
    id             TEXT        PRIMARY KEY,  -- ULID (lexicographically time-ordered)
    channel_id     TEXT        NOT NULL REFERENCES channels(id),
    author_user_id TEXT        NOT NULL REFERENCES users(id),
    content        TEXT        NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at     TIMESTAMPTZ
);

-- Cursor-paging index: newest-first per channel, skips deleted rows.
CREATE INDEX idx_messages_paging ON messages (channel_id, id DESC)
    WHERE deleted_at IS NULL;
