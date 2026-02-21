# Protocol & API

All API calls from the Web Client go through the Edge Proxy. The Edge validates the JWT,
enforces rate limits and version compliance, then routes to the correct server tunnel.

Base URL (via Edge): `https://edge.twopointo.app/` (official hosted)
Self-hosted servers: identical API, routed via Edge tunnel by `server_id`.

Authentication: `Authorization: Bearer <jwt>` on all authenticated endpoints.

---

## Identity Endpoints

### POST /auth/register
Register a new account.

```json
// Request
{
  "email": "user@example.com",
  "username": "alice",
  "password": "s3cureP@ss!"
}

// Response 201
{
  "user_id": "usr_01HXZ...",
  "username": "alice",
  "created_at": "2026-02-19T12:00:00Z"
}
```

### POST /auth/login
```json
// Request
{ "email": "user@example.com", "password": "s3cureP@ss!" }

// Response 200 (2FA required)
{ "status": "2fa_required", "partial_token": "eyJ..." }

// Response 200 (if 2FA verified in same step — future passkey flow)
{
  "access_token": "eyJ...",
  "refresh_token": "rtk_01HXZ...",
  "expires_in": 900
}
```

### POST /auth/2fa/setup
Returns TOTP secret and QR code URI. Called after registration.
```json
// Response 200
{
  "secret": "JBSWY3DPEHPK3PXP",
  "otpauth_uri": "otpauth://totp/twopointo:alice?secret=JBSWY3D...",
  "recovery_codes": ["a1b2-c3d4", "e5f6-g7h8"]
}
```

### POST /auth/2fa/verify
```json
// Request
{ "partial_token": "eyJ...", "totp_code": "123456" }

// Response 200
{
  "access_token": "eyJ...",
  "refresh_token": "rtk_01HXZ...",
  "expires_in": 900
}
```

### POST /auth/token/refresh
```json
// Request
{ "refresh_token": "rtk_01HXZ..." }

// Response 200
{ "access_token": "eyJ...", "expires_in": 900 }
```

### POST /auth/logout
Revokes refresh token.
```json
// Request
{ "refresh_token": "rtk_01HXZ..." }
// Response 204
```

### GET /auth/jwks
Returns the JWKS for offline JWT validation. Used by self-hosted servers and mirrors.
```json
// Response 200
{
  "keys": [
    {
      "kty": "RSA", "use": "sig", "alg": "RS256",
      "kid": "key-2026-01",
      "n": "0vx7agoebGc...", "e": "AQAB"
    }
  ]
}
```

---

## Directory Endpoints

### GET /directory/servers
List public Discovery servers.
```
Query: ?q=gaming&type=normal&page=1&limit=20
```
```json
// Response 200
{
  "servers": [
    {
      "id": "srv_01HXZ...",
      "name": "Gaming Hub",
      "type": "normal",
      "verified": true,
      "member_count": 1500,
      "description": "A place for gamers.",
      "icon_url": "/assets/tkn_01..."
    }
  ],
  "next_cursor": "eyJwYWdlIjoy..."
}
```

### GET /directory/servers/:id
Single server detail (public fields only).

### POST /directory/servers/:id/report
```json
// Request
{
  "reason": "spam",
  "details": "Posting unsolicited links.",
  "reporter_user_id": "usr_01HXZ..."
}
// Response 201
{ "report_id": "rpt_01HXZ..." }
```

### POST /invites/:code/resolve
Resolve an invite code to server info.
```json
// Response 200
{
  "server_id": "srv_01HXZ...",
  "server_name": "Gaming Hub",
  "server_icon_url": "/assets/tkn_01...",
  "approximate_member_count": 1500,
  "inviter": { "username": "alice" },
  "expires_at": null
}
```

### POST /invites/:code/join
Join a server using invite code.
```json
// Response 201
{ "server_id": "srv_01HXZ...", "joined_at": "2026-02-19T12:00:00Z" }
```

### GET /servers/:id/contact
Get operator contact channel info (required for Discovery-listed servers).
```json
// Response 200
{
  "server_id": "srv_01HXZ...",
  "contact_type": "email",
  "contact_value": "admin@example.com"
}
```

---

## Server Core Endpoints

### GET /servers/:id
```json
// Response 200
{
  "id": "srv_01HXZ...",
  "name": "My Server",
  "owner_id": "usr_01HXZ...",
  "icon_url": "/assets/tkn_01...",
  "created_at": "2026-02-19T10:00:00Z"
}
```

### POST /servers
Create a new server.
```json
// Request
{ "name": "My Server" }

// Response 201
{ "id": "srv_01HXZ...", "name": "My Server", "owner_id": "usr_01HXZ...", ... }
```

### GET /servers/:id/channels
```json
// Response 200
{
  "channels": [
    { "id": "chn_01HXZ...", "name": "general", "type": "text", "position": 0, "category_id": null }
  ]
}
```

### POST /servers/:id/channels
```json
// Request
{ "name": "announcements", "type": "text", "category_id": "cat_01HXZ..." }

// Response 201
{ "id": "chn_01HXZ...", "name": "announcements", ... }
```

### DELETE /servers/:id/channels/:channel_id
Requires `MANAGE_CHANNELS`. Response 204.

### GET /servers/:id/members
```json
// Response 200
{
  "members": [
    {
      "user_id": "usr_01HXZ...",
      "username": "alice",
      "nickname": null,
      "roles": ["rol_01HXZ..."],
      "joined_at": "2026-02-19T10:00:00Z"
    }
  ]
}
```

### GET /servers/:id/roles
```json
// Response 200
{
  "roles": [
    {
      "id": "rol_01HXZ...",
      "name": "Admin",
      "position": 2,
      "permissions": "8"
    }
  ]
}
```

### PUT /servers/:id/roles/:role_id
Update role permissions/name/position. Requires `MANAGE_ROLES`.

---

## Channel & Message Endpoints

### GET /channels/:id/messages
```
Query: ?before=msg_01HXZ...&limit=50
```
```json
// Response 200
{
  "messages": [
    {
      "id": "msg_01HXZ...",
      "channel_id": "chn_01HXZ...",
      "author": { "user_id": "usr_01HXZ...", "username": "alice" },
      "content": "Hello world!",
      "asset_ids": [],
      "created_at": "2026-02-19T12:00:00Z",
      "edited_at": null
    }
  ]
}
```

### POST /channels/:id/messages
```json
// Request
{
  "content": "Hello world!",
  "asset_ids": ["ast_01HXZ..."]
}

// Response 201
{ "id": "msg_01HXZ...", "content": "Hello world!", ... }
```

### PATCH /messages/:id
Edit own message (or any with `MANAGE_MESSAGES`).
```json
// Request
{ "content": "Hello world (edited)!" }
// Response 200
{ "id": "msg_01HXZ...", "content": "Hello world (edited)!", "edited_at": "2026-02-19T12:01:00Z" }
```

### DELETE /messages/:id
Delete own message or any with `MANAGE_MESSAGES`. Response 204.

### GET /channels/:id/messages/search
```
Query: ?q=hello&limit=25&before=msg_01HXZ...
```
```json
// Response 200
{
  "results": [
    { "id": "msg_01HXZ...", "content": "Hello world!", ... }
  ],
  "next_cursor": "eyJ..."
}
```

### PUT /channels/:id/overwrites/:target_id
Set channel permission overwrite. Requires `MANAGE_CHANNELS`.
```json
// Request
{
  "target_type": "role",
  "allow": "1024",
  "deny": "2048"
}
// Response 204
```

---

## Asset Endpoints

### POST /assets/upload
Request a presigned upload URL.
```json
// Request
{ "filename": "screenshot.png", "mime_type": "image/png", "size_bytes": 204800 }

// Response 201
{
  "asset_id": "ast_01HXZ...",
  "token": "tkn_01HXZ...",
  "upload_url": "https://storage.example.com/...",
  "upload_method": "PUT",
  "upload_headers": { "Content-Type": "image/png" }
}
```

### GET /assets/:token
Resolve asset token to content. Public endpoint.
```
Response 302 → signed storage URL (TTL: 60s)
Response 404 → token revoked or asset deleted
Cache-Control: no-store
```

---

## DM Endpoints

### GET /dm-threads
List DM threads for authenticated user.
```json
// Response 200
{
  "threads": [
    {
      "id": "dmt_01HXZ...",
      "type": "dm",
      "participants": [{ "user_id": "usr_01HXZ...", "username": "bob" }],
      "last_message_at": "2026-02-19T11:59:00Z"
    }
  ]
}
```

### POST /dm-threads
Open a new DM thread.
```json
// Request (1:1)
{ "recipient_user_ids": ["usr_bob..."] }

// Response 201
{ "id": "dmt_01HXZ...", "type": "dm", ... }
```

### GET /dm-threads/:id/messages
```
Query: ?before=msg_01HXZ...&limit=50
```
Returns ciphertext blobs; client decrypts in Web Worker.
```json
// Response 200
{
  "messages": [
    {
      "id": "msg_01HXZ...",
      "thread_id": "dmt_01HXZ...",
      "sender_id": "usr_01HXZ...",
      "ciphertext": "base64encodedciphertext...",
      "created_at": "2026-02-19T12:00:00Z"
    }
  ]
}
```

### POST /dm-threads/:id/messages
```json
// Request (ciphertext from client E2EE layer)
{
  "ciphertext": "base64encodedciphertext...",
  "recipient_key_version": 3
}
// Response 201
{ "id": "msg_01HXZ...", "thread_id": "dmt_01HXZ...", ... }
```

### POST /dm-threads/:id/receipts
Send a read receipt.
```json
// Request
{ "last_read_message_id": "msg_01HXZ..." }
// Response 204
```

---

## Realtime Gateway (WebSocket)

### Connection
```
WSS /gateway?v=1&encoding=json
Authorization: Bearer <jwt>
```

### Heartbeat
Client sends `{ "op": "HEARTBEAT" }` every 30s. Server responds `{ "op": "HEARTBEAT_ACK" }`.

### Event Types (Server → Client)

| Event | Payload |
|---|---|
| `MESSAGE_CREATE` | `{ message: Message }` |
| `MESSAGE_UPDATE` | `{ message_id, channel_id, content, edited_at }` |
| `MESSAGE_DELETE` | `{ message_id, channel_id }` |
| `PRESENCE_UPDATE` | `{ user_id, status, custom_status }` |
| `TYPING_START` | `{ user_id, channel_id, timestamp }` |
| `CHANNEL_CREATE` | `{ channel: Channel }` |
| `CHANNEL_UPDATE` | `{ channel: Channel }` |
| `CHANNEL_DELETE` | `{ channel_id }` |
| `ROLE_UPDATE` | `{ role: Role }` |
| `MEMBER_UPDATE` | `{ server_id, user_id, roles, nickname }` |
| `MEMBER_JOIN` | `{ server_id, member: Member }` |
| `MEMBER_LEAVE` | `{ server_id, user_id }` |
| `VOICE_STATE_UPDATE` | `{ user_id, channel_id, muted, deafened }` |
| `DM_MESSAGE_CREATE` | `{ thread_id, message: EncryptedMessage }` |
| `DM_RECEIPT_UPDATE` | `{ thread_id, user_id, last_read_message_id }` |
| `APP_INTERACTION_RESPONSE` | `{ interaction_id, response_type, content }` |

---

## Apps & Slash Commands

### POST /servers/:id/apps/:app_id/install
Install an app to a server. Requires `MANAGE_GUILD`.
```json
// Response 201
{ "install_id": "ain_01HXZ...", "app_id": "app_01HXZ...", "server_id": "srv_01HXZ..." }
```

### GET /servers/:id/apps
List installed apps.

### DELETE /servers/:id/apps/:app_id
Uninstall app. Requires `MANAGE_GUILD`.

### PATCH /servers/:id/apps/:app_id/commands/:command_id
Enable/disable a command.
```json
// Request
{ "enabled": false }
// Response 204
```

### POST /servers/:id/apps/:app_id/subscriptions
Set channel subscriptions for an app.
```json
// Request
{ "channel_ids": ["chn_01HXZ...", "chn_02HXZ..."] }
// Response 204
```

### POST /interactions
Client invokes a slash command (routed through Edge → App Gateway → App Agent).
```json
// Request
{
  "type": "APPLICATION_COMMAND",
  "command_name": "mycommand",
  "app_id": "app_01HXZ...",
  "server_id": "srv_01HXZ...",
  "channel_id": "chn_01HXZ...",
  "user_id": "usr_01HXZ...",
  "options": [{ "name": "query", "value": "hello" }]
}
// Response 200 (immediate ack; actual response comes via WS event APP_INTERACTION_RESPONSE)
{ "interaction_id": "int_01HXZ...", "status": "accepted" }
```

---

## Data Models (Canonical)

### User
```
User {
  id          string (ULID)
  email       string (unique, hashed for lookup)
  username    string (unique)
  created_at  timestamp
  deleted_at  timestamp?
}
```

### Session / Token
```
Session {
  id              string (ULID)
  user_id         string
  refresh_token   string (hashed)
  created_at      timestamp
  expires_at      timestamp
  revoked_at      timestamp?
  user_agent      string
  ip_address      string
}
```

### TwoFA
```
TwoFA {
  id          string
  user_id     string
  type        enum (totp, passkey)
  secret      string (encrypted at rest)
  verified    bool
  created_at  timestamp
}
```

### Organization / OrgMember
```
Organization { id, name, created_at }
OrgMember { org_id, user_id, role enum(owner, admin, member), added_at }
```

### Server / ServerOperator
```
Server {
  id              string
  name            string
  owner_id        string (user)
  type            enum (normal, community)
  self_hosted     bool
  created_at      timestamp
}

ServerOperator {
  id                       string
  server_id                string
  verification_status      enum (none, pending, verified, rejected)
  verified_at              timestamp?
  contact_channel_required bool
  contact_type             string?
  contact_value            string?
}
```

### Channel
```
Channel {
  id          string
  server_id   string
  name        string
  type        enum (text, voice, category)
  position    int
  category_id string?
  topic       string?
  nsfw        bool
  slowmode_s  int
  created_at  timestamp
}
```

### Message
```
Message {
  id          string
  channel_id  string
  author_id   string
  content     string
  edited_at   timestamp?
  deleted_at  timestamp?
  created_at  timestamp
}
```

### DMThread / DMMessage
```
DMThread {
  id            string
  type          enum (dm, group_dm)
  created_at    timestamp
}
DMParticipant { thread_id, user_id, joined_at }
DMMessage {
  id          string
  thread_id   string
  sender_id   string
  ciphertext  bytes
  created_at  timestamp
}
```

### Asset
```
Asset {
  id            string
  uploader_id   string
  storage_key   string
  mime_type     string
  size_bytes    int
  ref_count     int
  created_at    timestamp
  deleted_at    timestamp?
}
MessageAssetRef { message_id, asset_id }
AssetShareToken {
  token       string
  asset_id    string
  created_at  timestamp
  revoked_at  timestamp?
}
```

### Role / ChannelOverwrite
```
Role {
  id                  string
  server_id           string
  name                string
  position            int
  permissions_bitfield string (BigInt string)
  color               int?
  hoist               bool
  mentionable         bool
}
ChannelOverwrite {
  channel_id    string
  target_type   enum (role, member)
  target_id     string
  allow_bits    string (BigInt string)
  deny_bits     string (BigInt string)
}
```

### App Models
```
App { id, owner_type enum(user,org), owner_id, name, created_at }
AppVersion { id, app_id, version, manifest_json, published_at }
AppInstall { id, app_id, server_id, installed_by, installed_at }
AppCommand { id, app_id, server_id, name, description, enabled }
AppSubscription { id, app_install_id, channel_id }
AuditLogEvent { id, server_id, actor_id, action, target_id, changes_json, created_at }
```

### Report / Contact
```
Report {
  id            string
  reporter_id   string
  target_type   enum (server, message, user)
  target_id     string
  reason        string
  details       string
  created_at    timestamp
}
OperatorContactChannel {
  server_id     string
  contact_type  enum (email, url)
  contact_value string
}
```

### ComplianceState
```
ComplianceState {
  server_id      string
  release_id     string
  last_seen      timestamp
  grace_deadline timestamp
  status         enum (compliant, grace_period, blocked)
}
```
