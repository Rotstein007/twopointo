# ADR-0011: Discord Sync App MVP Constraints (Text-Only)

| Field | Value |
|---|---|
| **Number** | ADR-0011 |
| **Status** | Accepted |
| **Date** | 2026-02-19 |
| **Deciders** | Core team |

---

## Context

twopointo wants to ease migration from Discord by offering a first-party sync bridge.
Communities should be able to run Discord and twopointo in parallel during their
migration period, with messages synced bidirectionally.

The Discord API has significant constraints and risks (rate limits, privileged intents,
potential bot verification requirements) that limit what a bridge can do safely and
sustainably.

---

## Decision

MVP Discord Sync App is **text messages only, bidirectional, no attachments, no threads,
no commands**. It runs as an **operator-deployed Docker container** on the server admin's
own hardware. This is an explicit, intentional scope cut.

---

## Options Considered

### Option A: Full-Featured Sync (attachments, threads, reactions, embeds)
**Description:** Sync all message content including files, threads, reactions.

**Pros:**
- Best migration experience.
- Closer feature parity between the two sides.

**Cons:**
- **Attachments:** Requires downloading files from Discord CDN and re-uploading to twopointo (or hosting proxy URLs). Discord CDN links are temporary for non-premium content. Risk of copyright/ToS issues with re-hosting content.
- **Threads:** Complex ID correlation (thread parent → twopointo channel mapping). Separate mapping table needed. Much higher implementation complexity.
- **Reactions:** Discord reaction API is separate from messages; requires additional polling or gateway events.
- **Discord API rate limits:** Attachment downloads + re-uploads would rapidly consume rate limits.
- **Risk of losing privileged intents:** If the bot handles attachments at scale, Discord may de-list or revoke intents.
- **Rejected for MVP.** Attachments and threads are explicitly cut.

---

### Option B: Read-Only Sync (Discord → twopointo only)
**Description:** Sync messages from Discord to twopointo only. No sync back.

**Pros:**
- Lower complexity (half the event handling).
- Cannot create messages on Discord on behalf of users (cleaner permission model).
- No risk of echo loops.

**Cons:**
- Communities actively migrating want to keep their Discord active while building twopointo presence.
- Read-only doesn't serve the migration use case well.
- **Rejected.** Bidirectional is required for a useful migration bridge.

---

### Option C: twopointo-Managed Bridge (official infrastructure)
**Description:** twopointo hosts the Discord bridge as a cloud service.

**Pros:**
- Easier for operators (no self-deployment).
- Centralized monitoring and updates.

**Cons:**
- twopointo becomes a large Discord API consumer → single point of rate-limit pressure.
- Discord could revoke twopointo's API access if usage is flagged.
- Privacy concern: all Discord messages flow through twopointo infrastructure.
- Contradicts self-hosting philosophy.
- **Rejected.** Operator-deployed is consistent with twopointo's principles.

---

### Option D: Text-Only Bidirectional, Operator-Deployed (chosen)
**Description:**
- Bidirectional: Discord ↔ twopointo.
- Text messages only.
- Standard Unicode emojis (Noto rendering on twopointo side).
- No attachments, no threads, no commands, no reactions.
- Docker container deployed by the server admin on their own hardware.
- `channel-map.yaml` for configuration.

**Pros:**
- Core migration use case served: text conversations bridged.
- Low risk: no file proxying, no thread complexity.
- Operator-deployed: consistent with self-hosting philosophy.
- Rate limit risk minimal (text messages only; no file downloads).
- MESSAGE_CONTENT privileged intent required but usage is defensible (legitimate bridge).

**Cons:**
- No file sync → attachments appear only on the originating platform.
- No thread sync → threaded conversations not bridged.
- Operators must deploy and maintain the bridge container.

---

## Discord API Risk Assessment

| Risk | Level | Mitigation |
|---|---|---|
| MESSAGE_CONTENT privileged intent revocation | Medium | Limit to legitimate bridge use case; operator bots < 75 servers threshold in most cases |
| Rate limits (50 req/s global) | Low | Text-only limits volume; exponential backoff |
| Per-channel message rate (5/s) | Low | Queue and throttle; most communities don't need 5 messages/s sync |
| Bot verification at 75 servers | Medium | Bridge is per-operator; most operators have < 75 servers |
| Discord ToS violation | Low | Bridge is a legitimate use case; no re-hosting of content |

---

## Explicit MVP Cuts

| Feature | Status | Rationale |
|---|---|---|
| File/image attachments | **EXCLUDED** | Re-hosting risk; rate limit pressure; Discord CDN constraints |
| Thread sync | **EXCLUDED** | Complex mapping; separate gateway events |
| Slash commands / interactions | **EXCLUDED** | Not needed for migration bridge |
| Reactions | **EXCLUDED** | Separate API; low migration value vs. complexity |
| Message edits sync | **EXCLUDED** | Complex correlation; deferred |
| Message deletes sync | **EXCLUDED** | Complex; edge cases |
| Custom emoji sync | **EXCLUDED** | Cannot reproduce Discord custom emojis on twopointo |
| Voice sync | **EXCLUDED** | Fundamentally different protocols; not feasible |
| User avatars / profiles | **EXCLUDED** | Out of scope for bridge |
| Backfill (history sync) | **EXCLUDED** | High rate-limit risk; bridge starts from deployment date |

---

## Consequences

**Positive:**
- Minimal Discord API surface → lowest risk of rate limiting or intent revocation.
- Simple bridge implementation → maintainable by a small team.
- Operator-deployed → consistent with twopointo self-hosting ethos.

**Negative / Trade-offs:**
- Communities that rely heavily on file sharing will feel the limitation.
- No thread sync means Discord threads appear only on Discord side.
- Users see bridged messages with a bot label (e.g., "[twopointo] username: message text").

**Risks:**
- Discord changes MESSAGE_CONTENT intent policy → bridge breaks for reading Discord messages.
  Mitigation: this is a known risk documented explicitly; operators accept it as part of bridge usage.
- Discord bans bridge bot account → bridge stops working for that operator.
  Mitigation: operator runs their own bot account; no twopointo-managed central bot.

---

## References
- [Discord Message Content Intent documentation](https://discord.com/developers/docs/topics/gateway#message-content-intent)
- [Discord API Rate Limits](https://discord.com/developers/docs/topics/rate-limits)
- [Discord Bot Verification](https://support.discord.com/hc/en-us/articles/360040720412)
- See also: docs/DISCORD_SYNC_APP.md
