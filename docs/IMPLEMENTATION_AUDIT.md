# twopointo — P1 Implementation Audit

**Date:** 2026-02-20
**Auditor:** Claude Code (Sonnet 4.6)
**Scope:** Full read-only scan of all Go source, web client, infra config, and migrations.
**Test result:** `go test ./...` — `ok internal/edge`, `ok internal/official` ✅

---

## 1. Runability Summary

| Check | Status | Notes |
|-------|--------|-------|
| `go build ./...` | ✅ | All three services compile |
| `go test ./...` | ✅ | All unit tests pass (edge + official) |
| `make dev-up` | ✅ | Postgres, Redis, NATS, MinIO + minio-init, migrations |
| Web client (`npm run dev`) | ✅ | Vite on :5173 |
| CORS (Edge → Vite) | ✅ | Default `DEV_ALLOWED_ORIGINS=http://localhost:5173` |
| MinIO CORS (browser PUT) | ✅ | `minio-init` container sets policy on startup |
| Ephemeral RSA key (dev) | ⚠️ | No `RSA_PRIVATE_KEY_FILE` → new key on each restart; all JWTs invalidated |

---

## 2. Complete Route Tables

### 2.1 Identity Service — `:8081` (Edge prefix: `/id/`)

| Method | Internal Path | Handler | Auth Required |
|--------|--------------|---------|---------------|
| GET | /health | Health | None |
| GET | /auth/jwks | JWKS | None |
| POST | /auth/register | Register | None |
| POST | /auth/login | Login | None |
| POST | /auth/2fa/setup | Setup2FA | `partial_token` (scope=2fa_verify) |
| POST | /auth/2fa/verify | Verify2FA | `partial_token` (scope=2fa_verify) |
| POST | /auth/token/refresh | RefreshToken | None (refresh_token in body) |
| POST | /auth/logout | Logout | None (best-effort body) |

Edge routes `/id/*` to identity with **Authorization forwarded unchanged** (`passAuth=true`).
Strip: `/id` prefix removed before forwarding (identity sees bare `/auth/*`).

### 2.2 Official Service — `:8080` (Edge prefix: `/api/`)

| Method | Internal Path | Handler | Permission Check |
|--------|--------------|---------|-----------------|
| GET | /health | Health | None (direct, not via Edge) |
| GET | /me/servers | ListMyServers | X-User-ID only |
| GET | /servers/{id} | GetServerDetail | Member check (non-member → 404) |
| POST | /servers | CreateServer | X-User-ID only |
| GET | /servers/{id}/channels | ListChannels | VIEW_CHANNEL |
| POST | /servers/{id}/channels | CreateChannel | MANAGE_CHANNELS |
| GET | /channels/{id}/messages | ListMessages | VIEW_CHANNEL + READ_MESSAGE_HISTORY |
| POST | /channels/{id}/messages | CreateMessage | SEND_MESSAGES |
| DELETE | /messages/{id} | DeleteMessage | Author OR MANAGE_MESSAGES |
| PUT | /messages/{id} | EditMessage | Author only |
| POST | /channels/{id}/typing | StartTyping | SEND_MESSAGES |
| POST | /servers/{id}/invites | CreateInvite | Server owner only (hardcoded) |
| GET | /invites/{code}/resolve | ResolveInvite | ⚠️ Intended: None — actual: JWT via Edge |
| POST | /invites/{code}/join | JoinInvite | X-User-ID |
| POST | /assets/upload | UploadInit | X-User-ID |
| GET | /assets/{token} | AssetResolver | None (public) |

Edge strips `/api` prefix before forwarding. Edge wraps officialProxy with `authMiddleware`
(validates JWT scope=api, strips Authorization, injects X-User-ID).
Edge also routes `/assets/*` to official **without** the auth middleware (public path).

### 2.3 Edge Service — `:60420`

| Path Pattern | Handling | Auth |
|-------------|----------|------|
| `GET /health` | Local handler | None |
| `GET /ws` | WebSocket hub (NATS-backed) | JWT in query param or header |
| `/id/` | → identity proxy | Authorization forwarded |
| `/api/` | → official proxy | JWT required; X-User-ID injected |
| `/assets/` | → official proxy | None (public) |

All routes wrapped in `corsMiddleware` (exact-match allowlist, 204 preflight, `Vary: Origin`).

---

## 3. WebSocket Events & NATS Subjects

### WS Opcodes (client ↔ Edge)

| Opcode | Direction | Purpose |
|--------|-----------|---------|
| `HELLO` | Server→Client | Connection established, includes heartbeat interval |
| `SUBSCRIBE` | Client→Server | Subscribe to channel event stream |
| `HEARTBEAT` | Client→Server | Keepalive ping |
| `HEARTBEAT_ACK` | Server→Client | Keepalive pong |
| `EVENT` | Server→Client | Carries a typed event envelope |

### Event Types & NATS Subjects

| WS Event Type | NATS Subject | Published by | Routed by |
|--------------|-------------|--------------|-----------|
| `MESSAGE_CREATE` | `events.message.create` | `CreateMessage` | `channel_id` |
| `MESSAGE_DELETE` | `events.message.delete` | `DeleteMessage` | `channel_id` |
| `MESSAGE_UPDATE` | `events.message.update` | `EditMessage` | `channel_id` |
| `TYPING_START` | `events.typing.start` | `StartTyping` | `channel_id` |
| `PRESENCE_UPDATE` | `events.presence.update` | Hub (WS connect/disconnect) | `server_id` |

All NATS messages use `NATSPayload{ChannelID, ServerID, Envelope}` format.
Hub delivers events to all WS clients subscribed to the matching channel or server.
NATS stream: `EVENTS` (JetStream, subjects `events.*`).

---

## 4. Spec vs. Implementation Compliance Matrix

Legend: ✅ Implemented | 🟡 Partial / Workaround | ❌ Not implemented | 🔴 Bug

### Auth & Identity

| Requirement | Status | Notes |
|-------------|--------|-------|
| Mandatory 2FA for all accounts | ✅ | Login always returns `partial_token`; no path to bypass |
| TOTP with lockout (D-02) | ✅ | Redis `IncrAttempts` with configurable window/max/lockout |
| Recovery codes | ✅ | 10 codes generated; one-time use, stored as bcrypt hashes |
| JWT RS256 + JWKS endpoint | ✅ | RSA-2048 keypair, JWKS at `/auth/jwks` |
| Partial token scope isolation | ✅ | Edge: enforces `scope==api`; Identity: enforces `scope==2fa_verify` |
| Refresh token rotation | ✅ | Old token revoked before new one issued (atomic) |
| Refresh token revocation | ✅ | `RevokeRefreshToken` sets `revoked_at` |
| Access token revocation | ❌ | 15-min JWTs not revocable; no deny-list |
| TOTP secret encrypted at rest | ❌ | Plaintext in DB (migration TODO; known risk) |
| Passkey / WebAuthn | ❌ | Phase 2+ |

### Servers & Channels

| Requirement | Status | Notes |
|-------------|--------|-------|
| Create server with default roles | ✅ | Owner/Admin/Member created in single tx |
| Default Owner role assignment | ✅ | Owner role ULID captured and assigned in tx |
| Server privacy (404 for non-members) | ✅ | `GetServerMeta` JOINs `server_members`; ErrNoRows → 404 |
| Invite system (code, expiry, uses) | ✅ | `FOR UPDATE` prevents race on uses_count |
| Invite resolve (public, no auth) | 🔴 | Handler intent: unauthenticated. Actual: JWT required via Edge `/api/*` |
| Channel list + create | ✅ | Position auto-increments; MANAGE_CHANNELS enforced |
| Channel overwrites | ❌ | Phase 2; no `channel_overwrites` table yet |

### Permissions

| Requirement | Status | Notes |
|-------------|--------|-------|
| Discord-compatible BigInt bitfield | ✅ | `permissions.json` as source; `cmd/gen-permissions` produces constants |
| ADMINISTRATOR bypass | ✅ | `checkPerm` calls `perm.IsAdministrator` first |
| Role permission OR merge | ✅ | `GetEffectivePermissions` ORs all member role bitfields |
| Channel overwrite resolution | ❌ | Not implemented |

### Messages

| Requirement | Status | Notes |
|-------------|--------|-------|
| Create / List / Edit / Delete | ✅ | All four operations with permission checks |
| Message length limit (2000 chars) | ✅ | `utf8.RuneCountInString > 2000` → 400 |
| `edited_at` in list response | 🔴 | `ListMessages` query omits `edited_at`; handler response also omits it |
| NATS events on CRUD | ✅ | Publish in Create, Delete, Edit handlers |
| Author-only edit | ✅ | `msg.AuthorUserID != uid` → 403 |
| Author OR MANAGE_MESSAGES for delete | ✅ | Permission checked when not author |

### Assets

| Requirement | Status | Notes |
|-------------|--------|-------|
| Upload-init (presigned PUT) | ✅ | 5-min presign, asset + token created in single tx |
| 100 MB upload limit | ✅ | `size_bytes > 104857600` → 400 |
| Max 10 assets per message | ✅ | `len(req.AssetIDs) > 10` → 400 |
| Asset resolver (public 302) | ✅ | 60s presigned GET, Cache-Control: no-store |
| Hard deletion (ref_count) | ✅ | `DetachAssetsFromMessage`: atomic tx, at 0: `deleted_at` + token revocation |
| Async storage.Delete goroutine | ✅ | Goroutine after tx commit in `DeleteMessage` |
| Token revocation → 404 guarantee | ✅ | `GetAssetForResolver` checks `revoked_at IS NULL AND ref_count > 0` |
| AttachAssetsToMessage atomicity | 🟡 | Best-effort: message written first; if attach fails, message exists with broken embed |
| OS paste → new asset_id | ✅ | Client always calls `/api/assets/upload` first |
| Link paste → same asset_id | ❌ | Client doesn't implement share-link paste (future UI) |

### Realtime

| Requirement | Status | Notes |
|-------------|--------|-------|
| WebSocket hub (NATS-backed) | ✅ | Hub subscribes to `events.*`, delivers to WS clients |
| SUBSCRIBE opcode per channel | ✅ | Hub tracks subscriptions by channel_id |
| PRESENCE_UPDATE | ✅ | Hub publishes on WS connect/disconnect |
| Typing indicator | ✅ | TYPING_START published, delivered via hub |
| PRESENCE deduplication (multi-device) | ❌ | Multiple WS connections from same user each emit separate PRESENCE events |

### Web Client

| Item | Status | Notes |
|------|--------|-------|
| Auth flow (register, login, 2FA) | ✅ | Fully wired through api.ts |
| Server list + create | ✅ | srv-bar, srv-icon, srv-add-form |
| Channel list + create | 🟡 | Works but createChannel uses raw `fetch()`, not api.ts |
| Message list, send, edit, delete | ✅ | Full CRUD with WS realtime updates |
| Asset upload + inline render | ✅ | Upload → presigned PUT → embed URL in content |
| AssetEmbed with broken-image fallback | ✅ | `onError` switches to link |
| Typing indicator display | ✅ | typing-bar with 3s timeout |
| Presence (online/offline) | ✅ | Green dot on server icons |
| Load older messages (pagination) | ✅ | load-older-btn using before= cursor |

---

## 5. Invariant Checks

### A — Edge Proxy Semantics

**`/id/*` → identity (auth forwarded):**
`makeReverseProxy(identityURL, passAuth=true)` — `Director` does **not** call `req.Header.Del("Authorization")`.
`http.StripPrefix("/id", ...)` — identity sees `/auth/*`.
✅ **Passes.**

**`/api/*` → official (JWT validated, auth stripped, X-User-ID injected):**
`authMiddleware` validates JWT (`scope==api`), clones request, calls `r2.Header.Del("X-User-ID")` + `r2.Header.Set("X-User-ID", userID)`.
`makeReverseProxy(officialURL, passAuth=false)` — Director calls `req.Header.Del("Authorization")`.
✅ **Passes.**

**`/assets/*` → official (public, no prefix strip):**
`officialAssetProxy = makeReverseProxy(officialURL, passAuth=false)` — no `http.StripPrefix`.
Edge registers `mux.Handle("/assets/", s.officialAssetProxy)` — no `authMiddleware` wrapper.
Path `/assets/{token}` forwarded as-is to official; official handler uses `r.PathValue("token")`.
✅ **Passes.**

**CORS:**
`corsMiddleware` builds an exact-match `allowed` map. Unlisted origins receive no CORS headers (browsers reject). Preflight OPTIONS returns 204 without forwarding.
`Vary: Origin` is set correctly.
Default `DEV_ALLOWED_ORIGINS=http://localhost:5173`.
✅ **Passes.**

### B — Asset Hard-Deletion Guarantee

Chain of custody on `DELETE /messages/{id}`:
1. `DeleteMessage` soft-deletes message row (`deleted_at = now()`).
2. `DetachAssetsFromMessage` — single transaction:
   - SELECTs `asset_id`s from `message_asset_refs`.
   - DELETEs all refs for this message.
   - For each asset: `UPDATE assets SET ref_count = ref_count - 1 RETURNING storage_key, ref_count`.
   - If `ref_count == 0`: `UPDATE assets SET deleted_at = now()` + `UPDATE asset_share_tokens SET revoked_at = now()`.
   - Returns `storageKeys` of assets to delete.
3. Goroutine: `storage.Delete(key)` for each storage key (async, after tx commit).

`GetAssetForResolver` WHERE clause:
```sql
WHERE ast.revoked_at IS NULL
  AND a.deleted_at  IS NULL
  AND a.ref_count   > 0
```
A deleted asset fails all three conditions → 404.
Worst-case race window: presigned URL TTL of 60s (documented in handler comment).
✅ **Passes.**

### C — 2FA Mandatory

`Login` always issues a partial token and returns `{"2fa_required": true, "partial_token": tok}`.
There is no code path that issues an access token without going through `Verify2FA`.
`Verify2FA` calls `requirePartialToken`, which validates `claims.Scope != Scope2FAVerify` → 401.
Edge `authMiddleware` calls `jwks.ValidateToken(tok)` which checks `scope == "api"` — partial tokens are rejected for `/api/*`.
✅ **Passes.**

### D — Privacy (server 404 for non-members)

`GetServerMeta` query:
```sql
FROM servers s
JOIN server_members sm ON sm.server_id = s.id AND sm.user_id = $2
WHERE s.id = $1
```
Both "server doesn't exist" and "user not a member" → `pgx.ErrNoRows` → `ErrNotFound` → HTTP 404.

Slight inconsistency: `ListChannels` and `ListMessages` call `memberPerms()` which returns HTTP 403 "not a member" (not 404). This is less privacy-safe than `GetServerDetail` (403 leaks server existence). However, since the channel/server IDs were presumably obtained through prior authenticated access, this is low risk.

✅ **Core invariant passes.** ⚠️ Minor inconsistency at channel/message level.

### E — OFFICIAL-first (no self-hosted routing)

No code exists in `internal/edge`, `internal/official`, or `internal/identity` that routes to arbitrary self-hosted server endpoints.
All client API traffic flows through Edge → identity or official only.
Identity service is the sole authentication authority.
✅ **Passes.**

---

## 6. Developer Runbook

### Start infra (fish shell compatible)

```fish
# Postgres, Redis, NATS JetStream, MinIO, minio-init (CORS), migrate
docker compose -f infra/docker-compose.dev.yml up -d

# Verify services are healthy
docker compose -f infra/docker-compose.dev.yml ps

# Check MinIO CORS setup
docker compose -f infra/docker-compose.dev.yml logs minio-init
```

### Start Go services (three terminals)

```fish
# Terminal 1 — Identity
env IDENTITY_ADDR=:8081 \
    DATABASE_URL="postgres://twopointo:devpassword@localhost:5432/twopointo?sslmode=disable" \
    REDIS_URL="redis://localhost:6379/0" \
    go run ./cmd/identity

# Terminal 2 — Official
env OFFICIAL_ADDR=:8080 \
    DATABASE_URL="postgres://twopointo:devpassword@localhost:5432/twopointo?sslmode=disable" \
    NATS_URL="nats://localhost:4222" \
    STORAGE_BUCKET=twopointo \
    STORAGE_ACCESS_KEY=twopointo \
    STORAGE_SECRET_KEY=devpassword \
    STORAGE_ENDPOINT="http://localhost:9000" \
    STORAGE_PUBLIC_BASE_URL="http://localhost:9000/twopointo" \
    go run ./cmd/official

# Terminal 3 — Edge
env EDGE_ADDR=:60420 \
    IDENTITY_URL="http://localhost:8081" \
    OFFICIAL_URL="http://localhost:8080" \
    NATS_URL="nats://localhost:4222" \
    DATABASE_URL="postgres://twopointo:devpassword@localhost:5432/twopointo?sslmode=disable" \
    go run ./cmd/edge
```

### Web client

```fish
cd web && npm run dev      # http://localhost:5173
```

### Testing

```fish
go test ./...              # all packages
go test ./internal/edge/... -v
go test ./internal/official/... -v -run TestAsset
```

### Permissions codegen (after editing permissions.json)

```fish
go run ./cmd/gen-permissions
```

### Tear down

```fish
docker compose -f infra/docker-compose.dev.yml down -v   # -v removes volumes
```

### Known gotchas

| Gotcha | Cause | Workaround |
|--------|-------|------------|
| JWTs invalid after identity restart | Ephemeral RSA key (no `RSA_PRIVATE_KEY_FILE`) | Log out and log in again |
| Browser PUT fails with CORS error | MinIO CORS not set | `docker compose -f infra/docker-compose.dev.yml logs minio-init` |
| `go test` panic in edge | `officialAssetProxy` nil in test server struct | Already fixed in server_test.go |
| NATS events not received on WS | NATS_URL / DATABASE_URL not set for Edge | Hub is disabled gracefully; set both env vars |
| `/invites/{code}/resolve` returns 401 | Known bug (see Risk #1) | Pass a valid Bearer token or call store directly |

---

## 7. Top 10 Risks

### R1 🔴 ResolveInvite requires auth at Edge (correctness bug)

**File:** `internal/official/server.go:108`, `internal/edge/server.go:119`
**Problem:** Handler comment: *"intentionally unauthenticated — clients must be able to preview an invite target before the user has agreed to join, and link-unfurling services should not require auth."* But the route is registered at `GET /invites/{code}/resolve` in official, accessed via Edge at `/api/invites/{code}/resolve`, which goes through `authMiddleware`. Any unauthenticated caller gets 401.
**Impact:** Invite link previews broken for logged-out users; link unfurlers fail.
**Fix:** Either add a public Edge prefix (e.g., `/pub/`) routed without auth, or expose the resolve endpoint at the official `/assets/`-style public path at Edge.

### R2 🔴 `edited_at` missing from ListMessages response

**File:** `internal/official/store.go:330-355`, `internal/official/handler.go:296-303`
**Problem:** `ListMessages` SQL selects only `id, channel_id, author_user_id, content, created_at` — no `edited_at`. The handler response also omits it. `MessageRow.EditedAt` is always nil for list queries.
**Impact:** Clients never see the "(edited)" indicator on message lists. The field is set correctly in the DB (migration 003) and returned by `GetMessage`, but not by `ListMessages`.
**Fix:** Add `edited_at` to the SELECT in `ListMessages` (store.go:330,338), scan into `r.EditedAt`, and include in handler response items.

### R3 🟠 TOTP secret stored in plaintext

**File:** `infra/migrations/001_identity.up.sql:18`
**Problem:** `two_fa.totp_secret TEXT NOT NULL` — plain text. A DB dump exposes all TOTP secrets.
**Impact:** DB compromise → attacker can clone TOTP authenticators for all users.
**Mitigation note:** Migration has a `-- TODO: encrypt at rest` comment; risk is known.
**Fix:** AES-256-GCM envelope encryption with an application-level key (managed separately from DB credentials) before any production deployment.

### R4 🟠 No access token revocation

**Problem:** 15-minute JWTs cannot be revoked. Logout only revokes the refresh token. A stolen access token remains valid for up to 15 minutes.
**Impact:** Account takeover window after logout or device theft.
**Fix:** Short-lived tokens (already 15 min) partially mitigate this. Complete fix: Redis deny-list (`jti` → expiry) checked by Edge `authMiddleware`. Spec acknowledges this in SIGNED_MIRRORS.md §4 (Deny/Revocation List).

### R5 🟠 No rate limiting at Edge

**Problem:** No per-IP or per-user rate limit middleware in `internal/edge`. Only TOTP attempt lockout exists (Redis-based, per user).
**Impact:** Message spam, invite brute force, upload-init flooding.
**Fix:** Token-bucket middleware in Edge `buildHandler()`. Simple: `golang.org/x/time/rate` per-IP, configurable by env var.

### R6 🟡 AttachAssetsToMessage is best-effort (TOCTOU gap)

**File:** `internal/official/handler.go:365-369`
**Problem:** `CreateMessage` succeeds (message in DB), then `AttachAssetsToMessage` is called separately. If it fails (tx error, DB blip), the message exists with the resolver URL in content, but `ref_count` for the asset is still 0 (from `CreateAssetWithToken` where `ref_count` defaults to 0). The asset will 404 immediately via resolver.
**Impact:** User sees a message with a broken image embed.
**Fix:** Wrap `CreateMessage` + `AttachAssetsToMessage` in a single transaction, or fail the message creation if asset attach fails.

### R7 🟡 Ephemeral RSA key causes JWT invalidity on restart

**File:** `internal/identity/server.go:48-50`
**Problem:** Without `RSA_PRIVATE_KEY_FILE`, a new key is generated each restart. All existing access tokens and partial tokens become invalid immediately.
**Impact:** Dev frustration (must log in after every identity restart). In production (if `RSA_PRIVATE_KEY_FILE` not set), catastrophic UX.
**Fix:** Auto-generate and persist a key file to a default path (e.g., `./data/rsa.pem`) if the env var is not set.

### R8 🟡 `createChannel` in web client uses raw `fetch()`

**File:** `web/src/Chat.tsx` (createChannel function)
**Problem:** Uses `fetch()` directly instead of `api.ts`, bypassing the typed API layer and centralized error handling.
**Impact:** Inconsistent error reporting; token handling duplicated; no type safety on response.
**Fix:** Add `createChannel(token, serverId, name)` to `api.ts` and replace the raw call.

### R9 🟡 No pagination on `/me/servers`

**File:** `internal/official/store.go:426-449`
**Problem:** `ListUserServers` returns all servers for a user with no `LIMIT`. A user in 1000 servers → large DB query + large JSON response.
**Impact:** Negligible for MVP. Scales poorly.
**Fix:** Add `LIMIT $2 OFFSET $3` + cursor paging to `ListUserServers`; add `?after=<id>` to `/me/servers`.

### R10 🟡 PRESENCE_UPDATE deduplication missing (multi-device)

**File:** `internal/hub/hub.go`
**Problem:** Each WebSocket connection independently triggers a PRESENCE_UPDATE when it connects/disconnects. If a user has two browser tabs open and closes one, all other users see them go "offline" then immediately "online" (two events fired).
**Impact:** Flickering presence indicators.
**Fix:** Hub tracks a per-user connection count. PRESENCE_UPDATE only fired when count transitions 0→1 (online) or 1→0 (offline).

---

## 8. Next 5 Tasks

### T1 — Fix ResolveInvite routing [P1.5-fix] 🔴

Add a public route prefix at Edge for unauthenticated official endpoints. Suggested approach: add `mux.Handle("/pub/", makeReverseProxy(officialURL, false))` and move invite resolve to `GET /pub/invites/{code}/resolve` in both official and api.ts. Update `web/src/api.ts` to use the new path.

### T2 — Add `edited_at` to ListMessages [P1.5-fix] 🔴

In `internal/official/store.go`, `ListMessages`: add `edited_at` to both SELECT variants (before= and baseline) and scan into `r.EditedAt`. In `internal/official/handler.go`, `ListMessages`: add `"edited_at": m.EditedAt` to the response items map. Add a test `TestListMessages_EditedAt` to `handler_test.go`. Update `web/src/Chat.tsx` to show "(edited)" after content when `edited_at` is non-null.

### T3 — Roles & Member List API [P1.5]

Implement:
- `GET /servers/{id}/members` → list members with roles + pagination
- `POST /servers/{id}/members/{userId}/roles/{roleId}` → assign role (MANAGE_ROLES permission)
- `DELETE /servers/{id}/members/{userId}/roles/{roleId}` → revoke role

New store methods: `ListServerMembers`, `AssignRole`, `RevokeRole`.
Required for any meaningful moderation UX.

### T4 — Server-side message search [P1.6]

Add PostgreSQL full-text search:
```sql
ALTER TABLE messages ADD COLUMN content_tsv tsvector
    GENERATED ALWAYS AS (to_tsvector('english', content)) STORED;
CREATE INDEX idx_messages_tsv ON messages USING GIN(content_tsv);
```
New endpoint: `GET /channels/{id}/messages/search?q=&limit=&before=`
Returns messages matching the FTS query, cursor-paged by `id`.

### T5 — Web client polish [P1.5]

- Move `createChannel` from raw `fetch()` to `api.ts`
- Show "(edited)" indicator when `edited_at` is present (after T2)
- Show upload error message in UI (currently silent on failed presign)
- Add `api.ts` wrapper for invite resolve (using new `/pub/` prefix after T1)
- Add typing indicator timeout debounce (currently no server-side expiry)

---

## Appendix: Data Model Quick Reference

### Identity schema (migration 001)
```
users { id, email, username, password_hash, created_at, deleted_at }
two_fa { user_id, totp_secret¹, backup_codes_json, enabled_at }
refresh_tokens { id, user_id, token_hash², created_at, expires_at, revoked_at }
```
¹ Plaintext (known risk — R3)
² SHA-256 of raw 32-byte hex token

### Core schema (migration 002)
```
servers { id, name, owner_user_id, created_at }
server_members { server_id, user_id, joined_at }
roles { id, server_id, name, position, permissions_bitfield }
member_roles { server_id, user_id, role_id }
channels { id, server_id, name, type, position, created_at }
messages { id, channel_id, author_user_id, content, created_at, deleted_at }
```

### Extensions (migrations 003–005)
```
003: messages.edited_at TIMESTAMPTZ (nullable)
004: invites { code, server_id, created_by_user_id, created_at, expires_at, max_uses, uses_count }
005: assets { id, uploader_id, storage_key, mime_type, size_bytes, ref_count, created_at, deleted_at }
     asset_share_tokens { token, asset_id, created_at, revoked_at }
     message_asset_refs { message_id, asset_id }
```
