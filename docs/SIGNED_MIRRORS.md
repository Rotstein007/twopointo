# Signed Mirrors

## Purpose

Signed mirrors distribute critical metadata artifacts without requiring live Edge access.
They serve as a resilient, tamper-evident distribution layer for data that clients and
self-hosted servers need to function correctly even during partial outages.

**Mirrors do NOT substitute for Edge.** Control-plane operations (API calls, realtime
events) still require Edge. Mirrors only distribute metadata artifacts.

---

## Artifact Types

### 1. JWKS (JSON Web Key Set)

**Purpose:** Enable offline JWT validation by self-hosted servers and clients without
calling the Identity Service on every request.

**Format:**
```json
{
  "version_mono": 17,
  "generated_at": "2026-02-19T12:00:00Z",
  "jwks": {
    "keys": [
      {
        "kty": "RSA", "use": "sig", "alg": "RS256",
        "kid": "key-2026-01",
        "n": "0vx7agoebGc...", "e": "AQAB"
      }
    ]
  },
  "sig_ed25519": "base64encodedEd25519signature..."
}
```

**Cache TTL:** 1 hour (normal operation).
**Grace period on mirror outage:** 24 hours — use last-known-good cached JWKS.
**Hard expiry after grace:** New JWT validations fail closed (rejected) until a fresh JWKS is fetched. Existing valid sessions continue until JWT TTL expires.

**Key rotation:**
1. New RSA keypair generated and added to JWKS alongside the old key.
2. Overlap window: 7 days (both keys valid; clients accept tokens signed by either).
3. After overlap: old key removed from JWKS; old-signed tokens have expired naturally.
4. `kid` in JWT header used to select the correct validation key.

---

### 2. Release Manifest / Update Policy

**Purpose:** Communicate the current stable release, minimum required release, and binary
checksums to self-hosted servers and clients for version compliance enforcement.

**Format:**
```json
{
  "version_mono": 83,
  "generated_at": "2026-02-19T12:00:00Z",
  "latest_release": "1.5.0",
  "minimum_release": "1.4.0",
  "minimum_release_enforce_after": "2026-02-26T00:00:00Z",
  "releases": [
    {
      "version": "1.5.0",
      "published_at": "2026-02-12T10:00:00Z",
      "changelog_url": "https://twopointo.app/releases/1.5.0",
      "artifacts": [
        {
          "platform": "linux/amd64",
          "url": "https://releases.twopointo.app/v1.5.0/server-linux-amd64.tar.gz",
          "sha256": "abc123..."
        },
        {
          "platform": "docker",
          "image": "ghcr.io/twopointo/server:1.5.0",
          "digest": "sha256:def456..."
        }
      ]
    }
  ],
  "sig_ed25519": "base64encodedEd25519signature..."
}
```

**Cache TTL:** 1 hour.
**Grace on mirror outage:** 48 hours (longer than JWKS due to update enforcement implications).
**Enforcement clock:** Starts from `minimum_release_enforce_after` timestamp in the manifest. Self-hosted servers that are below `minimum_release` after that timestamp are blocked by Edge.
**During outage:** Cached manifest + 48h additional grace buffer. Servers are not blocked solely due to mirror unavailability.

---

### 3. Directory Snapshot (Discovery Data)

**Purpose:** Serve a periodic signed snapshot of the public Discovery listing, enabling
clients to browse Discovery without live Edge API calls.

**Format:**
```json
{
  "version_mono": 421,
  "generated_at": "2026-02-19T12:00:00Z",
  "server_count": 1234,
  "servers": [
    {
      "id": "srv_01HXZ...",
      "name": "Gaming Hub",
      "type": "normal",
      "verified": true,
      "member_count_approx": 1500,
      "description": "For gamers.",
      "icon_token": "tkn_01HXZ...",
      "tags": ["gaming", "english"]
    }
  ],
  "sig_ed25519": "base64encodedEd25519signature..."
}
```

**Cache TTL:** 1 hour.
**Grace on mirror outage:** 24 hours — stale snapshot may be shown.
**After grace:** Show "Discovery temporarily unavailable" banner. Do NOT show stale data as if it were current (it may contain servers that have since been de-listed for policy violations).

**Note:** Member counts are approximate (rounded to nearest 50) to prevent enumeration attacks.

---

### 4. Deny / Revocation List (Optional, Planned for v0.5)

**Purpose:** Distribute a signed list of revoked JWT `jti` values and banned `server_id`
entries, enabling self-hosted servers to enforce revocations offline.

**Format:**
```json
{
  "version_mono": 1092,
  "generated_at": "2026-02-19T12:00:00Z",
  "revoked_jtis": [
    { "jti": "abc123", "revoked_at": "2026-02-19T11:00:00Z", "status": "active" }
  ],
  "revoked_servers": [
    { "server_id": "srv_01HXZ...", "changed_at": "2026-02-18T09:00:00Z", "status": "active",   "reason": "policy_violation" },
    { "server_id": "srv_02HXZ...", "changed_at": "2026-02-19T10:00:00Z", "status": "tombstoned", "reason": "false_positive_corrected" }
  ],
  "sig_ed25519": "base64encodedEd25519signature..."
}
```

**Cache TTL:** 15 minutes (more time-sensitive than other artifacts — compromise revocations).
**Grace on mirror outage:** 1 hour — use last-known-good list. After grace: rely on Edge enforcement only.
**Edge is authoritative.** Mirrors provide best-effort offline copy; Edge always enforces revocations with full authority.

### Append-Only Transport, Latest-Wins State

The `version_mono` sequence is strictly append-only (it never decreases). However, the
**logical state of each entry** can change via tombstoning. This separates the transport
invariant (monotonic versioning, rollback protection) from the application-level state
(whether a given server or token is currently banned).

**Entry `status` values:**

| Status | Meaning |
|---|---|
| `active` | Currently banned/revoked. Clients enforce the revocation. |
| `tombstoned` | Previously banned; decision reversed. Clients treat this entry as if it were not banned. |

**Effective state computation (latest-wins):**
```
For each server_id in revoked_servers:
  find the entry with the highest version_mono in which this server_id appears
  if that entry's status is "active"  → server is currently banned
  if that entry's status is "tombstoned" → server is NOT banned (unban applied)
```

**Unban / error correction flow:**
1. twopointo trust & safety recognises a false positive (wrong server banned).
2. A new list version is generated with a new entry for the same `server_id` and `status: "tombstoned"`.
3. `version_mono` increments as usual.
4. Mirrors distribute the new version; clients fetch it (within cache TTL).
5. Clients re-evaluate effective state; server is no longer treated as banned.

**Why not just remove the entry?**
Removing an entry from a previously accepted list would violate the monotonic-entry-count
guarantee that protects against rollback attacks (an attacker removing a valid revocation
by replaying an older list). Tombstoning adds a new record instead of removing the old one,
preserving the append-only transport invariant while allowing state correction.

**JWT `jti` revocations cannot be unbanned** — JWTs are short-lived (15-min TTL) and
expire on their own. A false-positive JWT revocation is self-healing within 15 minutes.
Tombstoning is therefore only relevant for `revoked_servers` entries.

---

## Common Rules (All Artifact Types)

### Signatures
- Algorithm: **Ed25519** (via libsodium `crypto_sign`).
- Public keys are **embedded in client and server builds** at compile time.
- Signature covers the entire JSON payload (excluding `sig_ed25519` field itself), canonicalized as UTF-8.
- Before accepting any artifact: verify `sig_ed25519` against the embedded public key. Reject if invalid.

### Monotonic Versioning
- Each artifact has a `version_mono` field: a 64-bit unsigned integer that increases strictly monotonically.
- Clients and servers track the last accepted `version_mono` per artifact type in local persistent storage.
- **Any artifact with `version_mono ≤ last_accepted_version` is rejected.** This prevents rollback attacks.
- `version_mono` is not tied to wall-clock time; it is a sequence number controlled by twopointo.

### Quorum Requirement
- Clients/servers must obtain the **same signed artifact from ≥ 2 of N configured mirrors** before accepting.
- "Same" means: identical `version_mono` and matching `sig_ed25519` signature.
- If only 1 mirror is reachable: treat as "mirrors down" → fall back to last-known-good.
- If mirrors disagree on `version_mono`: take the **highest valid version** that has quorum (≥ 2 mirrors agree).
- Configured mirror list: N = 3 mirrors in production (minimum). URLs embedded in client builds.

### Mirror Discovery
- Mirror URLs embedded in client and server builds at compile time (hardcoded list).
- The Release Manifest itself may include an updated mirror list, allowing mirror list rotation without a client update. New mirrors are added before old ones are removed.

### Key Rotation Procedure
1. Generate new Ed25519 keypair.
2. Publish new public key in the manifest (alongside old key during overlap).
3. Begin signing new artifacts with new key.
4. Overlap window: 14 days (clients accept signatures from either key).
5. After overlap: remove old key from manifest; old-key-signed artifacts will have expired from caches.
6. Announce rotation in Release Notes.

---

## Failure Mode Summary

| Scenario | Behavior |
|---|---|
| All mirrors down | Use last-known-good artifact + grace TTL |
| Quorum not reached (1 mirror) | Treat as all-mirrors-down |
| Mirrors return conflicting `version_mono` | Accept highest version with valid quorum |
| JWKS grace expired | Fail closed: new JWT validation rejected |
| Manifest grace expired | Skip update check; do not block server |
| Directory snapshot grace expired | Show "Discovery unavailable" banner |
| Revocation list grace expired | Fall back to Edge-only enforcement |
| Edge down (all cases) | Control plane unavailable regardless of mirror status |
| Invalid signature | Reject artifact; treat as tampered; use last-known-good |
| Rollback attempt (`version_mono` ≤ last) | Reject artifact; log tamper attempt |
| False-positive server ban | Publish new version with `status: tombstoned` for that server_id |
| False-positive JWT revocation | Self-healing: JWT expires within 15-min TTL; no tombstone needed |

---

## Deployment

- N=3 mirrors deployed in separate cloud regions / providers (e.g., EU, US, APAC).
- Each mirror is a simple static file server (nginx or CDN) serving signed JSON files.
- twopointo's signing service generates and pushes new artifact versions on a schedule:
  - JWKS: on key rotation or every 12 hours (whichever is sooner)
  - Release Manifest: on each new release
  - Directory Snapshot: every 30 minutes
  - Revocation List: on each revocation event (near-real-time) + every 10 minutes baseline
