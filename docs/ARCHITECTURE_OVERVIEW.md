# Architecture Overview

## System Components

```
┌─────────────────────────────────────────────────────────────────────┐
│                         CLIENT LAYER                                │
│                                                                     │
│   ┌─────────────────────────────────────────────────────────────┐   │
│   │          Web Client (React + TypeScript, browser)           │   │
│   │  - REST API calls → Edge                                    │   │
│   │  - WebSocket (realtime) → Edge                              │   │
│   │  - E2EE crypto in Web Worker (libsodium WASM)               │   │
│   │  - Local DM search index (SQLite WASM, OPFS)                │   │
│   └─────────────────────────────────────────────────────────────┘   │
└──────────────────────────────────┬──────────────────────────────────┘
                                   │ HTTPS / WSS (port 443)
                                   ▼
┌─────────────────────────────────────────────────────────────────────┐
│                      TWOPOINTO EDGE LAYER                           │
│                                                                     │
│   ┌──────────────┐   ┌──────────────┐   ┌──────────────────────┐   │
│   │  Edge Proxy  │   │  App Gateway │   │   Signed Mirror      │   │
│   │  (Go)        │   │  (Go)        │   │   Servers (N)        │   │
│   │              │   │              │   │                      │   │
│   │ - Auth check │   │ - Agent WS   │   │ - JWKS               │   │
│   │ - Rate limit │   │   registry   │   │ - Release manifest   │   │
│   │ - Version    │   │ - Command    │   │ - Directory snapshot │   │
│   │   enforce    │   │   routing    │   │ - Revocation list    │   │
│   │ - Tunnel     │   │              │   │                      │   │
│   │   routing    │   └──────────────┘   └──────────────────────┘   │
│   └──────┬───────┘                                                  │
└──────────┼──────────────────────────────────────────────────────────┘
           │ outbound TLS tunnel (port 443, server-initiated)
           ▼
┌─────────────────────────────────────────────────────────────────────┐
│             TWOPOINTO SERVER (official-hosted OR self-hosted)       │
│                                                                     │
│   ┌──────────────┐   ┌──────────────┐   ┌──────────────────────┐   │
│   │  API Server  │   │  Realtime    │   │  Background Workers  │   │
│   │  (Go)        │   │  Gateway     │   │  (NATS consumers)    │   │
│   │              │   │  (Go + WS)   │   │                      │   │
│   └──────┬───────┘   └──────┬───────┘   └──────────┬───────────┘   │
│          │                  │                       │               │
│   ┌──────▼──────────────────▼───────────────────────▼───────────┐   │
│   │              PostgreSQL 16 + Redis 7 + NATS JetStream        │   │
│   └──────────────────────────────────────────────────────────────┘   │
│                                                                     │
│   ┌──────────────────────────────────────────────────────────────┐   │
│   │        Object Storage (S3-compatible / MinIO)                │   │
│   └──────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────┐
│        SELF-HOSTED MEDIA PLANE (operator-managed, no Edge relay)    │
│                                                                     │
│   ┌──────────────────┐   ┌──────────────────┐                      │
│   │   SFU (mediasoup │   │  coturn (TURN/   │                      │
│   │   or Pion)       │   │  STUN server)    │                      │
│   └──────────────────┘   └──────────────────┘                      │
│                                                                     │
│   Voice/video traffic flows directly between clients and SFU.      │
│   Never through Edge.                                               │
└─────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────┐
│               IDENTITY SERVICE (twopointo-hosted)                   │
│                                                                     │
│   ┌──────────────────────────────────────────────────────────────┐   │
│   │  Register / Login / 2FA / JWKS / Token refresh / Revocation  │   │
│   └──────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────┘

┌─────────────────────────────────────────────────────────────────────┐
│             APP AGENT (operator-deployed, on own hardware)          │
│                                                                     │
│   App Agent dials outbound WS → App Gateway (port 443)             │
│   No inbound ports required.                                        │
│                                                                     │
│   Slash command invocation:                                         │
│   Client → Edge → App Gateway → App Agent → Response → Edge → Client│
└─────────────────────────────────────────────────────────────────────┘
```

---

## Component Responsibilities

### Web Client
- Renders all UI; desktop-in-browser only for MVP
- Connects to Edge via HTTPS (REST) and WSS (realtime)
- All E2EE cryptographic operations run in a Web Worker (non-blocking)
- Local DM search index stored in OPFS via SQLite WASM
- In Edge-down state: shows read-only cached content, no new operations

### Edge Proxy
- Single control-plane endpoint for all web client traffic in MVP
- Maintains routing table: `server_id → tunnel_session`
- Enforces: JWT auth, rate limits, 7-day version compliance
- Routes API and WS frames to the correct self-hosted or official server
- Does NOT handle media traffic

### App Gateway
- Accepts outbound WebSocket connections from App Agents
- Maintains registry: `app_id → agent_connection`
- Delivers `INTERACTION_CREATE` events to the correct App Agent
- Collects response, forwards to Edge → Client
- App Agents never require inbound ports or public domains

### Twopointo Server (official or self-hosted)
- API Server: REST endpoints for channels, messages, servers, permissions, assets
- Realtime Gateway: WebSocket hub, distributes events to connected clients (via Edge)
- Background Workers: async jobs (asset ref-count cleanup, compliance state update, search indexing)
- Stores data in PostgreSQL; caches in Redis; queues async work via NATS

### Identity Service (twopointo-hosted)
- Canonical registration, login, 2FA (TOTP / future passkey)
- Issues JWTs (RS256, 15-min TTL) + refresh tokens
- Exposes JWKS endpoint for offline validation
- Manages token revocation list (propagated to Edge deny-list)
- Self-hosted servers validate tokens offline via cached JWKS (mirrors provide backup)

### Signed Mirrors
- Serve 4 artifact types: JWKS, Release Manifest, Directory Snapshot, Deny/Revocation List
- All artifacts Ed25519-signed, monotonic versioned, rollback-safe
- See `SIGNED_MIRRORS.md` for full specification

---

## Key Data Flows

### 1. User Registration & Login
```
Client → POST /auth/register → Identity Service → 201 Created
Client → POST /auth/login → Identity Service → JWT + refresh token
Client → POST /auth/2fa/verify → Identity Service → 2FA complete
Client stores JWT; includes in Authorization: Bearer <token> on all requests to Edge
```

### 2. Message Send (Server Channel)
```
Client → POST /channels/:id/messages (via Edge)
Edge: validates JWT, checks server compliance, routes to tunnel session
Server: validates permissions (BigInt bitfield algorithm), persists message in PostgreSQL
Server: publishes MESSAGE_CREATE event to NATS
Realtime Gateway: fans out to all connected clients in that channel (via Edge)
```

### 3. DM Send (E2EE)
```
Client A: encrypts message plaintext with Double Ratchet session key (in Web Worker)
Client A → POST /dm-threads/:id/messages (ciphertext blob via Edge)
Server: stores ciphertext (cannot decrypt), delivers via realtime event
Client B: receives ciphertext via WS event, decrypts in Web Worker, renders plaintext
```

### 4. Asset Upload
```
Client → POST /assets/upload → Server returns presigned upload URL + asset_id + token
Client → PUT <presigned-url> (direct to S3-compatible storage)
Client → POST /channels/:id/messages { asset_ids: [asset_id] }
Server: creates MessageAssetRef record, increments ref_count on Asset
Asset URL: GET /assets/:token → resolver checks token + ref_count > 0 → 302 signed URL
```

### 5. Asset Hard Deletion
```
User deletes message → Server soft-deletes message
Server: decrements ref_count for each MessageAssetRef
If ref_count reaches 0:
  → storage.delete(storage_key)
  → AssetShareToken.revoked_at = now
  → emit cache-purge event
GET /assets/:token → 404 (token revoked)
```

### 6. Slash Command Invocation
```
User types /mycommand in client
Client → POST /interactions { command, server_id, channel_id, ... } → Edge
Edge → App Gateway (lookup app_id from command registry)
App Gateway → sends INTERACTION_CREATE event over WS to App Agent
App Agent → processes, responds in-band on same WS connection
App Gateway → forwards response to Edge
Edge → delivers response to client (as ephemeral message or follow-up)
```

### 7. Self-Hosted Server Startup
```
Self-hosted server starts
Server → reads Release Manifest from signed mirrors, verifies compliance
Server → dials outbound TLS tunnel to Edge on port 443
Edge → registers server_id in routing table, enforces version check
Server is now reachable via Edge for all client traffic
Media plane (SFU, TURN) started separately by operator; Edge never involved
```

---

## Key Invariants

1. **Edge is the only control-plane endpoint for web clients in MVP.** No direct browser-to-self-hosted connections.
2. **Media never goes through Edge.** Voice/video/screen-share traffic is direct: client ↔ SFU.
3. **App Agents never require inbound ports.** All communication is via App Gateway (outbound from agent).
4. **Edge-down = hard outage for new operations.** Web client shows read-only cached UI. No "continues gracefully" claims.
5. **Asset deletion is hard.** Any deleted asset must return 404 on all existing public URLs.
6. **Identity is central, validation is distributed.** JWTs are validated offline by self-hosted servers using cached JWKS from mirrors.
7. **permissions.json is the single source of truth.** Generated constants are the only way to reference permission bits in code.
