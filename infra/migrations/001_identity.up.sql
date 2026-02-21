-- Identity: users, 2FA setup, refresh tokens

CREATE TABLE users (
    id            TEXT        PRIMARY KEY,           -- ULID
    email         TEXT        NOT NULL UNIQUE,
    username      TEXT        NOT NULL UNIQUE,
    password_hash TEXT        NOT NULL,              -- Argon2id encoded string
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at    TIMESTAMPTZ
);

CREATE INDEX idx_users_email    ON users (email)    WHERE deleted_at IS NULL;
CREATE INDEX idx_users_username ON users (username) WHERE deleted_at IS NULL;

-- two_fa: one row per user once 2FA is set up.
-- The TOTP secret is stored in plaintext for MVP.
-- TODO: encrypt at rest before production (key management out of scope for Phase 1).
CREATE TABLE two_fa (
    user_id           TEXT        PRIMARY KEY REFERENCES users(id),
    totp_secret       TEXT        NOT NULL,
    backup_codes_json JSONB       NOT NULL, -- [{hash: string, used: boolean}, ...]
    enabled_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- refresh_tokens: one row per issued refresh token (rotated on use).
CREATE TABLE refresh_tokens (
    id          TEXT        PRIMARY KEY,            -- ULID
    user_id     TEXT        NOT NULL REFERENCES users(id),
    token_hash  TEXT        NOT NULL UNIQUE,        -- SHA-256 hex of raw 32-byte token
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at  TIMESTAMPTZ NOT NULL,
    revoked_at  TIMESTAMPTZ
);

CREATE INDEX idx_refresh_tokens_user ON refresh_tokens (user_id)
    WHERE revoked_at IS NULL;
