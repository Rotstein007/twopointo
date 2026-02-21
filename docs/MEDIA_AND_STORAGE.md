# Media & Storage

## Asset Plane

Assets (file uploads and downloads) travel directly between the client browser and the
object storage endpoint. **Edge is not involved in either direction.**

```
Upload:   Client → (presigned PUT URL) → Object Storage   [no Edge]
Download: Client → GET /assets/:token → Edge/Resolver → 302 → Object Storage   [Edge only for resolver lookup; actual bytes direct]
```

**Self-hosted operator requirement:** The object storage endpoint must be reachable by
client browsers — not just by the twopointo server process. This means:
- **TLS:** HTTPS endpoint required (browser mixed-content policy).
- **CORS:** `PUT` and `GET` must be allowed from the web client origin.
- **Public or intranet reachability:** depending on deployment type.

See CONNECTIVITY_AND_EDGE_PROXY.md ("Three Planes") for the full CORS policy and TLS details.

---

## Core Guarantee

**Any deleted asset MUST become unreachable.** There are no "forever links" that survive
deletion. This is enforced via ref-counting, token revocation, and storage deletion.

### Design Decision: 302 Redirect vs. Proxy Stream

**Chosen: Option A — Resolver returns HTTP 302 to a short-lived presigned storage URL (TTL 60s).**

Option B (resolver proxies/streams the download directly) was considered and rejected:

| | Option A: 302 + Presigned URL (chosen) | Option B: Resolver Proxy/Stream |
|---|---|---|
| **Bandwidth cost** | None (Edge not in download path) | All asset bandwidth through Edge/resolver |
| **Latency** | One redirect hop (~10ms), then direct CDN speed | Full latency through proxy server |
| **Scalability** | Storage handles load; resolver is stateless | Resolver must handle all concurrent downloads |
| **Deletion strictness** | Worst-case: URL already in flight → valid for up to 60s after deletion | Instantaneous: resolver checks token on every byte |
| **Self-hosted asset plane** | Works: client fetches direct from operator's S3 | Works, but adds load to operator's API server |

**Why Option A is chosen:** The 60-second worst-case window is an acceptable trade-off.
The token is revoked synchronously in the same DB transaction as the deletion, so the
resolver returns 404 immediately for any new request. Only a presigned URL that was already
issued (within the last 60s before deletion) can still be used during its remaining TTL.

**Explicit worst-case acknowledgment:**
> If a user fetches an asset link and the asset is deleted within the following 60 seconds,
> the already-issued presigned URL may remain valid for up to 60 seconds from when it was
> issued. After that, the presigned URL expires. The resolver token is revoked immediately,
> so no new presigned URLs can be issued after deletion.

Mitigation: presigned URL TTL must not exceed 60 seconds. Storage providers that do not
support TTLs ≤ 60s are not compatible with this architecture.

---

## Asset Semantics

### Upload Behaviors

| User Action | Result |
|---|---|
| OS clipboard paste → send | New `asset_id`, new `token`. New entry in `Asset` table. |
| File picker → upload → send | New `asset_id`, new `token`. New entry in `Asset` table. |
| "Copy link" from existing message → paste → send | Same `asset_id`, same `token`. Only a new `MessageAssetRef` row. |
| Forward a message containing an asset | Same `asset_id`, same `token`. New `MessageAssetRef` for the forward. |
| Re-upload the same file bytes | New `asset_id`, new `token`. Content identity is not tracked. |

The distinction between "new asset" and "link paste/forward" is determined by the client:
- If the client sends a new file bytes, it uploads and gets a new `asset_id`.
- If the client sends an existing asset URL / forward, it sends the existing `asset_id`
  in the message payload without uploading.

---

## Data Models

```sql
-- Core asset record
CREATE TABLE assets (
  id            TEXT PRIMARY KEY,           -- ULID
  uploader_id   TEXT NOT NULL,              -- User.id
  storage_key   TEXT NOT NULL UNIQUE,       -- path in object storage
  mime_type     TEXT NOT NULL,
  size_bytes    INT NOT NULL,
  ref_count     INT NOT NULL DEFAULT 0,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  deleted_at    TIMESTAMPTZ                 -- soft marker; hard deletion is immediate
);

-- Reference: message → asset
CREATE TABLE message_asset_refs (
  message_id  TEXT NOT NULL REFERENCES messages(id),
  asset_id    TEXT NOT NULL REFERENCES assets(id),
  PRIMARY KEY (message_id, asset_id)
);

-- Public access token
CREATE TABLE asset_share_tokens (
  token       TEXT PRIMARY KEY,             -- cryptographically random, ≥128 bits
  asset_id    TEXT NOT NULL REFERENCES assets(id),
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  revoked_at  TIMESTAMPTZ
);
```

---

## Reference Counting

### Increment (on message send)
```sql
-- In a transaction:
INSERT INTO message_asset_refs (message_id, asset_id) VALUES ($1, $2);
UPDATE assets SET ref_count = ref_count + 1 WHERE id = $2;
```

### Decrement (on message delete)
```sql
-- In a transaction:
DELETE FROM message_asset_refs WHERE message_id = $1 AND asset_id = $2;
UPDATE assets SET ref_count = ref_count - 1 WHERE id = $2;
-- Select ref_count; if 0, trigger hard deletion
```

### Hard Deletion Workflow (ref_count reaches 0)
```
TRANSACTION:
  SET assets.deleted_at = now() WHERE id = $asset_id
  UPDATE asset_share_tokens SET revoked_at = now() WHERE asset_id = $asset_id AND revoked_at IS NULL

ASYNC (via NATS event "asset.delete"):
  storage.delete(storage_key)           -- delete from S3-compatible storage
  emit cache_purge_event(storage_key)   -- instruct CDN / proxy to purge
  emit audit_log_event(ASSET_DELETED, asset_id)
```

The storage deletion and cache purge are async but must complete. Worker retries with
exponential backoff if storage provider returns transient error.

---

## Asset Upload Flow

```
1. Client → POST /assets/upload { filename, mime_type, size_bytes }

2. Server:
   - Validates auth + size limits (configurable per server)
   - Creates Asset record (ref_count = 0, storage_key = generated UUID path)
   - Creates AssetShareToken (random 128-bit token)
   - Calls storage.presign(storage_key, method=PUT, ttl=300s)
   - Returns: { asset_id, token, upload_url, upload_method: "PUT", upload_headers }

3. Client → PUT <upload_url> (direct to S3-compatible storage, no Edge involvement)
   Content-Type: <mime_type>

4. Client confirms upload to server → POST /assets/:asset_id/confirm
   (or implicit on first message reference)

5. Client includes asset_id in POST /channels/:id/messages { asset_ids: [asset_id] }

6. Server: creates MessageAssetRef, increments ref_count → asset is now live
```

Assets with ref_count = 0 and no pending upload confirmation are garbage-collected after 1 hour.

---

## Asset Resolver

`GET /assets/:token` — public endpoint, no auth required.

```
1. Look up AssetShareToken by token:
   - If not found: 404
   - If revoked_at IS NOT NULL: 404
   - If asset.deleted_at IS NOT NULL: 404
   - If asset.ref_count = 0: 404

2. Generate presigned download URL:
   storage.presign(asset.storage_key, method=GET, ttl=60s)

3. Return HTTP 302 → presigned URL
   Headers:
     Cache-Control: no-store
     Location: <presigned-url>
```

### Why no-store?
The resolver response must never be cached by CDNs or proxies. If it were cached, a
deleted asset's resolver response could continue to serve 302 redirects to a presigned URL
that may still be valid for up to 60 seconds (the signed URL TTL). `no-store` prevents this.

The presigned storage URL itself has a **60-second TTL**. After 60 seconds it becomes
invalid. The storage provider must not issue URLs longer than 60 seconds for asset downloads.
See "Design Decision: 302 Redirect vs. Proxy Stream" above for the explicit worst-case
window acknowledgment and rationale for choosing this approach over a proxy model.

---

## Storage Provider Abstraction

All storage operations go through a `storage.Provider` interface:

```go
type Provider interface {
    // Upload: used internally during asset creation
    Upload(ctx context.Context, key string, body io.Reader, mimeType string) error

    // Presign a PUT URL for client-side direct upload
    PresignPut(ctx context.Context, key string, ttl time.Duration) (url string, headers map[string]string, err error)

    // Presign a GET URL for resolver
    PresignGet(ctx context.Context, key string, ttl time.Duration) (url string, err error)

    // Hard delete the object
    Delete(ctx context.Context, key string) error
}
```

Implementations:
- **S3-compatible** (AWS S3, Cloudflare R2, MinIO): standard AWS SDK v2
- **Local disk** (for development / small self-hosted): presign generates short-lived signed HMAC URLs served by the API process itself

---

## CDN Caching Rules

| Endpoint | Cache-Control |
|---|---|
| `GET /assets/:token` (resolver) | `no-store` — never cached |
| Presigned storage GET URL | Short TTL (60s) built into URL signature; provider enforces |
| Static files (JS, CSS, fonts) | `public, max-age=31536000, immutable` |
| Avatar / server icon | `public, max-age=3600` (served via dedicated endpoint, not asset resolver) |

On asset hard deletion:
1. Storage object deleted.
2. Cache purge event emitted to CDN (if configured) to purge any cached presigned URL responses.
3. Resolver token revoked → resolver returns 404 for all future requests.

---

## Size Limits

Default limits (configurable per self-hosted server):

| Type | Default Limit |
|---|---|
| Image | 8 MB |
| File | 100 MB |
| Video | 100 MB |
| Total storage per server | Operator-configured (no twopointo default) |

---

## Self-Hosted Object Storage

Self-hosted servers must provide S3-compatible storage. Recommended:
- **MinIO** (included in Docker Compose by default)
- Any S3-compatible provider (Cloudflare R2, Backblaze B2, etc.)

The `STORAGE_ENDPOINT`, `STORAGE_BUCKET`, `STORAGE_ACCESS_KEY`, and `STORAGE_SECRET_KEY`
environment variables configure the storage backend.

### Client-Reachability Requirement (Asset Plane)

The storage endpoint configured in `STORAGE_ENDPOINT` must be reachable by **client
browsers**, not just by the twopointo server process. This is because asset uploads (PUT)
and asset downloads (after 302 redirect) go directly from the browser to storage — not
through Edge or the API server.

**Required configuration:**
1. **TLS (HTTPS):** The storage endpoint must be accessible over HTTPS. Browsers block
   HTTP requests from HTTPS pages (mixed-content policy). Options:
   - Use a reverse proxy (nginx, Caddy) in front of MinIO with a valid TLS certificate.
   - Set `STORAGE_ENDPOINT=https://storage.yourdomain.com`.
   - Or use a hosted S3-compatible provider (Cloudflare R2, Backblaze B2) which already provides HTTPS.

2. **CORS:** MinIO must allow PUT and GET from the twopointo web client's origin.
   Configure via `mc` CLI or MinIO console (see CONNECTIVITY_AND_EDGE_PROXY.md for policy).

3. **`STORAGE_PUBLIC_BASE_URL`:** Set to the publicly reachable HTTPS URL of the storage
   endpoint (may differ from `STORAGE_ENDPOINT` if using internal networking for server ↔ storage).
   Presigned URLs returned to clients use `STORAGE_PUBLIC_BASE_URL` as the base.

```yaml
# docker-compose.yml (self-hosted excerpt)
minio:
  image: minio/minio:latest
  command: server /data --console-address ":9001"
  environment:
    MINIO_ROOT_USER: twopointo
    MINIO_ROOT_PASSWORD: ${MINIO_PASSWORD}
  volumes:
    - ./volumes/minio:/data
  ports:
    - "9000:9000"
    - "9001:9001"
```
