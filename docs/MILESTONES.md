# Milestones

## Overview

| Milestone | Theme | Key Deliverable |
|---|---|---|
| MVP | Core platform | Text chat, DMs, self-hosting, permissions, Edge proxy |
| v0.5 | Rich communication | Voice/video, discovery + KYC, presence, custom emojis |
| v1.0 | Production-ready | Mobile clients, threads, full moderation, data export |

---

## MVP — "It Works"

**Goal:** A functional, self-hostable Discord alternative with core text communication,
E2EE DMs, a working permission system, and the Discord Sync App.

### Identity & Auth
- [x] User registration (email + username)
- [x] Password-based login with JWT (RS256) + refresh token
- [x] Mandatory TOTP 2FA for all accounts
- [x] JWKS endpoint for offline token validation by self-hosted servers
- [x] Token refresh and revocation

### Servers & Channels
- [x] Server create / join (via invite link)
- [x] Text channels (create, list, delete)
- [x] Message send / edit / delete
- [x] Message history pagination (cursor-based)
- [x] Asset upload with hard-deletion guarantee (ref-count + token revocation)
- [x] Custom server emojis (basic)

### Permissions
- [x] Full Discord-compatible BigInt bitfield permission model
- [x] `permissions.json` as source of truth + code generator (Go + TypeScript)
- [x] Roles + @everyone
- [x] Channel overwrites (everyone, role, member)
- [x] ADMINISTRATOR shortcut
- [x] Default roles: Owner / Admin / Member

### DMs (E2EE)
- [x] 1:1 DMs with Signal protocol (X3DH + Double Ratchet)
- [x] Group DMs with Sender Keys
- [x] E2EE banner (mandatory, accurate)
- [x] Read receipts (WhatsApp-style, disableable per conversation)
- [x] Client-side DM search (SQLite FTS5 in OPFS)

### Infrastructure
- [x] Edge Proxy with outbound tunnel from self-hosted servers
- [x] Self-hosting via Docker Compose (port 60420 default)
- [x] 7-day update enforcement (Edge blocks + Discovery excludes)
- [x] App Gateway (outbound agent model, no inbound port required)
- [x] Slash commands + conflict resolution UI

### Discovery (Basic)
- [x] Invite links always work (no KYC required)
- [x] Basic server directory (without KYC-gated listing)
- [x] Server reports + operator contact channel

### Discord Sync App
- [x] Bidirectional text-only bridge (no attachments, no threads)
- [x] Standard Unicode emojis (Noto rendering on twopointo side)
- [x] Operator-deployed (Docker Compose)
- [x] Message ID correlation + deduplication guard

### Web Client
- [x] Desktop-in-browser (no native clients)
- [x] Server list sidebar, channel list, main chat, members sidebar
- [x] Realtime via WebSocket to Edge
- [x] Read-only offline mode when Edge is unreachable (no "continues to work" illusion)

---

## v0.5 — "Rich Communication"

**Goal:** Add voice/video, KYC-gated Discovery, presence, and org-owned apps.

### Voice & Video
- [ ] Voice channels (self-hosted SFU, operator-managed)
- [ ] Screen share / live stream
- [ ] TURN/STUN support for NAT traversal (operator-deployed coturn)

### Discovery + KYC
- [ ] KYC verification flow for Discovery listing
- [ ] Verified checkmark (Normal servers) + house icon (Community servers)
- [ ] Promoted server slots

### Presence & Notifications
- [ ] User presence (online / idle / do not disturb / offline)
- [ ] Push notifications (web push)
- [ ] @mentions and notification settings per channel/server

### Profiles & Customization
- [ ] User avatars and custom status
- [ ] Server-specific nicknames
- [ ] Custom server emojis with `MANAGE_EMOJIS` permission enforcement

### Apps & Organizations
- [ ] Organization accounts (with roles + audit log)
- [ ] Org-owned apps / App Agents

### Signed Mirrors (Phase 1 deployment)
- [ ] JWKS mirror
- [ ] Release Manifest mirror
- [ ] Directory Snapshot mirror
- [ ] Deny/Revocation List mirror (optional, planned)

---

## v1.0 — "Production Ready"

**Goal:** Mobile clients, threads, full moderation suite, data portability.

### Clients
- [ ] iOS client
- [ ] Android client
- [ ] Desktop app (Electron or Tauri wrapper, optional)

### Threads
- [ ] Thread support in text channels
- [ ] Thread permissions (inherit parent channel)

### Moderation
- [ ] Timeout / ban / kick with audit log
- [ ] Auto-moderation rules
- [ ] CSAM detection integration hooks
- [ ] Bulk message delete

### Data & Compliance
- [ ] Full data export (user + server)
- [ ] Server audit log (complete)
- [ ] GDPR account deletion

### Auth
- [ ] Passkey / WebAuthn as 2FA method
- [ ] Device management UI

### Search
- [ ] Server-side full-text search (Meilisearch or PostgreSQL FTS)
- [ ] Advanced search filters (before/after date, from user, has attachment)

### Localization & Accessibility
- [ ] i18n (at minimum: EN, DE, FR, ES)
- [ ] WCAG 2.1 AA accessibility compliance

---

## Cuts and Explicit Non-Scope (MVP)

| Feature | Cut reason |
|---|---|
| Native mobile apps | Web client first; reduces MVP scope |
| Threads | Complex permission interaction; defer to v1.0 |
| KYC-gated Discovery listing | Requires external vendor; defer to v0.5 |
| Voice/Video | Requires SFU setup; defer to v0.5 |
| Org accounts | Complexity; defer to v0.5 |
| Signed mirrors | Infrastructure; defer to v0.5 |
| Passkeys | Secondary auth method; defer to v1.0 |
| Attachment sync in Discord Sync App | Discord API risk; explicitly excluded |
