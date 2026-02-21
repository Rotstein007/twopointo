-- 005_assets: assets, per-message asset refs, and public share tokens.

CREATE TABLE assets (
    id          TEXT        PRIMARY KEY,           -- ULID
    uploader_id TEXT        NOT NULL REFERENCES users(id),
    storage_key TEXT        NOT NULL UNIQUE,       -- path in object storage (bucket-relative)
    mime_type   TEXT        NOT NULL,
    size_bytes  BIGINT      NOT NULL,
    ref_count   INT         NOT NULL DEFAULT 0,    -- # of active message_asset_refs
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ                        -- set on hard deletion; storage delete is synchronous
);

-- Links a message to an asset. Creating a row increments ref_count; deleting it decrements.
CREATE TABLE message_asset_refs (
    message_id TEXT NOT NULL REFERENCES messages(id),
    asset_id   TEXT NOT NULL REFERENCES assets(id),
    PRIMARY KEY (message_id, asset_id)
);

-- Public resolver tokens. Clients use GET /assets/{token} to reach assets.
CREATE TABLE asset_share_tokens (
    token      TEXT        PRIMARY KEY,            -- 128-bit crypto-random (base64url, 22 chars)
    asset_id   TEXT        NOT NULL REFERENCES assets(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ                         -- set atomically with assets.deleted_at
);

CREATE INDEX idx_asset_share_tokens_asset ON asset_share_tokens (asset_id);
