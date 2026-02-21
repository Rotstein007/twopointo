# Dev Smoke Tests — Manual Checklist

**Shell**: fish. Adjust to bash with `export VAR=value` if needed.
**Prerequisites**: `make dev-up` running, then `make run-identity`, `make run-official`, `make run-edge` in separate terminals.
**Tools needed**: `curl`, `jq`, a TOTP app or `oathtool` (`pacman -S oath-toolkit`), `websocat` for WS.

```
Identity  → http://localhost:8081
Official  → http://localhost:8080  (internal only — do not call directly in prod)
Edge      → http://localhost:60420 (the single public-facing endpoint)
```

---

## 1. Health checks

```fish
curl -sf http://localhost:8081/health | jq .
# → {"status":"ok","service":"identity"}

curl -sf http://localhost:8080/health | jq .
# → {"status":"ok","service":"official"}

curl -sf http://localhost:60420/health | jq .
# → {"status":"ok","service":"edge"}
```

---

## 2. JWKS (offline JWT validation key)

```fish
curl -sf http://localhost:8081/auth/jwks | jq .
# → {"keys":[{"kty":"RSA","alg":"RS256","use":"sig","kid":"...","n":"...","e":"..."}]}
```

---

## 3. Register

```fish
curl -sf -X POST http://localhost:8081/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","username":"alice","password":"S3cretPass!"}' | jq .
# → {"user_id":"...","email":"alice@example.com","username":"alice"}
```

---

## 4. Login → `partial_token` (scope = 2fa_verify)

Login **always** returns a `partial_token` regardless of 2FA setup status.

```fish
set LOGIN (curl -sf -X POST http://localhost:8081/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"S3cretPass!"}')
echo $LOGIN | jq .
# → {"2fa_required":true,"partial_token":"eyJ..."}

set PARTIAL (echo $LOGIN | jq -r .partial_token)
```

---

## 5. Setup 2FA (first login only)

```fish
set SETUP (curl -sf -X POST http://localhost:8081/auth/2fa/setup \
  -H "Authorization: Bearer $PARTIAL")
echo $SETUP | jq '{totp_uri,totp_secret,recovery_codes}'
# → {"totp_uri":"otpauth://...","totp_secret":"BASE32SECRET","recovery_codes":["...x10"]}

set SECRET (echo $SETUP | jq -r .totp_secret)
```

**Scan the `totp_uri` with an authenticator app, or use oathtool:**

```fish
oathtool --totp --base32 $SECRET
# → 123456
```

---

## 5a. Web UI — 2FA setup with QR code

After `make web-dev` (or via `./scripts/dev-up.sh`), the web client shows a full QR
code on the 2FA setup screen — no manual URI copy required.

| Step | Action | Expected |
|---|---|---|
| 1 | Register a new account in the web UI | Redirects to login |
| 2 | Log in → "Set Up 2FA" screen appears | A 256 × 256 QR code is displayed |
| 3 | Open authenticator app (Google Authenticator, Aegis, 1Password, …) | — |
| 4 | Scan the QR code | App shows a 6-digit TOTP code |
| 5 | Click **Copy URI** | `otpauth://totp/…` copied to clipboard; confirm in address bar or text editor |
| 6 | Note the **Secret** text below the QR (manual entry fallback) | Base32 string, usable with `oathtool --totp --base32 <SECRET>` |
| 7 | Click **Copy codes** under Recovery Codes | 10 codes copied; paste somewhere safe |
| 8 | Click **I've saved my codes → Verify** | Moves to TOTP code entry screen |
| 9 | Enter the 6-digit code from the authenticator app | Access token issued; **Confirm Recovery Codes** screen appears |
| 10 | Tick the checkbox and click **Continue to chat →** | Chat view loads |

If you need to re-check the QR code (e.g. switched authenticator apps), log out and log
in again — `/id/auth/2fa/setup` is idempotent and regenerates the URI.

---

## 6. Verify 2FA → `access_token` + `refresh_token`

```fish
set CODE (oathtool --totp --base32 $SECRET)

set AUTH (curl -sf -X POST http://localhost:8081/auth/2fa/verify \
  -H "Authorization: Bearer $PARTIAL" \
  -H 'Content-Type: application/json' \
  -d "{\"code\":\"$CODE\"}")
echo $AUTH | jq '{access_token,refresh_token,token_type,expires_in}'
# → {"access_token":"eyJ... (scope=api)","refresh_token":"hex64chars","token_type":"Bearer","expires_in":900}

set ACCESS (echo $AUTH | jq -r .access_token)
set REFRESH (echo $AUTH | jq -r .refresh_token)
```

> **Note**: `access_token` expires in 15 min by default. Re-issue with the refresh flow (Section 7) or re-run 2FA verify.

---

## 6a. Re-login after 2FA confirmed — setup screen must NOT reappear

After a user completes setup and confirms recovery codes, subsequent logins must go
straight to TOTP code entry. This verifies the `2fa_enrolled` flag and
`recovery_confirmed_at` are persisted correctly.

```fish
# ── Prerequisites: completed Sections 3–6 (alice has enrolled 2FA + confirmed codes) ──

# Log out (or simply repeat login below — same test).

# Login → must return 2fa_enrolled: true
set LOGIN (curl -sf -X POST http://localhost:60420/id/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"S3cretPass!"}')

echo $LOGIN | jq '{enrolled: .["2fa_enrolled"], has_token: (.partial_token != "")}'
# → {"enrolled": true, "has_token": true}
# ⚠ If enrolled = false, the migration has not run or the user never confirmed codes.

set PARTIAL (echo $LOGIN | jq -r .partial_token)

# Verify with TOTP (no setup step — enrolled users skip setup)
set CODE (oathtool --totp --base32 $SECRET)
set AUTH (curl -sf -X POST http://localhost:60420/id/auth/2fa/verify \
  -H "Authorization: Bearer $PARTIAL" \
  -H 'Content-Type: application/json' \
  -d "{\"code\":\"$CODE\"}")

echo $AUTH | jq '{recovery_needs_confirmation}'
# → {"recovery_needs_confirmation": false}
# ⚠ If true, the user had never called /id/auth/2fa/recovery/confirm.

set ACCESS (echo $AUTH | jq -r .access_token)
```

**Web UI check**: Log out in the browser and log back in. The app must jump directly
to the "Enter your 6-digit code" screen. The "Set Up 2FA" / QR-code / recovery-codes
screens must not appear.

---

## 7. Refresh token (optional)

```fish
set NEW_AUTH (curl -sf -X POST http://localhost:8081/auth/token/refresh \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}")
echo $NEW_AUTH | jq '{access_token,refresh_token}'
# → new pair; old refresh token is revoked
```

---

## 8. Edge: reject partial_token

The Edge must reject `partial_token` (scope ≠ api).

```fish
curl -sf http://localhost:60420/servers \
  -H "Authorization: Bearer $PARTIAL" | jq .
# → {"error":{"code":"unauthorized","message":"invalid or expired token"}}
```

---

## 9. Create server (via Edge)

```fish
set SRV (curl -sf -X POST http://localhost:60420/servers \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"name":"Test Server"}')
echo $SRV | jq .
# → {"id":"...","name":"Test Server","owner_user_id":"...","created_at":"..."}

set SID (echo $SRV | jq -r .id)
```

---

## 10. Create channel

```fish
set CH (curl -sf -X POST http://localhost:60420/servers/$SID/channels \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"name":"general"}')
echo $CH | jq .
# → {"id":"...","server_id":"...","name":"general","type":"text","position":0,"created_at":"..."}

set CID (echo $CH | jq -r .id)
```

---

## 11. List channels

```fish
curl -sf http://localhost:60420/servers/$SID/channels \
  -H "Authorization: Bearer $ACCESS" | jq .
# → {"channels":[{"id":"...","name":"general",...}]}
```

---

## 12. Send messages

```fish
set M1 (curl -sf -X POST http://localhost:60420/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"Hello, twopointo!"}')
set MID1 (echo $M1 | jq -r .id)
echo $M1 | jq .
# → {"id":"...","channel_id":"...","author_user_id":"...","content":"Hello, twopointo!","created_at":"..."}

curl -sf -X POST http://localhost:60420/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"Second message"}' | jq .id

set M3 (curl -sf -X POST http://localhost:60420/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"Third message"}')
set MID3 (echo $M3 | jq -r .id)
```

---

## 13. List messages (newest first, default limit 50)

```fish
curl -sf "http://localhost:60420/channels/$CID/messages" \
  -H "Authorization: Bearer $ACCESS" | jq '.messages | length'
# → 3

curl -sf "http://localhost:60420/channels/$CID/messages" \
  -H "Authorization: Bearer $ACCESS" | jq '.messages[].content'
# → "Third message"  "Second message"  "Hello, twopointo!"
```

---

## 14. Cursor paging (`before=<id>`)

ULIDs are time-ordered, so `before=<id>` returns messages older than that id.

```fish
curl -sf "http://localhost:60420/channels/$CID/messages?before=$MID3&limit=2" \
  -H "Authorization: Bearer $ACCESS" | jq '[.messages[].content]'
# → ["Second message","Hello, twopointo!"]
```

---

## 15. Delete message (author can always delete own)

```fish
curl -sf -X DELETE http://localhost:60420/messages/$MID1 \
  -H "Authorization: Bearer $ACCESS" -o /dev/null -w "%{http_code}\n"
# → 204

# Verify gone from listing:
curl -sf "http://localhost:60420/channels/$CID/messages" \
  -H "Authorization: Bearer $ACCESS" | jq '.messages | length'
# → 2
```

---

## 16. Typing indicator (no body, returns 204)

```fish
curl -sf -X POST http://localhost:60420/channels/$CID/typing \
  -H "Authorization: Bearer $ACCESS" -o /dev/null -w "%{http_code}\n"
# → 204
```

---

## 17. WebSocket realtime

### Connect

Token via query param (preferred — standard JS WebSocket API doesn't support custom headers):

```fish
websocat "ws://localhost:60420/ws?token=$ACCESS"
```

**Server sends immediately after upgrade:**
```json
{"op":"HELLO","d":{"heartbeat_interval":30000}}
```

---

### Subscribe to a channel

After connecting, send this JSON frame to start receiving events for a channel.
`channel_ids` must be channels that belong to `server_id` and the user must be a member of that server.

```json
{"op":"SUBSCRIBE","d":{"server_id":"<SID>","channel_ids":["<CID>"]}}
```

**Server responds (via NATS presence publish, routed back to all server subscribers):**
```json
{"op":"EVENT","t":"PRESENCE_UPDATE","d":{"user_id":"<uid>","server_id":"<SID>","status":"online"}}
```

No explicit ACK is sent for SUBSCRIBE. Silence = success. Error cases are debug-logged server-side only.

---

### Heartbeat / keep-alive

```json
{"op":"HEARTBEAT"}
```
**Server responds:**
```json
{"op":"HEARTBEAT_ACK"}
```

The server also sends WebSocket-level `PING` frames every ~54s. Clients should respond with `PONG` (most WS libraries do this automatically).

---

### Live test: MESSAGE_CREATE

With the WS connection open and subscribed, in another terminal:

```fish
curl -sf -X POST http://localhost:60420/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"live event test"}'
```

**WS receives:**
```json
{
  "op": "EVENT",
  "t": "MESSAGE_CREATE",
  "d": {
    "id": "...",
    "channel_id": "...",
    "server_id": "...",
    "author_user_id": "...",
    "content": "live event test",
    "created_at": "2026-02-20T..."
  }
}
```

---

### Live test: MESSAGE_DELETE

```fish
curl -sf -X DELETE http://localhost:60420/messages/$MID3 \
  -H "Authorization: Bearer $ACCESS" -o /dev/null -w "%{http_code}\n"
```

**WS receives:**
```json
{"op":"EVENT","t":"MESSAGE_DELETE","d":{"id":"...","channel_id":"..."}}
```

---

### Live test: TYPING_START

```fish
curl -sf -X POST http://localhost:60420/channels/$CID/typing \
  -H "Authorization: Bearer $ACCESS" -o /dev/null
```

**WS receives:**
```json
{"op":"EVENT","t":"TYPING_START","d":{"channel_id":"...","user_id":"..."}}
```

---

### Disconnect → PRESENCE_UPDATE offline

Close the WS connection (Ctrl+C in websocat).
Any **other** WS client subscribed to the same server receives:

```json
{"op":"EVENT","t":"PRESENCE_UPDATE","d":{"user_id":"...","server_id":"...","status":"offline"}}
```

---

## 18. Logout

```fish
curl -sf -X POST http://localhost:8081/auth/logout \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d "{\"refresh_token\":\"$REFRESH\"}" | jq .
# → {"message":"logged out"}
```

---

## 18b. Edge-Only Smoke (P1.7) — All traffic via :60420

From P1.7 onwards the Web client (and these smoke tests) speak **only to the Edge**.
Direct calls to `:8080` (official) and `:8081` (identity) are internal only.

### Identity passthrough (`/id/*`)

```bash
# Health via Edge
curl -sf http://localhost:60420/id/health | jq .
# → {"status":"ok","service":"identity"}

# JWKS via Edge (public, no auth)
curl -sf http://localhost:60420/id/auth/jwks | jq '.keys | length'
# → 1
```

### Official passthrough (`/api/*`)

```bash
# Health (official service health, proxied)
curl -sf http://localhost:60420/api/health | jq .
# → {"status":"ok","service":"official"}

# Authenticated endpoint — expect 401 without token
curl -s http://localhost:60420/api/me/servers | jq .
# → {"error":"unauthorized","message":"missing Bearer token"}
```

### Full auth flow via Edge only

```bash
# Register
curl -sf -X POST http://localhost:60420/id/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"email":"dev@example.com","username":"devuser","password":"secret123"}' | jq .

# Login → get partial_token
PARTIAL=$(curl -sf -X POST http://localhost:60420/id/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"dev@example.com","password":"secret123"}' | jq -r .partial_token)

# Setup 2FA → note totp_secret
curl -sf -X POST http://localhost:60420/id/auth/2fa/setup \
  -H "Authorization: Bearer $PARTIAL" | jq '{secret:.totp_secret,uri:.totp_uri}'

# Verify 2FA (replace CODE with oathtool or authenticator output)
# oathtool --totp -b <totp_secret>
ACCESS=$(curl -sf -X POST http://localhost:60420/id/auth/2fa/verify \
  -H "Authorization: Bearer $PARTIAL" \
  -H 'Content-Type: application/json' \
  -d '{"code":"123456"}' | jq -r .access_token)

# List servers
curl -sf http://localhost:60420/api/me/servers \
  -H "Authorization: Bearer $ACCESS" | jq .
```

### CORS preflight check

```bash
curl -si -X OPTIONS http://localhost:60420/api/me/servers \
  -H "Origin: http://localhost:5173" \
  -H "Access-Control-Request-Method: GET" | grep -i "access-control"
# Access-Control-Allow-Origin: http://localhost:5173
# Access-Control-Allow-Methods: GET,POST,PUT,DELETE,OPTIONS
# Access-Control-Allow-Headers: authorization,content-type
```

### WebSocket — unchanged (`/ws`)

```bash
# Token from auth flow above
websocat "ws://localhost:60420/ws?token=$ACCESS"
# → {"op":"HELLO","d":{"heartbeat_interval":30000}}
```

---

## 19. Message Edit (P1.4)

Requires a message created in Section 13 (`$MSG_ID`) and the same `$ACCESS` token for its author.

### Happy path — author edits own message

```fish
curl -sf -X PUT http://localhost:60420/messages/$MSG_ID \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"edited content"}' | jq .
# → {"id":"...","channel_id":"...","author_user_id":"...","content":"edited content",
#    "created_at":"...","edited_at":"2024-..."}
```

Confirm `edited_at` is non-null in the response.

### Non-author is rejected (403)

```fish
# Log in as a second user first (repeat Sections 3-6 with different email/username).
set ACCESS2 <second_user_access_token>

curl -s -X PUT http://localhost:60420/messages/$MSG_ID \
  -H "Authorization: Bearer $ACCESS2" \
  -H 'Content-Type: application/json' \
  -d '{"content":"hijack"}' | jq .
# → {"error":"forbidden","message":"only the author can edit this message"}
```

### Empty content is rejected (400)

```fish
curl -s -X PUT http://localhost:60420/messages/$MSG_ID \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":""}' | jq .
# → {"error":"invalid_request","message":"content is required"}
```

### Content too long is rejected (400)

```fish
# python3 one-liner to build a 2001-char string:
set LONG (python3 -c "print('a'*2001)")

curl -s -X PUT http://localhost:60420/messages/$MSG_ID \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d "{\"content\":\"$LONG\"}" | jq .
# → {"error":"content_too_long","message":"message must not exceed 2000 characters"}
```

### MESSAGE_UPDATE arrives over WebSocket

With websocat open (Section 16), after a successful PUT you should see:

```json
{"op":"EVENT","t":"MESSAGE_UPDATE","d":{"id":"<msg_id>","channel_id":"<chan_id>","content":"edited content","edited_at":"2024-..."}}
```

---

## 20. Invite System (P1.5)

Prerequisites: completed Sections 3–14 (you have `$ACCESS`, `$SERVER_ID`, `$CHANNEL_ID`).

### Create invite (owner only)

```fish
set INVITE (curl -sf -X POST http://localhost:60420/servers/$SERVER_ID/invites \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{}' | jq .)
echo $INVITE | jq .
# → {"code":"abc12345","join_url":"https://twopointo.app/invite/abc12345","server_id":"...","uses_count":0,...}

set INVITE_CODE (echo $INVITE | jq -r .code)
```

To create a limited invite (3 uses, expires in 24 h):

```fish
set EXP (date -u -d "+24 hours" +"%Y-%m-%dT%H:%M:%SZ")  # GNU date (Linux)
# macOS: set EXP (date -u -v+24H +"%Y-%m-%dT%H:%M:%SZ")

curl -sf -X POST http://localhost:60420/servers/$SERVER_ID/invites \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d "{\"max_uses\":3,\"expires_at\":\"$EXP\"}" | jq .
```

### Non-owner is rejected (403)

```fish
# Log in as a second user first → set ACCESS2
curl -s -X POST http://localhost:60420/servers/$SERVER_ID/invites \
  -H "Authorization: Bearer $ACCESS2" \
  -H 'Content-Type: application/json' \
  -d '{}' | jq .
# → {"error":"forbidden","message":"only the server owner can create invites"}
```

### Resolve invite (public — no auth required)

```fish
curl -sf http://localhost:60420/invites/$INVITE_CODE/resolve | jq .
# → {"code":"abc12345","server_id":"...","server_name":"My Server","member_count":1,"expires_at":null,"max_uses":null,"uses_count":0}
```

### Join server via invite (second user)

Run the registration + login flow (Sections 3–6) for a second account, then:

```fish
curl -sf -X POST http://localhost:60420/invites/$INVITE_CODE/join \
  -H "Authorization: Bearer $ACCESS2" \
  -H 'Content-Type: application/json' | jq .
# → {"server_id":"...","already_member":false}
```

### Join is idempotent (same user, same invite)

```fish
curl -sf -X POST http://localhost:60420/invites/$INVITE_CODE/join \
  -H "Authorization: Bearer $ACCESS2" \
  -H 'Content-Type: application/json' | jq .
# → {"server_id":"...","already_member":true}
```

### Invalid invite code (404)

```fish
curl -s -X POST http://localhost:60420/invites/doesnotexist/join \
  -H "Authorization: Bearer $ACCESS" | jq .
# → {"error":"not_found","message":"invite not found"}
```

### After joining — second user lists channels + sends a message

```fish
curl -sf http://localhost:60420/servers/$SERVER_ID/channels \
  -H "Authorization: Bearer $ACCESS2" | jq .
# → {"channels":[...]}

curl -sf -X POST http://localhost:60420/channels/$CHANNEL_ID/messages \
  -H "Authorization: Bearer $ACCESS2" \
  -H 'Content-Type: application/json' \
  -d '{"content":"Hello from new member!"}' | jq .
# → {"id":"...","content":"Hello from new member!","author_user_id":"..."}
```

---

## 21. My Servers / Server Meta (P1.6)

### Full flow: create server → invite → join → list servers for both users

This section shows the complete sidebar-data flow. Run Sections 3–6 twice to
have two users (`$ACCESS` = owner, `$ACCESS2` = joiner).

#### Step 1 — Owner creates server and invites

```fish
# Already have $ACCESS (owner) and $SERVER_ID from Section 12.

set INVITE_CODE (curl -sf -X POST http://localhost:60420/servers/$SERVER_ID/invites \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{}' | jq -r .code)
echo "Invite code: $INVITE_CODE"
```

#### Step 2 — Second user joins

```fish
# Log in as second user → $ACCESS2 (repeat Sections 3–6 with different email).

curl -sf -X POST http://localhost:60420/invites/$INVITE_CODE/join \
  -H "Authorization: Bearer $ACCESS2" | jq .
# → {"server_id":"...","already_member":false}
```

#### Step 3 — GET /me/servers for the owner

```fish
curl -sf http://localhost:60420/me/servers \
  -H "Authorization: Bearer $ACCESS" | jq .
# → {"servers":[{"id":"...","name":"My Server","owner_user_id":"...","created_at":"...","member_count":2}]}
```

#### Step 4 — GET /me/servers for the joiner

```fish
curl -sf http://localhost:60420/me/servers \
  -H "Authorization: Bearer $ACCESS2" | jq .
# → {"servers":[{"id":"...","name":"My Server","owner_user_id":"...","created_at":"...","member_count":2}]}
```

#### Step 5 — GET /servers/{id} — member gets full detail

```fish
curl -sf http://localhost:60420/servers/$SERVER_ID \
  -H "Authorization: Bearer $ACCESS2" | jq .
# → {"id":"...","name":"...","owner_user_id":"...","created_at":"...","member_count":2,"channel_count":1}
```

#### Step 6 — Non-member is rejected (404, privacy-safe)

```fish
# Register a third user → $ACCESS3
curl -s http://localhost:60420/servers/$SERVER_ID \
  -H "Authorization: Bearer $ACCESS3" | jq .
# → {"error":"not_found","message":"server not found"}
```

Note: 404 is returned (not 403) — the endpoint does not leak server existence
to non-members.

#### Step 7 — No auth → 401

```fish
curl -s http://localhost:60420/me/servers | jq .
# → {"error":"unauthorized","message":"missing X-User-ID"}

curl -s http://localhost:60420/servers/$SERVER_ID | jq .
# → {"error":"unauthorized","message":"missing X-User-ID"}
```

---

## 22. Asset Plane (P1.9)

Prerequisites: MinIO running (`make dev-up`), `$ACCESS` from Sections 4–6, `$SID`/`$CID` from Sections 9–10.

### 22.1 — MinIO init without mc (pure Go tool, no Docker pull needed)

`minio/mc` is **not used**. Bucket creation and CORS setup is handled by a pure Go
tool in the repo — no extra image pull required.

After `make dev-up`, run it once to create the bucket:

```fish
make minio-init
```

**Expected output** (when `MINIO_API_CORS_ALLOW_ORIGIN` is set in compose, which is
the default dev setup — per-bucket CORS API is bypassed via the global env var):

```
time=... level=INFO  msg="minio-init starting" endpoint=http://localhost:9000 bucket=twopointo origins=[http://localhost:5173]
time=... level=INFO  msg="bucket created"       bucket=twopointo          ← first run
time=... level=WARN  msg="per-bucket CORS API not available (501) — using global MINIO_API_CORS_ALLOW_ORIGIN instead; skipping CORS setup"
time=... level=INFO  msg="minio-init complete"  bucket=twopointo
```

On subsequent runs, `bucket created` becomes `bucket already exists` — both are fine.

The WARN on CORS is expected and harmless: CORS is already active via the
`MINIO_API_CORS_ALLOW_ORIGIN: "http://localhost:5173"` env var in
`infra/docker-compose.dev.yml`. Browser uploads work without any additional steps.

This is idempotent — safe to re-run at any time. Credentials are read from `.env`
via `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD` or `STORAGE_ACCESS_KEY` / `STORAGE_SECRET_KEY`.
Endpoint falls back to `MINIO_ENDPOINT` → `STORAGE_ENDPOINT` → `http://localhost:9000`.

### 22.2 — Upload init (POST /api/assets/upload → 201)

```bash
UPLOAD=$(curl -sf -X POST http://localhost:60420/api/assets/upload \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"filename":"test.txt","mime_type":"text/plain","size_bytes":13}')
echo $UPLOAD | jq .
# → {
#     "asset_id": "...",
#     "token": "...",
#     "upload_url": "http://localhost:9000/twopointo/...?X-Amz-...",
#     "upload_method": "PUT",
#     "upload_headers": {"x-amz-content-sha256":"UNSIGNED-PAYLOAD"},
#     "resolver_url": "/assets/<token>"
#   }

ASSET_ID=$(echo $UPLOAD | jq -r .asset_id)
ASSET_TOKEN=$(echo $UPLOAD | jq -r .token)
UPLOAD_URL=$(echo $UPLOAD | jq -r .upload_url)
```

### 22.3 — PUT file directly to storage

```bash
curl -sf -X PUT "$UPLOAD_URL" \
  -H 'Content-Type: text/plain' \
  -H 'x-amz-content-sha256: UNSIGNED-PAYLOAD' \
  --data-binary 'Hello, assets!' \
  -o /dev/null -w "%{http_code}\n"
# → 200
```

### 22.4 — Resolver returns 404 (ref_count = 0, no message references yet)

The asset exists in the DB but has `ref_count=0`, so the resolver must 404.

```bash
curl -si http://localhost:60420/assets/$ASSET_TOKEN | head -1
# → HTTP/1.1 404 Not Found
```

### 22.5 — Attach asset to a message, then resolve (→ 302)

```bash
# Send a message that references the asset.
MSG=$(curl -sf -X POST http://localhost:60420/api/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d "{\"content\":\"check this out\",\"asset_ids\":[\"$ASSET_ID\"]}")
echo $MSG | jq .id
MID=$(echo $MSG | jq -r .id)

# Resolver now returns 302 → presigned GET URL.
curl -si http://localhost:60420/assets/$ASSET_TOKEN | grep -E "^HTTP|^Location|^Cache-Control"
# → HTTP/1.1 302 Found
# → Location: http://localhost:9000/twopointo/...?X-Amz-Expires=60&...
# → Cache-Control: no-store
```

### 22.6 — Follow the redirect to confirm the object is accessible

```bash
curl -sL http://localhost:60420/assets/$ASSET_TOKEN
# → Hello, assets!
```

### 22.7 — Delete the message → ref_count drops to 0 → resolver returns 404

```bash
curl -sf -X DELETE http://localhost:60420/api/messages/$MID \
  -H "Authorization: Bearer $ACCESS" -o /dev/null -w "%{http_code}\n"
# → 204

# Give the async storage deletion goroutine a moment, then verify:
sleep 1
curl -si http://localhost:60420/assets/$ASSET_TOKEN | head -1
# → HTTP/1.1 404 Not Found
```

### 22.8 — Storage not configured → 503

If `STORAGE_BUCKET` or `STORAGE_ACCESS_KEY` is unset, both endpoints return 503:

```bash
# (Unset env vars then restart run-official to reproduce)
curl -s -X POST http://localhost:60420/api/assets/upload \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"filename":"x","mime_type":"text/plain","size_bytes":1}' | jq .
# → {"error":"storage_unavailable","message":"object storage not configured"}

curl -s http://localhost:60420/assets/anytoken | jq .
# → {"error":"storage_unavailable","message":"object storage not configured"}
```

### 22.9 — Upload without auth → 401

```bash
curl -s -X POST http://localhost:60420/api/assets/upload \
  -H 'Content-Type: application/json' \
  -d '{"filename":"x","mime_type":"text/plain","size_bytes":1}' | jq .
# → {"error":"unauthorized","message":"missing Bearer token"}
```

### 22.10 — Size validation

```bash
# size_bytes = 0 → 400
curl -s -X POST http://localhost:60420/api/assets/upload \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"filename":"x","mime_type":"text/plain","size_bytes":0}' | jq .error
# → "invalid_request"

# size_bytes > 100 MiB → 400
curl -s -X POST http://localhost:60420/api/assets/upload \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"filename":"x","mime_type":"text/plain","size_bytes":999999999}' | jq .error
# → "invalid_request"
```

---

## 23. UI Asset Smoke (browser end-to-end)

**Prerequisites**: all services running, `make web-dev` open at `http://localhost:5173`, logged in, a channel open.

| Step | Action | Expected result |
|---|---|---|
| 1 | Click the **📎** button next to the composer | Native file-picker opens |
| 2 | Select any image (PNG / JPG / GIF) | Button shows `…` while uploading; pending-asset bar `📎 filename.png` appears |
| 3 | Optionally type text, then press **Send** (or Enter) | Message appears; asset renders as an inline `<img>` (max 300 px tall) |
| 4 | Hover the image → click **Copy link** | `http://localhost:60420/assets/<token>` copied; paste in new tab → image loads via 302 redirect |
| 5 | Select a non-image file (`.pdf`, `.txt`) → Send | Message shows `[attachment — click to open]` link (image `onError` fallback) |
| 6 | Click the link from step 5 | File downloads / browser opens the presigned storage URL |
| 7 | Click **del** on a message with an attachment | Message removed via WS `MESSAGE_DELETE`; wait ~1 s |
| 8 | Re-open the link copied in step 4 | `404 Not Found` — resolver confirms hard-deletion (ref_count = 0, token revoked) |

> **CORS**: Step 2 requires `make minio-init` to have been run once after starting infra
> (it creates the bucket; CORS itself is already active globally via `MINIO_API_CORS_ALLOW_ORIGIN`
> in docker-compose). If you see a CORS error in DevTools, re-run `make minio-init` and confirm
> the output shows `bucket created` or `bucket already exists` with no ERROR lines.

---

## Known dev quirks

| Situation | Expected |
|---|---|
| Identity starts with `WARN: using ephemeral RSA key` | Normal for dev. Set `IDENTITY_RSA_PRIVATE_KEY_FILE` for persistence. |
| `make run-edge` logs `JWKS pre-warm failed` | Normal if identity starts after edge. Key is fetched on first request. |
| SUBSCRIBE with wrong server_id or non-member | Silently rejected (debug log server-side). WS stays open. |
| `partial_token` at `/ws` | 401 `invalid or expired token` — edge checks scope=api. |
| `access_token` expired (15 min) | 401 at Edge. Use refresh flow (Section 7) to get a new token. |
| Invite `expires_at` requires `make migrate-up` (migration 004) | Run `make migrate-up` if the invites table is missing. |
| Asset endpoints return 404/503 on fresh DB | Run `make migrate-up` to create the assets tables (migration 005). |
| Resolver returns 404 after upload-init | Expected — ref_count=0 until a message references the asset (Section 22.5). |
| Browser upload fails with CORS error | `make minio-init` not run yet (or failed). Re-run: `make minio-init` and confirm output shows `cors set`. |
| Image shows as broken icon after delete | Expected — resolver returns 404; `onError` fires and shows the fallback link (which also 404s). |
| Port blocked after crash / Ctrl-C | `./scripts/dev-down.sh --force` (or fish variant) — kills only twopointo processes. |
| Infra port busy after reboot (e.g. NATS 4222) | `./scripts/dev-up.sh` auto-remaps to alt ports (14222, etc.) — no manual action needed. |
| Docker context is `desktop-linux` after reboot | `./scripts/dev-up.sh --force` switches context + restarts daemon; or `docker context use default`. |
| 2FA broken / want to start fresh | Delete the user with `make dev-delete-user EMAIL=user@example.com`, then re-register. |
| Want a completely empty DB | `make dev-reset-db` — truncates every app table; schema stays intact; no `migrate-up` needed afterwards. |

---

## 24. Troubleshooting: broken account or reset DB

Use these when 2FA is stuck, recovery codes were lost, or you want a clean slate.

### 24.0 — Port blocked after crash or manual Ctrl-C

If `dev-up` fails with "port N is already in use", use `--force` to clear it:

```fish
# Start fresh — force-stops leftovers, then brings everything up:
fish scripts/dev-up.fish --force
# bash: ./scripts/dev-up.sh --force

# Or just clear the ports without starting:
fish scripts/dev-down.fish --force
# bash: ./scripts/dev-down.sh --force
```

Only kills processes whose cmdline matches `identity`, `official`, `edge`, or
`vite`/`node`. Unrelated processes on the same port are skipped with a warning.

Flags can be combined:

```fish
# Force-kill ports AND stop Docker infra:
fish scripts/dev-down.fish --force --docker
```

### 24.1 — Delete a single user (keeps all other data)

```fish
make dev-delete-user EMAIL=alice@example.com
```

```bash
# bash equivalent
make dev-delete-user EMAIL=alice@example.com
```

What it does: deletes the user row plus all owned data (servers, channels, messages,
assets, 2FA record, refresh tokens, server memberships) in a single transaction.
Safe to re-run if the user doesn't exist — raises a PostgreSQL exception and exits non-zero.

After deletion: register the same email again via `POST /id/auth/register` or the web UI.

### 24.2 — Wipe the entire database (keep schema + migrations)

```fish
make dev-reset-db
# Prompts: Type RESET to confirm
```

```bash
# bash equivalent
make dev-reset-db
```

What it does: `TRUNCATE` every app table with `CASCADE`.
`schema_migrations` (go-migrate tracking) is left untouched, so there is **no need to
re-run `make migrate-up`** after this operation.

After reset: all services can continue running — no restart needed.
Register new users as normal.

## 27. Presence Smoke (P1.12)

### 27.1 — Online indicator appears when Tab B connects

**Tab A** (alice, server selected, channel selected) — sees member sidebar.
**Tab B** (bob) — logs in, selects the same server + channel.

Expected in Tab A (within ~1 s):
- Bob's row in member sidebar shows a **green dot**.

Expected in Tab B:
- Alice's row shows a **green dot** (alice sent "online" when she subscribed).

Note: presence events flow only after you select a channel (SUBSCRIBE is sent then).

### 27.2 — Offline indicator when Tab B closes

In Tab B: close the browser tab or navigate away.

Expected in Tab A (within ~60 s — pong timeout):
- Bob's dot turns **grey** (offline).

For faster testing during dev, close the tab and wait ~5 s: the server detects the TCP disconnect immediately and publishes `PRESENCE_UPDATE(offline)` before the ping/pong timeout.

### 27.3 — curl: presence event via websocat

```fish
# Terminal 1: Alice subscribes and watches events
websocat "ws://localhost:60420/ws?token=$ACCESS_A" &
echo '{"op":"SUBSCRIBE","d":{"server_id":"'$SID'","channel_ids":["'$CID'"]}}' | \
  websocat "ws://localhost:60420/ws?token=$ACCESS_A"
# ← {"op":"EVENT","t":"PRESENCE_UPDATE","d":{"user_id":"<alice_id>","server_id":"...","status":"online"}}

# Terminal 2: Bob subscribes
websocat "ws://localhost:60420/ws?token=$ACCESS_B" <<<\
  '{"op":"SUBSCRIBE","d":{"server_id":"'$SID'","channel_ids":["'$CID'"]}}'
# Alice's terminal receives:
# ← {"op":"EVENT","t":"PRESENCE_UPDATE","d":{"user_id":"<bob_id>","server_id":"...","status":"online"}}

# Bob disconnects → Alice receives:
# ← {"op":"EVENT","t":"PRESENCE_UPDATE","d":{"user_id":"<bob_id>","server_id":"...","status":"offline"}}
```

---

## 27b. Rate Limit Smoke (P1.12 optional)

### 27b.1 — Login rate limit (10 req/min per IP)

```fish
for i in (seq 1 12)
  curl -s -o /dev/null -w "%{http_code}\n" -X POST http://localhost:60420/id/auth/login \
    -H 'Content-Type: application/json' \
    -d '{"email":"x@x.com","password":"wrong"}'
end
# First 10: 401 (bad credentials hit backend)
# 11+:      429 (rate limit; never reaches identity service)
```

### 27b.2 — Retry-After header on 429

```fish
curl -sI -X POST http://localhost:60420/id/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"x@x.com","password":"wrong"}' | grep -i retry
# → Retry-After: 60
```

---

## 26. Members Sidebar Smoke (P1.11)

### 26.1 — curl: member list (200)

```fish
# As alice (owner of SID):
curl -sf http://localhost:60420/api/servers/$SID/members \
  -H "Authorization: Bearer $ACCESS_A" | jq .
# → {"members":[{"user_id":"...","username":"alice","joined_at":"...","role":"owner"},
#               {"user_id":"...","username":"bob",  "joined_at":"...","role":"member"}]}
```

### 26.2 — curl: non-member gets 404

```fish
# As carol who never joined:
curl -sf http://localhost:60420/api/servers/$SID/members \
  -H "Authorization: Bearer $ACCESS_C" -w "\nHTTP %{http_code}\n"
# → HTTP 404
```

### 26.3 — curl: no auth gets 401

```fish
curl -sf http://localhost:60420/api/servers/$SID/members -w "\nHTTP %{http_code}\n"
# → HTTP 401
```

### 26.4 — Browser: two-tab member sidebar

**Setup** (if not done yet):

1. Alice registers + logs in → creates "Test Server"
2. Alice creates an invite code (POST /api/servers/$SID/invites)
3. Bob registers + logs in → joins via invite code

**Tab A** (alice) and **Tab B** (bob): both log in to http://localhost:5173, select "Test Server".

Expected:
- Right sidebar shows "Members" panel with **👑 alice** at top and **bob** below.
- Both tabs show the same list.

---

## 25. Realtime UI Smoke — two browser tabs (P1.10)

### WS protocol reference (Edge hub)

The Edge WS endpoint is `ws://localhost:60420/ws?token=<ACCESS_TOKEN>`.

```
Client → Server  { "op": "SUBSCRIBE",      "d": { "server_id": "<SID>", "channel_ids": ["<CID>"] } }
Server → Client  { "op": "HELLO",          "d": { "heartbeat_interval": 30000 } }
Client → Server  { "op": "HEARTBEAT" }          (every 30 s)
Server → Client  { "op": "HEARTBEAT_ACK" }
Server → Client  { "op": "EVENT", "t": "MESSAGE_CREATE",  "d": { "id", "channel_id", "server_id", "author_user_id", "content", "created_at" } }
Server → Client  { "op": "EVENT", "t": "MESSAGE_UPDATE",  "d": { "id", "channel_id", "content", "edited_at" } }
Server → Client  { "op": "EVENT", "t": "MESSAGE_DELETE",  "d": { "id", "channel_id" } }
Server → Client  { "op": "EVENT", "t": "TYPING_START",    "d": { "channel_id", "user_id" } }
Server → Client  { "op": "EVENT", "t": "PRESENCE_UPDATE", "d": { "user_id", "server_id", "status": "online"|"offline" } }
```

SUBSCRIBE must be sent after HELLO and repeated whenever the active channel changes.
The web client (`web/src/useWS.ts`) handles HELLO, HEARTBEAT loop, and SUBSCRIBE automatically.

### 25.1 — MESSAGE_CREATE visible in Tab B

**Tab A**: log in as alice, open #general
**Tab B**: log in as bob (same server, same channel)

In Tab A, type a message and press Enter.

Expected in Tab B (within ~100 ms, no refresh):
- New message row appears at the bottom of the chat list.

### 25.2 — MESSAGE_UPDATE visible in Tab B

In Tab A, hover the message sent in §25.1 and click **edit**, change the text, press Enter.

Expected in Tab B:
- The same message row updates its text and shows `(edited)` suffix.

### 25.3 — MESSAGE_DELETE visible in Tab B

In Tab A, click **del** on a message.

Expected in Tab B:
- Message row disappears from the list.

### 25.4 — Typing indicator visible in Tab B

In Tab A, start typing in the composer (at least one keystroke).

Expected in Tab B (within 1 s):
- Typing bar shows `<uid prefix> is typing…`
- Indicator disappears automatically after ~5 s of no further keystrokes from Tab A.

### 25.5 — curl + browser (alternative to two-tab setup)

```fish
# Terminal: connect as alice via websocat and watch raw events
websocat "ws://localhost:60420/ws?token=$ACCESS_A"
# ← {"op":"HELLO","d":{"heartbeat_interval":30000}}

# Send SUBSCRIBE
echo '{"op":"SUBSCRIBE","d":{"server_id":"'$SID'","channel_ids":["'$CID'"]}}' | \
  websocat "ws://localhost:60420/ws?token=$ACCESS_A"

# In another terminal: post a message as bob
curl -sf -X POST http://localhost:60420/api/channels/$CID/messages \
  -H "Authorization: Bearer $ACCESS_B" \
  -H 'Content-Type: application/json' \
  -d '{"content":"realtime test"}' | jq .

# websocat terminal should receive:
# {"op":"EVENT","t":"MESSAGE_CREATE","d":{"id":"...","channel_id":"...","content":"realtime test",...}}
```

---

### 24.3 — Migration 006 not applied (2FA re-appears on every login)

If `recovery_needs_confirmation` is always `true` after login, migration 006 has not run:

```fish
make migrate-up
# Applies 006_2fa_confirmed: adds recovery_confirmed_at column to two_fa
```

Then confirm recovery codes once via the web UI (or via curl):

```fish
# After a fresh 2FA verify:
curl -sf -X POST http://localhost:60420/id/auth/2fa/recovery/confirm \
  -H "Authorization: Bearer $ACCESS"
# → 204 No Content
```

Subsequent logins will skip the setup and recovery-confirmation screens.

---

## 28. Persistent Identity Key + Session Survival (P1.fix/reboot)

### 28a. Generate the persistent key

```fish
make identity-keygen
# Expected: "Key generated: infra/keys/identity_rsa.pem"
# Re-run: "Key already exists: infra/keys/identity_rsa.pem (skipping)"
ls -l infra/keys/identity_rsa.pem
# → permissions should be -rw------- (600)
```

Verify `.env` contains:
```
IDENTITY_RSA_PRIVATE_KEY_FILE=infra/keys/identity_rsa.pem
```

### 28b. Reboot test — session survives identity restart

```fish
# 1. Log in via the web UI (http://localhost:5173). Complete 2FA. You are in Chat view.
# 2. In another terminal, restart the identity service:
#    Ctrl-C on make run-identity, then make run-identity again.
# 3. Back in the browser: perform any action (send a message, switch channel).
# Expected: everything works. No logout, no "Session expired" banner.
# Failure mode without persistent key: any API call returns 401; web client
#   shows "Session expired — please log in again." banner on login screen.
```

### 28c. 401 auto-logout — web client behaviour

```fish
# 1. Log in via the web UI. You are in Chat view.
# 2. Delete the key file to force a new ephemeral key on next restart:
#    rm infra/keys/identity_rsa.pem
# 3. Restart identity service (make run-identity).
# 4. Back in the browser: click any server or channel.
# Expected: browser navigates to login screen with the banner:
#   "⚠ Session expired — please log in again."
# Also verify: the WS disconnect (before HELLO) also triggers logout if
#   the access_token in localStorage is stale on page load.
```

### 28d. Restore after test

```fish
make identity-keygen   # re-generates the key
# Restart identity service so it picks up the new key.
```

---

## 29. Search Smoke (P1.14)

### Prerequisites
- Migration 007 applied (`make migrate-up`).
- Identity + Official + Edge running.
- Logged in via web UI, server + channel selected.

### 29a. Insert test messages via curl

```fish
# (assuming $ACCESS and $CID are set from earlier smoke tests)

# Three messages containing the keyword "gopher"
for msg in "the gopher runs fast" "gopher is great" "totally unrelated"
    curl -sf -X POST http://localhost:60420/api/channels/$CID/messages \
      -H "Authorization: Bearer $ACCESS" \
      -H 'Content-Type: application/json' \
      -d "{\"content\":\"$msg\"}" | jq .id
end
```

### 29b. Search via curl

```fish
set SID (curl -sf http://localhost:60420/api/me/servers \
  -H "Authorization: Bearer $ACCESS" | jq -r '.servers[0].id')

curl -sf "http://localhost:60420/api/servers/$SID/search/messages?q=gopher" \
  -H "Authorization: Bearer $ACCESS" | jq .

# Expected: {"results": [...2 matches...], "next_before": null}
# Each result has message_id, channel_id, author_user_id, content, snippet, created_at, edited_at
# snippet contains **gopher** (matched term in double asterisks)
```

### 29c. Empty q → 400

```fish
curl -s "http://localhost:60420/api/servers/$SID/search/messages?q=" \
  -H "Authorization: Bearer $ACCESS" | jq .error
# → "bad_request"
```

### 29d. Non-member → 404 (privacy-safe)

```fish
# Register a second user and log in. Their $ACCESS2 has no server membership.
curl -s "http://localhost:60420/api/servers/$SID/search/messages?q=gopher" \
  -H "Authorization: Bearer $ACCESS2" | jq .error
# → "not_found"
```

### 29e. Web UI smoke

1. Open http://localhost:5173, log in, select the server.
2. In the message header, type **gopher** in the search box and click **Search**.
3. Expected: search panel appears below the header showing 2 results with
   channel name, author, timestamp, and snippet with **gopher** marked.
4. Click a result → browser switches to that channel; matched message briefly
   highlighted in yellow.
5. Click **✕** to clear search.

### 29f. edited_at in search results

```fish
# Edit one of the "gopher" messages, then search again.
set MID <message_id_from_above>
curl -sf -X PUT http://localhost:60420/api/messages/$MID \
  -H "Authorization: Bearer $ACCESS" \
  -H 'Content-Type: application/json' \
  -d '{"content":"the gopher runs very fast (edited)"}' | jq .edited_at

curl -sf "http://localhost:60420/api/servers/$SID/search/messages?q=gopher" \
  -H "Authorization: Bearer $ACCESS" | jq '.results[] | {message_id, edited_at}'
# → edited message shows non-null edited_at; unedited message shows null
```

### 29g. Pagination

```fish
# Insert enough messages with "searchme" to trigger a second page:
for i in (seq 1 25)
    curl -sf -X POST http://localhost:60420/api/channels/$CID/messages \
      -H "Authorization: Bearer $ACCESS" \
      -H 'Content-Type: application/json' \
      -d "{\"content\":\"searchme batch $i\"}" | jq -r .id
end

# Page 1 (limit=20):
set PAGE1 (curl -sf "http://localhost:60420/api/servers/$SID/search/messages?q=searchme&limit=20" \
  -H "Authorization: Bearer $ACCESS")
echo $PAGE1 | jq '.results | length'     # → 20
set CURSOR (echo $PAGE1 | jq -r .next_before)   # non-null

# Page 2:
curl -sf "http://localhost:60420/api/servers/$SID/search/messages?q=searchme&limit=20&before=$CURSOR" \
  -H "Authorization: Bearer $ACCESS" | jq '.results | length'
# → 5 (remaining messages)
```

---

## 30. Stale / Invalid Token Handling (P1.auth-robust)

**Goal**: verify the app never silently fails with bad tokens — it always lands on
the Login view with a clear banner, and the WebSocket never enters a reconnect loop.

### 30a. Stale token — manual localStorage injection

```js
// In DevTools console (any browser):
localStorage.setItem("access_token", "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.FAKEPAYLOAD.FAKESIG");
localStorage.setItem("refresh_token", "not-a-real-token");
```

Then **reload the page** (`F5` / `Cmd+R`).

**Expected**:
1. Briefly shows "Checking session…" (the startup probe fires).
2. Probe returns 401 → `clearTokens()` runs.
3. Login view appears with banner: `⚠ Session expired — please log in again.`
4. `localStorage.getItem("access_token")` returns `null` (token was cleared).
5. No WebSocket connections visible in DevTools → Network → WS.

### 30b. Expired JWT — past `exp` claim

Generate an expired JWT (any RS256-looking structure with `exp` in the past):

```js
// In DevTools console:
// Header: {"alg":"RS256","typ":"JWT"}
// Payload: {"sub":"00000000-0000-0000-0000-000000000001","exp":1}
// Signature: fake
const expired = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9" +
  ".eyJzdWIiOiIwMDAwMDAwMC0wMDAwLTAwMDAtMDAwMC0wMDAwMDAwMDAwMDEiLCJleHAiOjF9" +
  ".FAKESIGNATURE";
localStorage.setItem("access_token", expired);
localStorage.removeItem("refresh_token");
```

Reload the page.

**Expected**: same as 30a — startup probe gets 401, Login view + banner, localStorage cleared.

### 30c. Token cleared mid-session (WS rejection)

1. Log in normally. Verify you reach the chat view.
2. In DevTools console, **while on the chat view**:

```js
// Simulate another tab or server-side revocation:
localStorage.setItem("access_token", "INVALID");
// Force WS reconnect by changing the token in memory is not directly testable
// from console, but you can test the WS path:
```

Easier mid-session test — open DevTools → Network → WS, observe the connection.  
Then in console:

```js
// The next time the WS reconnects (e.g., after switching servers),
// the bad token is used. To force it now, just reload:
location.reload();
```

**Expected**: same as 30a — startup probe runs on reload, catches the invalid token.

### 30d. Network down during startup probe

1. Open DevTools → Network → set throttle to **Offline**.
2. Set a valid-looking token in localStorage (from a real login session, or reuse one).
3. Reload.

**Expected**:
- "Checking session…" screen appears briefly.
- The probe fetch fails with a network error (not 401).
- App proceeds to **chat** view (network errors are non-fatal at startup — the chat
  will show its own error when it tries to load servers).
- No banner, no forced logout (the token was not proven invalid, just unreachable).

### 30e. Verify no WS reconnect loop

With the invalid token from 30a still in localStorage (before reload clears it),
open DevTools → Network → WS and watch for repeated connection attempts.

**Expected**: exactly **zero** WS connections appear — the startup probe intercepts
the bad token before `useWS` is ever called (view stays at "validating" → "login",
never reaches "chat" where `useWS` runs).
