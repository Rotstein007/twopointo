# Feature Checklist

Priority codes: **MUST** = non-negotiable for MVP · **SHOULD** = v0.5 target · **COULD** = v1.0 or later

---

## Identity & Authentication

| Feature | Priority | Notes |
|---|---|---|
| Email + username registration | MUST | Official twopointo accounts only |
| Password-based login | MUST | bcrypt/Argon2 hashing |
| JWT (RS256) access token + refresh token | MUST | 15-min access token TTL |
| Mandatory TOTP 2FA for all accounts | MUST | No account without 2FA |
| JWKS endpoint for offline token validation | MUST | Self-hosted servers validate locally |
| 2FA recovery codes | MUST | One-time use, hashed at rest |
| Passkey / WebAuthn as 2FA method | COULD | v1.0 |
| Device management UI | COULD | List and revoke active sessions |
| Account deletion (GDPR) | COULD | v1.0 |

---

## Servers

| Feature | Priority | Notes |
|---|---|---|
| Create server | MUST | |
| Join server via invite link | MUST | Works without Discovery or KYC |
| Server settings (name, icon, description) | MUST | |
| Server delete | MUST | Owner only |
| Invite link generation + expiry | MUST | |
| Server transfer (ownership) | SHOULD | |
| Server templates | COULD | |
| Server boost / premium tiers | COULD | Not planned for MVP |

---

## Channels

| Feature | Priority | Notes |
|---|---|---|
| Text channels | MUST | |
| Channel categories (grouping) | MUST | |
| Voice channels | SHOULD | Self-hosted SFU required (v0.5) |
| Stage channels (broadcast) | COULD | |
| Forum channels | COULD | |
| Channel topics / descriptions | MUST | |
| NSFW channel flag | SHOULD | |
| Slowmode | SHOULD | |
| Channel create / edit / delete | MUST | With permission check |

---

## Messages & Chat

| Feature | Priority | Notes |
|---|---|---|
| Send text messages | MUST | |
| Edit own messages | MUST | |
| Delete own messages | MUST | |
| Delete any message (MANAGE_MESSAGES) | MUST | |
| Message history pagination (cursor-based) | MUST | |
| Markdown subset rendering | MUST | Bold, italic, code, code block, links |
| @mention users | MUST | |
| @everyone / @here mention | MUST | With permission gate |
| @role mention | MUST | |
| Reactions (Unicode emoji) | SHOULD | |
| Message pinning | SHOULD | |
| Bulk message delete | COULD | MANAGE_MESSAGES required |
| Message forwarding (reference to same asset) | MUST | Same asset_id, same token |
| Read receipts in DMs (WhatsApp-style) | MUST | Disableable per conversation |

---

## Threads

| Feature | Priority | Notes |
|---|---|---|
| Thread creation from message | COULD | v1.0 |
| Thread permissions (inherit parent) | COULD | Permissions model supports it from MVP |
| Active / archived thread list | COULD | |

---

## Direct Messages (DMs)

| Feature | Priority | Notes |
|---|---|---|
| 1:1 DMs | MUST | |
| Group DMs (multi-user) | MUST | |
| E2EE for DM message content | MUST | Signal protocol (X3DH + Double Ratchet for 1:1; Sender Keys for group) |
| E2EE banner at top of DM | MUST | Must explicitly state what is and is not encrypted |
| Read receipts (disableable per conversation) | MUST | |
| DM assets/links NOT E2EE (banner must state this) | MUST | Hard product requirement |
| Client-side DM full-text search | MUST | SQLite FTS5 in OPFS |
| "Load entire chat" for full search rebuild | MUST | Paginate + decrypt + reindex |
| Multiple device support for E2EE | SHOULD | Sealed sender key sync |

---

## Roles & Permissions

| Feature | Priority | Notes |
|---|---|---|
| `permissions.json` as single source of truth | MUST | Full Discord-compatible bit set |
| Code generator (Go constants + TypeScript types) from `permissions.json` | MUST | Build-time, CI-enforced |
| BigInt bitfield permissions (string-serialized) | MUST | Same semantics as Discord |
| `@everyone` role | MUST | |
| Custom roles (unlimited) | MUST | |
| Role position / hierarchy | MUST | |
| Channel overwrites (everyone / role / member) | MUST | deny bits before allow bits |
| `ADMINISTRATOR` override | MUST | Bypasses all overwrites |
| Thread permission semantics (inherit parent) | MUST | Even if threads are v1.0 |
| Default roles: Owner / Admin / Member | MUST | Additional roles allowed |
| Full Discord permission bit set (all 40+ bits) | MUST | No partial subset — see PERMISSIONS.md |
| Role assignment to users | MUST | |
| Role color + hoisting (show separately in member list) | SHOULD | |
| Role mentionability setting | SHOULD | |

---

## Moderation

| Feature | Priority | Notes |
|---|---|---|
| Kick member | MUST | `KICK_MEMBERS` permission |
| Ban member | MUST | `BAN_MEMBERS` permission |
| Timeout member | SHOULD | `MODERATE_MEMBERS` permission |
| Server audit log | SHOULD | Full in v1.0; basic in v0.5 |
| User reports (server / message / user) | MUST | In-app report flow |
| Operator contact channel (required for Discovery) | MUST | |
| Auto-moderation rules | COULD | v1.0 |
| CSAM detection integration hooks | COULD | v1.0 |
| IP banning | COULD | |

---

## Discovery & KYC

| Feature | Priority | Notes |
|---|---|---|
| Invite links always work (no KYC required for joining) | MUST | Hard constraint |
| Public server directory / search | SHOULD | Basic in MVP; KYC-gated in v0.5 |
| KYC verification for Discovery listing | SHOULD | v0.5; government ID verification |
| Verified checkmark (Normal servers) | SHOULD | v0.5 |
| House icon (Community servers) | SHOULD | v0.5 |
| Promoted / featured slots | COULD | |
| Data minimization: store verification status only, not raw ID docs | MUST | |
| Signed Directory Snapshot (mirror-served) | SHOULD | v0.5 |

---

## Voice & Video

| Feature | Priority | Notes |
|---|---|---|
| Voice channels (self-hosted SFU) | SHOULD | v0.5; operator-deployed mediasoup or Pion |
| Screen share | SHOULD | v0.5 |
| Live stream (stage / go-live) | SHOULD | v0.5 |
| TURN/STUN support (operator-deployed coturn) | SHOULD | v0.5 |
| No twopointo-managed TURN/relay for self-hosted | MUST | Hard constraint |
| Voice activity detection | SHOULD | |
| Push-to-talk | SHOULD | |
| Video calls in DMs | COULD | |

---

## Notifications & Presence

| Feature | Priority | Notes |
|---|---|---|
| User presence (online/idle/DND/offline) | SHOULD | v0.5 |
| Custom status message | SHOULD | v0.5 |
| @mention notifications | SHOULD | v0.5 |
| Web push notifications | SHOULD | v0.5 |
| Notification settings per server / channel | SHOULD | v0.5 |
| Do Not Disturb mode | SHOULD | |
| Notification badges | SHOULD | |

---

## Profiles

| Feature | Priority | Notes |
|---|---|---|
| User avatar | SHOULD | v0.5 |
| Server-specific nickname | SHOULD | |
| Bio / About Me | COULD | |
| Activity status (playing X) | COULD | |
| Profile badges | COULD | |

---

## Assets, Uploads & Media

| Feature | Priority | Notes |
|---|---|---|
| Image upload and inline display | MUST | |
| File upload | MUST | |
| Asset hard-deletion guarantee | MUST | ref-count + token revocation → 404 |
| OS paste / file upload → new asset_id | MUST | |
| Link paste / forward → same asset_id + token | MUST | |
| Tokenized resolver links (revocable) | MUST | `GET /assets/:token` |
| Storage provider abstraction (S3-compat + local disk) | MUST | |
| CDN cache invalidation on delete | MUST | No-store on resolver; purge on delete |
| Asset size limits (configurable) | MUST | |
| Virus scanning hooks | COULD | |

---

## Emojis

| Feature | Priority | Notes |
|---|---|---|
| Unicode emoji support | MUST | |
| Noto Emoji font bundled (no OS font) | MUST | Consistent cross-platform rendering |
| Custom server emojis | MUST | Basic in MVP |
| `MANAGE_EMOJIS` permission gate | MUST | Full bit in permissions.json |
| Emoji picker UI | MUST | |
| Animated custom emojis | COULD | |

---

## Search

| Feature | Priority | Notes |
|---|---|---|
| Server chat search (server-side FTS) | MUST | PostgreSQL FTS or Meilisearch |
| Cursor-based search pagination | MUST | |
| DM client-side search (SQLite FTS5 in OPFS) | MUST | |
| "Load entire chat" for full DM search rebuild | MUST | |
| Search filters (user, date range, channel) | COULD | v1.0 |

---

## Apps & Bots

| Feature | Priority | Notes |
|---|---|---|
| App Agent model (outbound connection to App Gateway) | MUST | No inbound port required for operators |
| App Gateway (twopointo-hosted, port 443) | MUST | Routes events to correct App Agent |
| Slash commands only (must start with `/`) | MUST | No prefix commands |
| Slash command conflict resolution UI | MUST | Show selection when multiple apps register same command |
| App install / uninstall per server | MUST | |
| Enable / disable commands per server | MUST | |
| Channel subscriptions (admin-controlled) | MUST | Which channels the app receives events from |
| Apps always have all permissions (no role assignment) | MUST | |
| App audit log | MUST | |
| Organization accounts for app ownership | SHOULD | v0.5 |
| App directory / marketplace | COULD | |

---

## Discord Sync App

| Feature | Priority | Notes |
|---|---|---|
| Bidirectional text sync (Discord ↔ twopointo) | MUST | MVP |
| Standard Unicode emojis only (Noto on twopointo side) | MUST | MVP |
| No attachments in MVP | MUST | Explicit cut |
| No threads in MVP | MUST | Explicit cut |
| No slash commands / interactions in MVP | MUST | Explicit cut |
| Operator-deployed (Docker Compose) | MUST | |
| Channel mapping config (YAML) | MUST | |
| Message ID correlation + deduplication | MUST | |
| Backoff/retry with dead-letter log | MUST | |
| MESSAGE_CONTENT privileged intent | MUST | Discord API requirement |

---

## Self-Hosting & Compliance

| Feature | Priority | Notes |
|---|---|---|
| Docker Compose happy path | MUST | Copy-paste, port 60420 |
| 7-day update enforcement | MUST | Edge blocks + Discovery removes |
| Self-hosted servers in Discovery (if KYC-verified) | SHOULD | v0.5 |
| Admin UI for update notifications | MUST | |
| ComplianceState tracking | MUST | `{ server_id, release_id, last_seen, grace_deadline }` |
| Self-hosted feature parity (voice + streams) | MUST | v0.5 when voice ships |
| Outage grace (cached manifest + 48h buffer) | MUST | |

---

## Security

| Feature | Priority | Notes |
|---|---|---|
| Mandatory 2FA | MUST | |
| Short-lived JWTs (15 min) + JWKS | MUST | |
| Token revocation (deny-list at Edge) | MUST | |
| Rate limiting at Edge | MUST | |
| Prompt injection notes for slash-command bots | MUST | Documented in SECURITY.md |
| Abuse reporting flow | MUST | |
| Signed mirrors (JWKS, release manifest, dir snapshot) | SHOULD | v0.5 |
| Deny / revocation list via signed mirrors | COULD | v0.5 optional |
| CSAM detection hooks | COULD | v1.0 |

---

## Audit Logs

| Feature | Priority | Notes |
|---|---|---|
| Basic server audit log (kick/ban/role changes) | SHOULD | v0.5 |
| Full audit log (all admin actions) | COULD | v1.0 |
| App management audit log | MUST | |
| Log retention policy | SHOULD | |

---

## Data Export

| Feature | Priority | Notes |
|---|---|---|
| User data export (GDPR) | COULD | v1.0 |
| Server data export | COULD | v1.0 |

---

## Accessibility

| Feature | Priority | Notes |
|---|---|---|
| Keyboard navigation | SHOULD | |
| Screen reader support | SHOULD | |
| WCAG 2.1 AA compliance | COULD | v1.0 |
| High-contrast mode | COULD | |

---

## Localization

| Feature | Priority | Notes |
|---|---|---|
| English (base) | MUST | |
| German, French, Spanish | COULD | v1.0 |
| RTL language support | COULD | |

---

## Web Client

| Feature | Priority | Notes |
|---|---|---|
| Desktop-in-browser (web only for MVP) | MUST | |
| Virtual list for message rendering | MUST | Windowed scroll |
| Realtime via WebSocket to Edge | MUST | |
| Read-only offline mode (Edge down) | MUST | Banner + cached content only |
| E2EE operations in Web Worker | MUST | Non-blocking UI |
| Local DM search via SQLite WASM in OPFS | MUST | |
| iOS client | COULD | v1.0 |
| Android client | COULD | v1.0 |
