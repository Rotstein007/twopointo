# E2EE Direct Messages

## Scope

End-to-end encryption applies **only to DM message content**. The following are explicitly
NOT end-to-end encrypted:

- Assets / file attachments (uploaded unencrypted to object storage)
- Link previews
- Metadata (who sent a DM to whom, at what time)
- Read receipts (sent as encrypted receipt messages, but delivery confirmation is metadata)

The E2EE banner in the client must disclose all of the above accurately.

---

## Mandatory Banner

Every DM thread must display this banner at the top (or at first load):

> **Messages in this DM are end-to-end encrypted.**
> Only you and the other participant(s) can read message content.
> **Attachments, files, and links are NOT end-to-end encrypted** and may be accessible
> to twopointo or the server operator. Read receipts are also visible to participants.

The banner must be permanently visible (or easily accessible via a tap) for the lifetime of
the DM thread. It cannot be permanently dismissed.

---

## Cryptographic Protocol

### 1:1 DMs — Signal Protocol (X3DH + Double Ratchet)

**Key types per user account:**
- **Identity Key Pair** (IK): long-term Ed25519 key pair. Public key registered with Identity Service.
- **Signed Pre-Key** (SPK): medium-term X25519 key pair. Rotated monthly. Signed with IK.
- **One-Time Pre-Keys** (OPK): batch of X25519 key pairs. Single-use. Client uploads 100 at a time; server alerts when < 20 remain.

**Session establishment (X3DH):**
```
Initiator (Alice) fetches Bob's key bundle from Identity Service:
  { IK_bob, SPK_bob, sig_spk_bob, OPK_bob (one from pool) }

Alice verifies sig_spk_bob against IK_bob.

Alice generates ephemeral key EK_alice.

Shared secret:
  DH1 = X25519(IK_alice, SPK_bob)
  DH2 = X25519(EK_alice, IK_bob)
  DH3 = X25519(EK_alice, SPK_bob)
  DH4 = X25519(EK_alice, OPK_bob)  (if OPK available)
  master_secret = HKDF(DH1 || DH2 || DH3 || DH4)
```

**Message encryption (Double Ratchet):**
- Each message uses a unique message key derived from the ratchet.
- Forward secrecy: past keys cannot be derived from current state.
- Break-in recovery: ratchet advances, limiting how many future messages are exposed.
- Encryption: XSalsa20-Poly1305 (libsodium `crypto_secretbox`).

### Group DMs — Sender Keys

Group DMs use a Sender Key model (similar to Signal's groups):
- Each participant generates a **Sender Key** (a chain key + signing key pair).
- The Sender Key is encrypted individually for each other participant using their X3DH session.
- Messages are encrypted once with the Sender Key chain; decrypted by each recipient using their copy.
- On member add/remove: Sender Keys are rotated for all remaining members.

**MLS (RFC 9420)** is documented as the target upgrade path for large group DMs (>50 members)
but is not implemented in MVP due to complexity.

---

## Key Storage (Client-Side)

All private keys are stored exclusively on the client device, never sent to the server.

- **Web client:** Keys stored in encrypted form in OPFS (Origin Private File System), protected
  by a key derived from the user's password or a device-specific secret.
- Key material is loaded into the Web Worker at session start; the main thread never has
  access to raw key material.
- On logout: keys are cleared from memory (Web Worker terminated). OPFS copy retained for
  next login.

---

## Multi-Device Support

Each device has its own identity key. When a user logs in on a new device:
1. New device generates its own IK, SPK, OPKs.
2. New device's public keys are registered with the Identity Service.
3. Existing devices are notified via a `DEVICE_KEY_ADDED` realtime event.
4. Future messages are encrypted for all registered devices of the recipient.
5. Historical messages on new device: available only from the time the new device was registered
   (no key escrow; no history sync).

Device removal: user removes device in settings → Identity Service removes its key bundle →
sender clients stop including that device in future encryptions.

---

## Read Receipts

- Read receipts are sent as encrypted messages in the DM thread.
- Format: `{ type: "receipt", last_read_message_id: "msg_01HXZ..." }` — encrypted before send.
- Server stores and relays the ciphertext; cannot interpret the receipt.
- Recipients decrypt and display read status.
- **User can disable read receipts per conversation** (toggle in DM thread settings).
  When disabled: client does not send receipt messages; does not display others' receipts in that thread.

---

## DM Search (Client-Side)

Server-side search is not possible for E2EE DMs. All search is client-side.

### Index Format
- **SQLite FTS5** in OPFS (via wa-sqlite WASM).
- One FTS5 table per DM thread, stored in a per-thread encrypted SQLite file in OPFS.
- Index key: derived from the thread's Sender Key + user's device key (HKDF).

### Sync Strategy (Incremental)
1. Client tracks `last_synced_message_id` per thread (stored in OPFS).
2. On session start: fetch messages newer than `last_synced_message_id`.
3. Decrypt each message in Web Worker.
4. Insert decrypted content into FTS5 index.
5. Update `last_synced_message_id`.

### "Load Entire Chat" (Full Rebuild)
1. User triggers "Load entire chat" in thread settings.
2. Client fetches all message pages (paginated, `?before=` cursor).
3. Each batch decrypted in Web Worker.
4. FTS5 table rebuilt from scratch (DROP TABLE IF EXISTS + recreate).
5. Progress indicator shown to user; indexing runs as background task.

### Search Query
```javascript
// Web Worker
db.exec(`SELECT message_id, snippet(fts, 0, '<b>', '</b>', '…', 15) AS snip
         FROM fts WHERE fts MATCH ? ORDER BY rowid DESC LIMIT 25`, [query])
```

Results are returned to main thread as message IDs + snippets; full messages loaded from
in-memory cache or re-fetched.

---

## Failure Modes

### Pre-Key Exhaustion
- If Bob has no one-time pre-keys remaining, Alice falls back to a session without OPK
  (X3DH without DH4). This is slightly weaker but functional.
- Server alerts Bob's client to upload more OPKs when the count drops below 20.

### Session Corruption
- If the Double Ratchet state is lost (e.g., device storage wiped), the session is broken.
- Resolution: initiator re-establishes a new X3DH session automatically on next send.
- Messages sent before session re-establishment that the recipient cannot decrypt show
  a "Message could not be decrypted" placeholder.

### Identity Service Unavailable
- Cannot fetch key bundles for new DM recipients → cannot start new E2EE sessions.
- Existing sessions (already established) continue to work using locally cached ratchet state.
- New devices cannot be registered → multi-device key distribution paused.

### Key Bundle Mismatch (Safety Number)
- Users can verify a Safety Number (fingerprint of both identity keys) out-of-band.
- If the safety number changes unexpectedly, the client shows a warning:
  "The security code for this conversation changed. Verify with your contact."

---

## Security Guarantees

| Property | Guaranteed? |
|---|---|
| Confidentiality (server cannot read) | Yes |
| Forward secrecy (past messages safe if key compromised) | Yes |
| Break-in recovery | Yes (Double Ratchet) |
| Message integrity | Yes (Poly1305 MAC) |
| Deniability | Yes (X3DH) |
| Metadata confidentiality (who, when) | No — server sees metadata |
| Asset/attachment confidentiality | No — by product design; banner required |
