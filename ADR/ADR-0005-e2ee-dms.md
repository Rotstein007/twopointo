# ADR-0005: E2EE DMs + Receipts + DM Search Strategy

| Field | Value |
|---|---|
| **Number** | ADR-0005 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

DMs must be end-to-end encrypted. The server must not be able to read DM content.
Users expect read receipts (WhatsApp-like). Users need to be able to search their DM history.

Constraints:
- E2EE is mandatory; cannot be optional.
- Assets/links in DMs are NOT E2EE (product decision); banner must disclose this.
- DM search cannot be server-side (server has no plaintext).
- Web client runs in browser; crypto must be WASM-compatible.
- Read receipts must be disableable per conversation.

---

## Decision

**Signal protocol** (X3DH + Double Ratchet) for 1:1 DMs; **Sender Keys** for group DMs.
Cryptographic primitives via **libsodium WASM** running in a **Web Worker**.
Read receipts sent as encrypted messages in the DM thread.
DM search via **SQLite FTS5 in OPFS** (wa-sqlite WASM); incremental sync with "load entire chat" full-rebuild option.

---

## Options Considered

### Option A: No E2EE (server-encrypted at rest only)
**Description:** Messages encrypted at rest using server-managed keys. Server can decrypt.

**Pros:**
- Simple implementation.
- Server-side search works.

**Cons:**
- Explicitly rejected by product requirements.
- Trust model fails: twopointo and self-hosted operators can read DMs.
- No forward secrecy.

---

### Option B: MLS (Messaging Layer Security, RFC 9420)
**Description:** IETF standard for E2EE group messaging. Modern, designed for large groups.

**Pros:**
- IETF standard; long-term viability.
- Scales to large groups (>50 members) with minimal key material.
- Forward secrecy and post-compromise security.
- Future-proof for group DMs.

**Cons:**
- Complex to implement correctly; relatively few production implementations.
- Ecosystem immature (2023 RFC; reference implementations early-stage).
- Overkill for 1:1 DMs.
- Higher implementation risk for MVP.

**Decision:** Noted as upgrade target for large group DMs (>50 members). Not for MVP.

---

### Option C: Custom Crypto (build our own)
**Description:** Design a custom E2EE protocol.

**Pros:**
- Control over design.

**Cons:**
- Crypto is extremely hard to get right.
- Unaudited custom protocols are dangerous.
- No external validation.
- Rejected outright.

---

### Option D: Signal Protocol (X3DH + Double Ratchet) — chosen
**Description:** Well-audited, widely deployed (Signal, WhatsApp, Matrix).

**Pros:**
- Extensively audited and analyzed.
- Strong security properties: forward secrecy, break-in recovery, deniability.
- libsodium provides all required primitives (X25519, XSalsa20-Poly1305, HKDF, HMAC).
- Well-documented; many reference implementations.
- Sender Keys for group DMs is a natural extension.
- Familiar to security researchers; easier to audit twopointo's implementation.

**Cons:**
- Pre-key management requires server infrastructure (storing public pre-keys).
- Multi-device key sync adds complexity.
- Does not scale as well as MLS for very large groups (>50 members) — MLS noted as future upgrade.

---

## DM Search Options

### Option A: Server-Side Search with Key Escrow
Store a copy of decrypted message content server-side, indexed for search.

- **Rejected.** Key escrow violates E2EE guarantees. Unacceptable.

### Option B: No DM Search
Users cannot search E2EE DMs.

- **Rejected.** Product requirement explicitly requires DM search.

### Option C: Client-Side Search (chosen)
Local FTS index in browser. SQLite FTS5 in OPFS via wa-sqlite WASM.

**Pros:**
- True E2EE: no plaintext ever leaves client.
- SQLite FTS5 is mature, efficient, supports Unicode tokenization.
- OPFS is standards-based (Living Standard), persistent across sessions.

**Cons:**
- Index is per-device (no cross-device search).
- Full-rebuild can be slow for long conversations.
- OPFS not supported on very old browsers (acceptable: MVP targets modern browsers).

---

## Read Receipt Options

### Option A: Server-side read receipt tracking
Server stores `{ thread_id, user_id, last_read_message_id }`.

**Pros:** Simple; cross-device sync automatic.

**Cons:**
- Leaks metadata to server: server knows who read what.
- Inconsistent with E2EE philosophy for DMs.

### Option B: Encrypted receipt messages (chosen)
Receipts sent as encrypted messages in the DM thread (same E2EE as regular messages).

**Pros:**
- Server cannot determine read status.
- Consistent with E2EE model.
- Disabling receipts: client simply does not send receipt messages; does not display received receipts.

**Cons:**
- Adds message volume to DM thread.
- Server relays encrypted receipt blobs (metadata: a message was sent, not what it contains).
- Cross-device: receipt sent by one device delivered to all other devices of both participants.

---

## Consequences

**Positive:**
- Strong E2EE guarantees aligned with industry best practice.
- libsodium is battle-tested; lowers risk vs. WebCrypto-only implementation.
- "Load entire chat" feature satisfies search requirement without compromising E2EE.
- MLS upgrade path documented clearly for future.

**Negative / Trade-offs:**
- Pre-key infrastructure requires Identity Service to store and serve public pre-keys.
- New device onboarding cannot access historical messages (no key escrow by design).
- DM search is per-device; user must explicitly index on each new device.
- The mandatory banner (assets/links not E2EE) must be prominent — UX trade-off.

**Risks:**
- Incorrect Double Ratchet implementation → message loss or decryption failure.
  Mitigation: use libsodium for all primitives; write comprehensive test vectors.
- Pre-key exhaustion → fallback session without OPK (weaker but functional).
  Mitigation: client proactively uploads pre-keys when count < 20.

---

## References
- [Signal Protocol documentation](https://signal.org/docs/)
- [The Double Ratchet Algorithm](https://signal.org/docs/specifications/doubleratchet/)
- [X3DH Key Agreement Protocol](https://signal.org/docs/specifications/x3dh/)
- [Sender Keys](https://signal.org/docs/specifications/senderkey/)
- [MLS RFC 9420](https://www.rfc-editor.org/rfc/rfc9420)
- [libsodium documentation](https://doc.libsodium.org/)
- [wa-sqlite](https://github.com/rhashimoto/wa-sqlite)
- See also: docs/E2EE_DMS.md, docs/SEARCH.md
