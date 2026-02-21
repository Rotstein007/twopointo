# ADR-0010: Signed Mirrors (Quorum + Caching + Monotonic Versioning)

| Field | Value |
|---|---|
| **Number** | ADR-0010 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo distributes critical metadata that clients and self-hosted servers need even
during partial outages: JWKS (for offline JWT validation), Release Manifest (for version
compliance), Directory Snapshot (for Discovery), and Deny/Revocation List.

If this metadata is served only by the central Edge, then an Edge outage also breaks
offline JWT validation for self-hosted servers, update checks, and Discovery browsing.

Additionally, the metadata must be tamper-proof: a compromised mirror must not be able
to serve malicious JWKS or rollback to an old release to prevent security patches.

---

## Decision

Serve signed metadata artifacts from **N≥3 geographically distributed mirrors**.
Artifacts are signed with **Ed25519**. Clients require **quorum (≥2 mirrors agree)** before
accepting an artifact. **Monotonic versioning** prevents rollback attacks.
Public signing keys are embedded in client and server builds.

Four artifact types: JWKS, Release Manifest, Directory Snapshot, Deny/Revocation List.

---

## Options Considered

### Option A: Single Authoritative Endpoint (Edge only)
**Description:** Only Edge serves JWKS, manifests, etc. No mirrors.

**Pros:**
- Simple. No mirror infrastructure.
- Single authoritative source: no consistency issues.

**Cons:**
- Edge outage → JWKS unavailable → offline JWT validation fails for self-hosted after cache expires.
- Edge outage → release manifest unavailable → update enforcement ambiguous.
- Single point of failure for critical metadata.
- **Accepted as the MVP starting point for Edge; mirrors added at v0.5 to improve resilience.**

---

### Option B: Unsigned Mirrors (eventual consistency)
**Description:** Push artifacts to mirrors without signatures. Clients use majority-vote on content.

**Pros:**
- Simpler than signed mirrors (no key management).
- Any number of mirrors without crypto overhead.

**Cons:**
- If a mirror is compromised: attacker can serve malicious JWKS (fake keys → accept forged JWTs).
- No rollback protection: attacker can replay old manifests.
- Clients cannot detect tampering.
- **Rejected on security grounds.**

---

### Option C: Blockchain / Distributed Ledger
**Description:** Store metadata on a blockchain for tamper-evidence.

**Pros:**
- Decentralized; no single mirror to compromise.
- Append-only by nature.

**Cons:**
- Massive complexity and operational overhead.
- Latency for on-chain writes.
- Dependency on a blockchain network (availability, cost).
- Overkill for this use case.
- **Rejected.**

---

### Option D: Ed25519 Signed Mirrors + Quorum (chosen)
**Description:**
- Artifacts signed with Ed25519 before distribution to mirrors.
- Public keys embedded in client/server builds (compile-time trust anchor).
- Clients fetch from N=3 mirrors; require ≥2 to return the same valid signed artifact (quorum).
- Monotonic `version_mono` field: clients reject any artifact with version ≤ last accepted.
- Grace periods per artifact type when mirrors are unavailable.

**Pros:**
- Tamper-proof: compromised mirror cannot forge signatures (private key not on mirrors).
- Rollback-proof: monotonic versioning prevents replaying old artifacts.
- Resilient: 1-of-3 mirrors can be down without affecting clients.
- Audit trail: artifacts are versioned and timestamped.
- Minimal complexity on mirror side: just static file serving (nginx, CDN-compatible).
- Ed25519 is fast (sub-millisecond verification) and standard.

**Cons:**
- Key management complexity: signing key must be protected; rotation requires careful overlap procedure.
- Mirrors receive artifacts with delay after generation (push latency: seconds to minutes).
- Build-time key embedding means key rotation requires a client/server update or a separate key distribution mechanism.
  Mitigation: embed multiple keys in builds; support key overlap window.

---

## Artifact Types and TTLs

| Artifact | Update Frequency | Cache TTL | Grace Period |
|---|---|---|---|
| JWKS | On key rotation; at most every 12h | 1h | 24h |
| Release Manifest | On release | 1h | 48h |
| Directory Snapshot | Every 30 min | 1h | 24h |
| Deny/Revocation List | On revocation; every 10 min | 15 min | 1h |

---

## Quorum Algorithm

```
mirrors = [mirror_a, mirror_b, mirror_c]
results = parallel_fetch(mirrors, artifact_type)
valid_results = [r for r in results if verify_ed25519(r, public_key) && r.version_mono > last_accepted_version]

# Group by version_mono
groups = group_by(valid_results, key=lambda r: r.version_mono)

# Find quorum: highest version_mono with >= 2 mirrors agreeing
for version in sorted(groups.keys(), reverse=True):
    if len(groups[version]) >= 2:
        accept(groups[version][0])
        update(last_accepted_version = version)
        return

# No quorum reached: use last-known-good + grace period
```

---

## Key Rotation Procedure

1. Generate new Ed25519 keypair offline (air-gapped preferred).
2. Add new public key to `trusted_keys` array in client/server builds.
3. Deploy new builds (overlap window starts; both keys trusted).
4. Begin signing new artifacts with new key (old artifacts still valid during overlap).
5. Overlap window: 14 days.
6. After overlap: remove old public key from builds; deploy new builds.
7. Old-key-signed artifacts have expired from caches by then.

---

## Mirror Infrastructure

- N=3 mirrors in separate cloud providers / regions (e.g., Hetzner EU, AWS US, Oracle APAC).
- Each mirror: nginx serving static JSON files from a filesystem.
- twopointo signing service: generates artifacts, signs them, pushes to all mirrors via SFTP/rsync.
- Mirror list embedded in builds + optionally updated via signed manifest itself.

---

## Consequences

**Positive:**
- Resilient metadata distribution: 2-of-3 mirrors must fail before clients lose access.
- Tamper-evident: compromised mirror cannot forge or rollback artifacts.
- Offline JWT validation works for self-hosted servers during Edge outage (within grace period).

**Negative / Trade-offs:**
- Mirrors do NOT replace Edge for control-plane operations.
- Key rotation requires coordinated build and mirror update.
- Grace period expiry → hard failure behavior (JWKS: fail closed; manifest: skip check).

**Risks:**
- Signing key compromise → attacker can issue valid signed artifacts.
  Mitigation: offline key generation; hardware security module (HSM) for production signing; key rotation procedure practiced.
- All 3 mirrors unavailable simultaneously → fall back to grace period only.
  Mitigation: monitor mirror availability; alert on single-mirror loss immediately.

---

## References
- [Ed25519 (RFC 8032)](https://datatracker.ietf.org/doc/html/rfc8032)
- [libsodium crypto_sign documentation](https://doc.libsodium.org/public-key_cryptography/public-key_signatures)
- [Go crypto/ed25519 package](https://pkg.go.dev/crypto/ed25519)
- See also: docs/SIGNED_MIRRORS.md, docs/SECURITY.md
