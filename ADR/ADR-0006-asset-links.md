# ADR-0006: Public Asset Links + Refcount + Hard Deletion

| Field | Value |
|---|---|
| **Number** | ADR-0006 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo allows users to upload files and images. These are shown via public URLs
(like Discord). A hard requirement exists: **any deleted asset must become unreachable**.
There must be no "forever links" that survive deletion.

Additionally, the system must handle three distinct upload semantics:
1. OS clipboard paste / new file upload → new asset
2. "Copy link" paste → same asset (same URL, same token)
3. Message forward → same asset (reference, not copy)

And track references so assets are only deleted when no message references them.

---

## Decision

Use **tokenized resolver links** (`/assets/:token`) with **ref-counting on `MessageAssetRef`**.
When `ref_count` reaches 0: immediately delete from storage + revoke all tokens.
The resolver checks token validity and ref_count on every request; returns 404 if either fails.
CDN caching disabled (`Cache-Control: no-store`) on the resolver endpoint.

---

## Options Considered

### Option A: Direct Signed Storage URLs (e.g., S3 presigned)
**Description:** Generate a long-lived presigned S3 URL and share it directly.

**Pros:**
- Simple: no resolver layer.
- CDN cacheable.
- No resolver infrastructure.

**Cons:**
- **Cannot be revoked.** Once issued, a presigned URL is valid until its TTL expires.
  Even if the message and asset are deleted, the URL continues to work until expiry.
- Long TTL (days/weeks) means deleted assets remain accessible for a long time.
- Short TTL (minutes) means links break for anyone with the URL.
- Violates the hard deletion guarantee. **Rejected.**

---

### Option B: Soft Deletion (mark deleted, keep storage)
**Description:** Mark assets as deleted in DB but keep storage objects. Resolver still serves 404.

**Pros:**
- Easy recovery if accidental deletion.
- Simpler storage management.

**Cons:**
- Storage grows unbounded (deleted assets accumulate).
- Legal/compliance risk: deleted content must be truly gone (GDPR, CSAM).
- Hard deletion guarantee not met at the storage layer.
- **Rejected as the primary model.** Soft-delete may exist as a brief "grace window"
  (e.g., 5 minutes) before hard-delete, but must not persist.

---

### Option C: Tokenized Resolver + Ref-Count + Hard Delete (chosen)
**Description:**
- Public URL: `/assets/:token` (resolver endpoint)
- Resolver: checks token validity + ref_count > 0 → 302 to short-lived presigned URL (60s)
- Ref-count: incremented on `MessageAssetRef` insert; decremented on message delete
- Hard delete: when ref_count = 0 → delete storage object + revoke token + purge cache

**Pros:**
- Token revocation = instant 404. Deletion is hard and immediate.
- ref_count ensures assets live as long as any message references them.
- Link paste / forward semantics: same `asset_id` + same `token` = same public URL; no duplication.
- Storage cleaned up exactly when needed (no orphans).
- Presigned storage URLs are short-lived (60s): even if a URL is cached or leaked, it expires quickly.
- CDN `no-store` prevents stale 302 responses in caches.

**Cons:**
- Resolver adds ~1 hop of latency for every asset load.
- Resolver is a potential bottleneck; must be horizontally scalable.
- Storage deletion is async (via NATS worker); there's a brief window between ref_count=0 and storage delete. Resolver still returns 404 immediately (token revoked synchronously in the same DB transaction).

---

## Deletion Workflow Detail

```sql
-- All in one DB transaction:
BEGIN;
  DELETE FROM message_asset_refs WHERE message_id = $1 AND asset_id = $2;
  UPDATE assets SET ref_count = ref_count - 1 WHERE id = $2 RETURNING ref_count;
  -- If ref_count = 0:
  UPDATE assets SET deleted_at = now() WHERE id = $2;
  UPDATE asset_share_tokens SET revoked_at = now()
    WHERE asset_id = $2 AND revoked_at IS NULL;
COMMIT;

-- After transaction (async, via NATS):
-- Worker receives asset.delete event:
--   storage.delete(storage_key)
--   emit cache_purge(storage_key)
```

After the transaction commits:
- Token is revoked → resolver returns 404 immediately.
- Storage deletion happens asynchronously (worker retries on failure).

---

## Cache Invalidation

| Cache Layer | Rule |
|---|---|
| Resolver (`/assets/:token`) | `Cache-Control: no-store` — never cached |
| Storage presigned GET URL | TTL 60s (enforced by signature); no additional CDN caching |
| CDN (if configured) | On asset delete: emit cache purge event for `storage_key`; CDN must purge |

The 60-second presigned URL TTL creates an unavoidable window where an already-fetched
URL remains valid. This is acceptable: the URL is a one-time 60-second link, not a
permanent public URL. The public token (resolver) is revoked immediately.

---

## Upload Semantics

| Action | asset_id | token | MessageAssetRef | ref_count impact |
|---|---|---|---|---|
| New file upload | New | New | New | +1 on send |
| Link paste (copy existing URL) | Same | Same | New (same asset_id) | +1 on send |
| Forward message | Same | Same | New (same asset_id) | +1 on send |
| Delete message | N/A | N/A | Deleted | -1 |
| Delete forwarded message | N/A | N/A | Deleted | -1 (to 0 if last ref) |

---

## Consequences

**Positive:**
- Hard deletion guarantee met: deleted assets are unreachable within milliseconds (resolver) and within seconds (storage).
- ref-count ensures no orphaned assets (assets live exactly as long as they are referenced).
- Consistent public URL semantics: forwarding/linking shares the same URL.
- Storage costs are predictable: no accumulation of orphaned objects.

**Negative / Trade-offs:**
- Resolver adds latency (~10–50ms for DB lookup + presign). Mitigated by read replica + Redis cache for hot tokens (TTL 30s, invalidated on revoke).
- Async storage delete: brief inconsistency between ref_count=0 and storage gone. Not observable to users (resolver already returns 404).

**Risks:**
- Resolver outage → all asset loads fail. Mitigated by horizontal scaling + health checks.
- NATS worker failure → storage objects not deleted. Mitigated by dead-letter queue + retry; periodic reconciliation job checks `deleted_at IS NOT NULL AND storage_key NOT NULL` and re-deletes.

---

## References
- [AWS S3 Presigned URLs documentation](https://docs.aws.amazon.com/AmazonS3/latest/userguide/presigned-urls.html)
- See also: docs/MEDIA_AND_STORAGE.md
