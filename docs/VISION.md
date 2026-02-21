# twopointo – Vision

> **"A Discord you can host yourself, without compromise."**

## Purpose

twopointo is a real-time communication platform for communities and teams. It provides the
feature depth and polish of Discord while making self-hosting a genuine first-class option —
not an afterthought.

## Core Philosophy

### 1. Self-Hosting Is First-Class
A self-hosted twopointo server must be indistinguishable from an official-hosted one in the
UI and in the user experience. Feature parity is mandatory: if voice chat exists on official
servers, it must exist on self-hosted ones.

### 2. One Identity System, No Federation
There is exactly one identity: an official twopointo account. There are no per-server
accounts, no federated identities, no Matrix-style homeservers. This keeps the trust model
simple and auditable.

Self-hosted servers authenticate users through the central identity service — but are
designed to verify tokens offline (via JWKS) to reduce runtime dependency on the identity
service being reachable.

### 3. Safety by Design in Discovery
Any server can exist and can be joined via invite link without any vetting. However, public
listing in the Discovery directory requires operator verification (KYC). This separates the
ability to run a server from the privilege of public promotion.

### 4. Admin UX Is King
The gold standard for self-hosting is: copy one Docker Compose file, fill in a `.env`, run
`docker compose up`. Nothing more should be required for a functional server.

### 5. Strong Privacy in Direct Messages
DMs are end-to-end encrypted. The server infrastructure cannot read DM content. This is a
hard product guarantee, not an option. The encryption banner is mandatory and must
accurately describe what is and is not protected.

## Target Audience

- **Communities** that want to move off Discord without losing features.
- **Organizations** that need data sovereignty (self-hosted, on-prem).
- **Developers** who want to build integrations (bots, sync bridges, custom apps).

## Non-Goals

- **No federation between twopointo instances.** Servers do not talk to each other.
- **No Matrix/ActivityPub/XMPP compatibility.** twopointo uses its own protocol.
- **No anonymous usage.** All users have verified accounts with mandatory 2FA.
- **No native mobile clients in MVP.** The first client is a web desktop-in-browser.
- **No managed TURN/SFU for self-hosted servers.** Operators manage their own media infrastructure.

## Source of Truth

The complete Phase 0 specification is in `/prompts/twopointo_phase0.txt`.
Architecture decisions are in `/ADR/`.
